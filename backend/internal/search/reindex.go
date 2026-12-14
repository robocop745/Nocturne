package search

import (
	"context"
	"log"
	"time"
)

// ReindexStatus tracks manual rebuilds separately from background updates.
type ReindexStatus struct {
	Running   bool       `json:"running"`
	Started   *time.Time `json:"started_at,omitempty"`
	Finished  *time.Time `json:"finished_at,omitempty"`
	Stage     string     `json:"stage"`
	Processed int        `json:"processed"`
	Error     string     `json:"error,omitempty"`
}

func (m *Manager) Status() ReindexStatus {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	return m.status
}

func (m *Manager) StartReindex(parent context.Context) bool {
	m.statusMu.Lock()
	defer m.statusMu.Unlock()
	if m.status.Running {
		return false
	}
	now := time.Now().UTC()
	m.status = ReindexStatus{Started: &now, Running: true, Stage: "waiting"}
	go func() {
		ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
		defer cancel()
		err := m.sync(ctx, true, func(stage string, n int) {
			m.statusMu.Lock()
			m.status.Stage = stage
			m.status.Processed += n
			m.statusMu.Unlock()
		})
		end := time.Now().UTC()
		m.statusMu.Lock()
		defer m.statusMu.Unlock()
		m.status.Finished = &end
		m.status.Running = false
		if err != nil {
			log.Printf("reindex: %v", err)
			m.status.Error = "Indexaufbau fehlgeschlagen. PostgreSQL, Meilisearch und Schlüsselrechte prüfen."
			if ctx.Err() != nil {
				m.status.Error = "Zeitlimit erreicht oder Auftrag abgebrochen."
			}
		} else {
			m.status.Stage = "done"
		}
	}()
	return true
}
