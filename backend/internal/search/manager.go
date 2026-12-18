package search

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type object = map[string]any
type Manager struct {
	statusMu sync.Mutex
	status   ReindexStatus
	db       *sql.DB
	url, key string
	mu       sync.Mutex
	version  atomic.Int64
	hashes   map[string]map[int64][32]byte
	wake     chan struct{}
}

func New(db *sql.DB, url, key string) *Manager {
	return &Manager{db: db, url: url, key: key, wake: make(chan struct{}, 1)}
}
func (m *Manager) Changed() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}
func (m *Manager) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		child, cancel := context.WithTimeout(ctx, 10*time.Minute)
		if err := m.Sync(child, false); err != nil {
			log.Printf("search sync: %v", err)
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-m.wake:
			// Coalesce bursts of edits without delaying the initial rebuild.
			select {
			case <-ctx.Done():
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
}
func (m *Manager) call(ctx context.Context, method, path string, body, out any) error {
	// Limit individual round trips even during long-running background
	// syncs. A stalled status request must not hold the writer for minutes.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(data)
	}
	req, e := http.NewRequestWithContext(ctx, method, m.url+path, payload)
	if e != nil {
		return e
	}
	req.Header.Set("Content-Type", "application/json")
	if m.key != "" {
		req.Header.Set("Authorization", "Bearer "+m.key)
	}
	res, e := http.DefaultClient.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		var msg struct{ Code string }
		json.NewDecoder(res.Body).Decode(&msg)
		return fmt.Errorf("meili %s: %d %s", path, res.StatusCode, msg.Code)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
func (m *Manager) task(ctx context.Context, method, path string, data any) error {
	var ack struct{ TaskUID int }
	if e := m.call(ctx, method, path, data, &ack); e != nil {
		return e
	}
	for {
		var task struct {
			Status string
			Error  struct{ Code string }
		}
		if e := m.call(ctx, "GET", fmt.Sprintf("/tasks/%d", ack.TaskUID), nil, &task); e != nil {
			return e
		}
		switch task.Status {
		case "succeeded":
			return nil
		case "failed", "canceled":
			return fmt.Errorf("meili task %d: %s", ack.TaskUID, task.Error.Code)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(35 * time.Millisecond):
		}
	}
}

var settings = map[string]object{
	"scenes": {
		"searchableAttributes": strings.Fields("title performer_names performer_aliases studio_name parent_studio_name tags tag_aliases description"),
		"filterableAttributes": strings.Fields("id tag_ids tags whisparr_tag_ids custom_ids performer_ids studio_id parent_studio_id release_year resolution_tier video_codec has_pictures duration_minutes"),
		"sortableAttributes":   strings.Fields("release_date_unix added_at_unix duration_seconds title"),
		"faceting":             object{"maxValuesPerFacet": 100000}, "pagination": object{"maxTotalHits": 1000000}},
	"performers": {"searchableAttributes": []string{"name", "aliases"}, "filterableAttributes": []string{"id"}},
}

func (m *Manager) Revision(ctx context.Context) (int64, error) {
	var v int64
	e := m.db.QueryRowContext(ctx, "SELECT version FROM catalog_revision").Scan(&v)
	return v, e
}

// Ready permits authorized reads while the writer processes photo-only changes.
func (m *Manager) Ready(revision int64) bool {
	return revision != 0 && m.version.Load() == revision
}

func (m *Manager) Sync(ctx context.Context, force bool) error {
	return m.sync(ctx, force, func(string, int) {})
}
func (m *Manager) sync(ctx context.Context, force bool, progress func(string, int)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, e := m.Revision(ctx)
	if e != nil {
		return e
	}
	if !force && m.Ready(v) {
		return m.syncPhotos(ctx)
	}
	full := force || m.version.Load() == 0
	changes := map[string][]int64{}
	var revisions []int64
	dirty, err := m.db.QueryContext(ctx, "SELECT kind,doc_id,revision FROM search_changes")
	if err != nil {
		return err
	}
	for dirty.Next() {
		var name string
		var id, rev int64
		if e = dirty.Scan(&name, &id, &rev); e != nil {
			dirty.Close()
			return e
		}
		if name == "all" {
			full = true
		}
		changes[name] = append(changes[name], id)
		revisions = append(revisions, rev)
	}
	dirty.Close()
	if e = dirty.Err(); e != nil {
		return e
	}
	// An interrupted write has an unknown outcome. Rebuild on retry.
	m.version.Store(0)
	next := map[string]map[int64][32]byte{}
	swaps := []object{}
	for _, name := range []string{"scenes", "performers"} {
		progress(name, 0)
		target := name
		if full {
			target = name + "_rebuild"
			for _, idx := range []string{name, target} {
				if e = m.task(ctx, "PATCH", "/indexes/"+idx+"/settings", settings[name]); e != nil {
					return e
				}
			}
			if e = m.task(ctx, "DELETE", "/indexes/"+target+"/documents", nil); e != nil {
				return e
			}
			swaps = append(swaps, object{"indexes": []string{name, target}})
		}
		sqlText := "SELECT id,row_to_json(d) FROM search_scenes d"
		if name == "performers" {
			sqlText = "SELECT id,json_build_object('id',id,'name',name,'aliases',aliases) FROM performers"
		}
		var args []any
		if !full {
			next[name] = m.hashes[name]
			if len(changes[name]) == 0 {
				continue
			}
			sqlText += " WHERE id=ANY($1::bigint[])"
			args = append(args, changes[name])
		}
		rows, e := m.db.QueryContext(ctx, sqlText, args...)
		if e != nil {
			return e
		}
		defer rows.Close()
		seen := map[int64][32]byte{}
		if full {
			next[name] = seen
		}
		batch := []json.RawMessage{}
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			err := m.task(ctx, "POST", "/indexes/"+target+"/documents?primaryKey=id", batch)
			if err == nil {
				progress(name, len(batch))
			}
			batch = nil
			return err
		}
		for rows.Next() {
			var id int64
			var doc []byte
			if e = rows.Scan(&id, &doc); e != nil {
				return e
			}
			seen[id] = sha256.Sum256(doc)
			if full || m.hashes[name][id] != seen[id] {
				if name == "scenes" {
					doc, e = withTagAliases(doc)
					if e != nil {
						return e
					}
				}
				batch = append(batch, doc)
			}
			if len(batch) >= 500 {
				if e = flush(); e != nil {
					return e
				}
			}
		}
		if e = rows.Err(); e != nil {
			return e
		}
		if e = flush(); e != nil {
			return e
		}
		var deleted []int64
		if !full {
			for _, id := range changes[name] {
				if _, ok := seen[id]; !ok {
					deleted = append(deleted, id)
					delete(next[name], id)
				} else {
					next[name][id] = seen[id]
				}
			}
		}
		if len(deleted) > 0 {
			if e = m.task(ctx, "POST", "/indexes/"+name+"/documents/delete-batch", deleted); e != nil {
				return e
			}
		}
	}
	if full {
		progress("swap", 0)
		if e = m.task(ctx, "POST", "/swap-indexes", swaps); e != nil {
			return e
		}
	}
	if len(revisions) > 0 {
		if _, e = m.db.ExecContext(ctx, "DELETE FROM search_changes WHERE revision=ANY($1::bigint[])", revisions); e != nil {
			return e
		}
	}
	m.hashes = next
	m.version.Store(v)
	return nil
}

// Counts are sampled on demand by the admin monitor. Never expose the API key.
func (m *Manager) Counts(ctx context.Context) (map[string]int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	var stats struct {
		Indexes map[string]struct{ NumberOfDocuments int64 }
	}
	if err := m.call(ctx, "GET", "/stats", nil, &stats); err != nil {
		return nil, err
	}
	return map[string]int64{"scenes": stats.Indexes["scenes"].NumberOfDocuments, "performers": stats.Indexes["performers"].NumberOfDocuments}, nil
}

// Wait only for an already scheduled writer. A search never runs indexing
// work or uses stale facets when the visibility rules have changed.
func (m *Manager) Await(ctx context.Context, revision int64) error {
	if m.Ready(revision) {
		return nil
	}
	m.Changed()
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for !m.Ready(revision) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if m.version.Load() > revision {
			return nil
		}
	}
	return nil
}
