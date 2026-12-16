package whisparr

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// The credit endpoint flattens the performer and uses foreignId on newer Eros builds.
type castCredit struct {
	PersonName, ForeignID, PerformerForeignID, Type string
	Images                                          []image
}

func (i Instance) credits(ctx context.Context, m movie, people map[string]person) ([]credit, bool) {
	var ids, names []string
	if json.Unmarshal(m.PerformerForeignIDs, &ids) != nil {
		ids = nil
	}
	if json.Unmarshal(m.PerformerNames, &names) != nil {
		names = nil
	}

	// Prefer embedded credits and the bulk performer directory. Only fetch
	// per-movie data when these cannot supply the cast.
	var cast []credit
	seen := map[string]bool{}
	add := func(c credit) bool {
		ref := first(c.PerformerForeignID, c.Performer.ForeignID)
		p := people[ref]
		name := strings.TrimSpace(first(p.FullName, p.Name, c.Performer.Name, c.Performer.FullName))
		if name == "" {
			return false
		}
		key := first(ref, "name:"+name)
		if !seen[key] {
			seen[key] = true
			cast = append(cast, c)
		}
		return true
	}
	complete := true
	for _, c := range m.Credits {
		if !add(c) {
			complete = false
		}
	}
	for _, ref := range ids {
		if !seen[ref] && !add(credit{PerformerForeignID: ref}) {
			complete = false
		}
	}
	if complete && len(cast) > 0 && len(cast) >= len(names) {
		return cast, true
	}

	var rows []castCredit
	err := i.get(ctx, fmt.Sprintf("credit?movieId=%d", m.ID), &rows)
	if err == nil {
		complete = true
		for _, row := range rows {
			if row.Type != "" && !strings.EqualFold(row.Type, "cast") {
				continue
			}
			ref := first(row.PerformerForeignID, row.ForeignID)
			if !add(credit{PerformerForeignID: ref, Performer: person{Name: row.PersonName, Images: row.Images}}) {
				complete = false
			}
		}
		for _, ref := range ids {
			if !seen[ref] {
				complete = false
			}
		}
	}
	// Do not guess pairings between separately ordered lists of IDs and names.
	if len(cast) == 0 && len(names) == 1 && len(ids) == 1 && ids[0] != "" {
		add(credit{PerformerForeignID: ids[0], Performer: person{Name: names[0]}})
	}
	return cast, err == nil && complete && len(cast) >= len(names)
}
