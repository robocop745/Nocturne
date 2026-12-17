package search

import (
	"context"
	"crypto/sha256"
	"encoding/json"
)

// Called under the index writer lock. Read the queue and the documents in one
// snapshot. A second edit during indexing gets a new revision and survives
// acknowledgement. Failed batches stay queued for the next background pass.
func (m *Manager) syncPhotos(ctx context.Context) error {
	const limit = 500
	rows, err := m.db.QueryContext(ctx, `
   SELECT q.revision,d.id,row_to_json(d) FROM
   (SELECT scene_id,revision FROM photo_index_queue ORDER BY revision LIMIT $1) q
   JOIN search_scenes d ON d.id=q.scene_id`, limit)
	if err != nil {
		return err
	}
	defer rows.Close()
	var revisions []int64
	var batch []json.RawMessage
	hashes := make(map[int64][32]byte)
	for rows.Next() {
		var revision, id int64
		var doc []byte
		if err := rows.Scan(&revision, &id, &doc); err != nil {
			return err
		}
		revisions = append(revisions, revision)
		hash := sha256.Sum256(doc)
		if m.hashes["scenes"][id] == hash {
			continue
		}
		doc, err = withTagAliases(doc)
		if err != nil {
			return err
		}
		hashes[id] = hash
		batch = append(batch, doc)
	}
	if err := rows.Err(); err != nil || len(revisions) == 0 {
		return err
	}
	if len(batch) > 0 {
		if err := m.task(ctx, "POST", "/indexes/scenes/documents?primaryKey=id", batch); err != nil {
			// A timed-out request may still apply, so do not trust its old hashes.
			for id := range hashes {
				m.hashes["scenes"][id] = [32]byte{}
			}
			return err
		}
		for id, hash := range hashes {
			m.hashes["scenes"][id] = hash
		}
	}
	if _, err := m.db.ExecContext(ctx, "DELETE FROM photo_index_queue WHERE revision=ANY($1::bigint[])", revisions); err != nil {
		return err
	}
	if len(revisions) == limit {
		m.Changed()
	}
	return nil
}
