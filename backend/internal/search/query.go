package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

var Invalid = errors.New("invalid filter")

const PageSize = 36

type Filters struct {
	Q, Missing                         string
	Page                               int
	Favorite, Unseen, Manual, Pictures bool
	clauses                            []string
}

var Tiers = map[int64]string{480: "SD", 720: "720p", 1080: "1080p", 2160: "4K"}

func values(p url.Values, names ...string) []string {
	var out []string
	for _, key := range names {
		for _, v := range p[key] {
			out = append(out, strings.Split(v, ",")...)
		}
	}
	return out
}
func Parse(p url.Values, tagFields map[int64]string) (Filters, error) {
	f := Filters{Q: strings.TrimSpace(p.Get("q")), Page: 1, Missing: p.Get("missing")}
	switch f.Missing {
	case "", "performers", "tags", "thumbnail", "trickplay":
	default:
		return f, Invalid
	}
	if v := p.Get("page"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 27778 {
			return f, Invalid
		}
		f.Page = n
	}
	for _, g := range []struct{ key, alias, field string }{
		{"tag", "include_tags", ""}, {"exclude", "exclude_tags", ""}, {"performer", "performers", "performer_ids"}, {"studio", "studios", "studio_id"}, {"height", "resolution", "resolution_tier"}, {"year", "release_year", "release_year"},
	} {
		op := "OR"
		if g.key == "tag" || g.key == "performer" {
			op = strings.ToUpper(p.Get(g.key + "_mode"))
			if op == "" {
				op = "AND"
			}
			if op != "AND" && op != "OR" {
				return f, Invalid
			}
		}
		var group []string
		for _, raw := range values(p, g.key, g.alias) {
			if g.key == "height" {
				switch strings.ToLower(raw) {
				case "4k", "2160p":
					raw = "2160"
				case "sd":
					raw = "480"
				default:
					raw = strings.TrimSuffix(raw, "p")
				}
			}
			n, e := strconv.ParseInt(raw, 10, 64)
			if e != nil || n <= 0 {
				return f, Invalid
			}
			field := g.field
			if field == "" {
				field = tagFields[n]
				if field == "" {
					group = append(group, "id = -1")
					continue
				}
			}
			term := fmt.Sprintf("%s = %d", field, n)
			if g.key == "studio" {
				term = fmt.Sprintf("(%s OR parent_studio_id = %d)", term, n)
			}
			if g.key == "height" {
				tier := Tiers[n]
				if tier == "" {
					return f, Invalid
				}
				term = fmt.Sprintf("resolution_tier = %q", tier)
			}
			group = append(group, term)
		}
		if len(group) > 0 {
			clause := "(" + strings.Join(group, " "+op+" ") + ")"
			if g.key == "exclude" {
				clause = "NOT " + clause
			}
			f.clauses = append(f.clauses, clause)
		}
	}
	for k, expr := range map[string]string{"min_duration": "duration_minutes >=", "max_duration": "duration_minutes <=", "duration": "duration_minutes =", "min_year": "release_year >=", "max_year": "release_year <="} {
		if v := p.Get(k); v != "" {
			n, e := strconv.ParseUint(v, 10, 32)
			if e != nil {
				return f, Invalid
			}
			f.clauses = append(f.clauses, fmt.Sprintf("%s %d", expr, n))
		}
	}
	for _, k := range []string{"manual", "favorite", "favorites_only", "unseen", "unwatched_only", "pictures", "has_pictures"} {
		if !p.Has(k) {
			continue
		}
		yes, e := strconv.ParseBool(p.Get(k))
		if e != nil {
			return f, Invalid
		}
		if !yes {
			continue
		}
		switch k {
		case "manual":
			f.Manual = true
		case "favorite", "favorites_only":
			f.Favorite = true
		case "unseen", "unwatched_only":
			f.Unseen = true
		default:
			f.Pictures = true
		}
	}
	return f, nil
}

// ScopedOnly is true when the SQL permission and completeness query has
// applied every filter and no text ranking or index clause remains.
func (f Filters) ScopedOnly() bool { return f.Q == "" && len(f.clauses) == 0 }

type Result struct {
	Hits              []struct{ ID int64 }
	TotalHits         int
	FacetDistribution map[string]map[string]int
}

func (m *Manager) Find(ctx context.Context, f Filters, allowed []int64, people bool) (Result, error) {
	var result Result
	// The mandatory SQL-derived scope includes whitelist, deny rules and account-specific filters.
	if len(allowed) == 0 {
		return result, nil
	}
	ids, _ := json.Marshal(allowed)
	scope := "id IN " + string(ids)
	body := object{"q": f.Q, "attributesToRetrieve": []string{"id"}, "filter": scope, "limit": 8}
	idx := "performers"
	if !people {
		idx = "scenes"
		clauses := append([]string{scope}, f.clauses...)
		if f.Pictures {
			clauses = append(clauses, "has_pictures = true")
		}
		body["filter"] = clauses
		body["page"] = f.Page
		body["hitsPerPage"] = PageSize
		delete(body, "limit")
		body["facets"] = strings.Fields("tag_ids whisparr_tag_ids custom_ids performer_ids studio_id resolution_tier")
		if f.Q == "" {
			body["sort"] = []string{"added_at_unix:desc"}
		}
	}
	e := m.call(ctx, "POST", "/indexes/"+idx+"/search", body, &result)
	return result, e
}
