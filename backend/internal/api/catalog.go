package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"net/http"
	"nocturne/internal/search"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

type obj = map[string]any
type directoryKey struct {
	uid, revision int64
	kind          string
}

type entity struct {
	hasImage bool
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Count    int      `json:"count"`
	Image    string   `json:"image,omitempty"`
	Source   string   `json:"source,omitempty"`
	Parent   int64    `json:"parent_id,omitempty"`
	Aliases  []string `json:"aliases,omitempty"`
	Gender   string   `json:"gender,omitempty"`
}
type catalog struct {
	s        *server
	k        signingKey
	r        *http.Request
	uid      int64
	images   string
	revision int64
}

func (c catalog) entities(kind string) ([]entity, error) { return c.entityList(kind, 0) }
func (c catalog) entityList(kind string, selected int64) ([]entity, error) {
	// Cache only unsigned rows. Each request gets fresh session-bound URLs
	// and an independent count slice for the current Meilisearch facets.
	key := directoryKey{c.uid, c.revision, kind}
	c.s.mu.Lock()
	list, hit := c.s.directories[key]
	c.s.mu.Unlock()
	if !hit {
		var err error
		list, err = c.queryEntities(kind)
		if err != nil {
			return nil, err
		}
		c.s.mu.Lock()
		if c.s.directories == nil || len(c.s.directories) >= 24 {
			c.s.directories = make(map[directoryKey][]entity)
		}
		c.s.directories[key] = list
		c.s.mu.Unlock()
	}
	result := slices.Clone(list)
	for i, v := range result {
		if v.hasImage && (selected == 0 || selected == v.ID || selected == v.Parent) {
			result[i].Image = c.k.url(c.r, strings.TrimSuffix(kind, "s"), v.ID)
		}
	}
	return result, nil
}

func (c catalog) queryEntities(kind string) ([]entity, error) {
	q := map[string]string{
		"performers": `SELECT p.id,p.name,count(*),p.image IS NOT NULL,'',0,p.aliases,coalesce(p.gender,'') FROM performers p JOIN scene_performers x ON x.performer_id=p.id WHERE x.scene_id IN (SELECT scene_id FROM visible_ids($1)) GROUP BY p.id`,
		"studios":    `SELECT p.id,p.name,count(*),p.image IS NOT NULL,'',coalesce(p.parent_id,0),'[]','' FROM studios p JOIN studios sub ON sub.id=p.id OR sub.parent_id=p.id JOIN scenes s ON s.studio_id=sub.id WHERE s.id IN (SELECT scene_id FROM visible_ids($1)) GROUP BY p.id`,
		"tags":       `SELECT t.id,t.name,count(*),false,t.source,0,'[]','' FROM tags t JOIN effective_tags x ON x.tag_id=t.id WHERE (t.owner_id IS NULL OR t.owner_id=$1) AND x.scene_id IN (SELECT scene_id FROM visible_ids($1)) GROUP BY t.id`,
	}[kind]
	rows, e := c.s.db.QueryContext(c.r.Context(), q+" ORDER BY 2,1", c.uid)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []entity{}
	for rows.Next() {
		var v entity

		var aliases []byte
		if e = rows.Scan(&v.ID, &v.Name, &v.Count, &v.hasImage, &v.Source, &v.Parent, &aliases, &v.Gender); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(aliases, &v.Aliases); e != nil {
			return nil, e
		}

		list = append(list, v)
	}
	return list, rows.Err()
}

const pageSize = search.PageSize

func pageOffset(r *http.Request, key string) (int, error) {
	raw := r.URL.Query().Get(key)
	if raw == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 1000000 {
		return 0, search.Invalid
	}
	return (n - 1) * pageSize, nil
}
func (c catalog) cards(kind string, id int64, ids []int64) ([]obj, error) {
	suffix := map[string]string{
		"recent":     " ORDER BY s.added_at DESC,s.id DESC LIMIT 20",
		"resume":     " AND i.progress_seconds>0 ORDER BY i.updated_at DESC LIMIT 20",
		"favorites":  " AND i.favorite ORDER BY i.updated_at DESC LIMIT 20",
		"performers": " AND EXISTS(SELECT FROM scene_performers WHERE scene_id=s.id AND performer_id=$2) ORDER BY s.added_at DESC,s.id DESC LIMIT 36 OFFSET $3",
		"studios":    " AND (st.id=$2 OR st.parent_id=$2) ORDER BY s.added_at DESC,s.id DESC LIMIT 36 OFFSET $3",
		"hits":       " AND s.id IN (SELECT value::bigint FROM jsonb_array_elements_text($2::jsonb)) ORDER BY array_position(ARRAY(SELECT value::bigint FROM jsonb_array_elements_text($2::jsonb)),s.id)",
	}[kind]
	args := []any{c.uid}
	if kind == "hits" {
		if len(ids) == 0 {
			return []obj{}, nil
		}
		data, _ := json.Marshal(ids)
		args = append(args, string(data))
	} else if id > 0 {
		offset, err := pageOffset(c.r, "page")
		if err != nil {
			return nil, err
		}
		args = append(args, id, offset)
	}
	rows, e := c.s.db.QueryContext(c.r.Context(), `SELECT s.id,s.poster IS NOT NULL,jsonb_strip_nulls(jsonb_build_object(
 'id',s.id,'title',s.title,'manual',s.manual,'photo_only',s.photo_only,'duration_seconds',coalesce(s.duration_seconds,0),'width',coalesce(s.width,0),'height',coalesce(s.height,0),
 'has_pictures',s.has_pictures,'picture_count',s.picture_count,'progress_seconds',coalesce(i.progress_seconds,0),'favorite',coalesce(i.favorite,false),'rating',i.rating,
 'studio',CASE WHEN st.id IS NOT NULL THEN jsonb_build_object('id',st.id,'name',st.name) END,
 'performers',coalesce((SELECT jsonb_agg(jsonb_build_object('id',p.id,'name',p.name) ORDER BY p.name) FROM performers p JOIN scene_performers sp ON sp.performer_id=p.id WHERE sp.scene_id=s.id),'[]')))
 FROM scenes s LEFT JOIN studios st ON st.id=s.studio_id LEFT JOIN user_scene_interactions i ON i.scene_id=s.id AND i.user_id=$1 WHERE s.id IN (SELECT scene_id FROM visible_ids($1))`+suffix, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	cards := []obj{}
	for rows.Next() {
		var sid int64
		var poster bool
		var raw []byte
		var item obj
		if e = rows.Scan(&sid, &poster, &raw); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(raw, &item); e != nil {
			return nil, e
		}
		item["id"] = sid
		if poster {
			item["poster"] = c.k.url(c.r, "poster", sid)
		}
		cards = append(cards, item)
	}
	return cards, rows.Err()
}
func (c catalog) home() (any, error) {
	out := obj{}
	for _, name := range []string{"resume", "recent", "favorites"} {
		cards, e := c.cards(name, 0, nil)
		if e != nil {
			return nil, e
		}
		out[name] = cards
	}
	sets, _, e := c.s.covers(c.r, c.k, c.uid, "", 0, 20, 0)
	out["sets"] = sets
	return out, e
}
func (c catalog) directory(kind string, id int64) (any, error) {
	list, e := c.entityList(kind, id)
	if e != nil || id == 0 {
		return list, e
	}
	var selected entity
	children := []entity{}
	for _, v := range list {
		if v.ID == id {
			selected = v
		}
		if v.Parent == id {
			children = append(children, v)
		}
	}
	if selected.ID == 0 {
		return nil, nil
	}
	cards, e := c.cards(kind, id, nil)
	if e != nil {
		return nil, e
	}
	offset, e := pageOffset(c.r, "set_page")
	if e != nil {
		return nil, e
	}
	sets, total, e := c.s.covers(c.r, c.k, c.uid, kind, id, pageSize, offset)
	if e != nil {
		return nil, e
	}
	meta := map[string]string{}
	if selected.Gender != "" {
		meta["Geschlecht"] = selected.Gender
	}
	return struct {
		entity
		Scenes   []obj             `json:"scenes"`
		SetCount int               `json:"set_count"`
		Sets     []photoSet        `json:"sets"`
		Studios  []entity          `json:"studios"`
		Metadata map[string]string `json:"metadata"`
	}{selected, cards, total, sets, children, meta}, nil
}
func resolutionFacets(facets map[string][]entity, counts map[string]int) {
	for id, tier := range search.Tiers {
		facets["resolutions"] = append(facets["resolutions"], entity{ID: id, Name: tier, Count: counts[tier]})
	}
	sort.Slice(facets["resolutions"], func(i, j int) bool { return facets["resolutions"][i].ID > facets["resolutions"][j].ID })
}

// A scope from find already contains only authorized IDs. Count facets on
// precisely this set while the index writer catches up. Preserve directory
// permissions by updating counts only on existing per-user entities.
func (c catalog) scopeCounts(facets map[string][]entity, ids []int64) error {
	rows, err := c.s.db.QueryContext(c.r.Context(), `WITH scope AS MATERIALIZED (
 SELECT id,studio_id FROM scenes WHERE id=ANY($1::bigint[])
 ), labels AS (
 SELECT x.scene_id,x.tag_id FROM scene_tags x JOIN scope s ON x.scene_id=s.id
 UNION SELECT ps.scene_id,x.tag_id FROM set_tags x JOIN picture_sets ps ON ps.id=x.set_id JOIN scope s ON ps.scene_id=s.id
 )
 SELECT 'tags',tag_id,count(*) FROM labels GROUP BY tag_id
 UNION ALL SELECT 'performers',performer_id,count(*) FROM scope s JOIN scene_performers x ON s.id=x.scene_id GROUP BY performer_id
 UNION ALL SELECT 'studios',st.id,count(*) FROM scope s JOIN studios sub ON sub.id=s.studio_id JOIN studios st ON st.id=sub.id OR st.id=sub.parent_id GROUP BY st.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	counts := map[string]map[int64]int{"tags": {}, "performers": {}, "studios": {}}
	for rows.Next() {
		var kind string
		var id int64
		var n int
		if err := rows.Scan(&kind, &id, &n); err != nil {
			return err
		}
		counts[kind][id] = n
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for kind, list := range facets {
		for i, v := range list {
			list[i].Count = counts[kind][v.ID]
		}
	}
	return nil
}

// An unfiltered page needs no text ranking. A nil scope means all visible
// scenes, an empty non-nil scope must return no matches.
func (c catalog) browse(facets map[string][]entity, page int, scope []int64) (any, error) {
	where := "id IN (SELECT scene_id FROM visible_ids($1))"
	var arg any = c.uid
	if scope != nil {
		if err := c.scopeCounts(facets, scope); err != nil {
			return nil, err
		}
		where = "id=ANY($1::bigint[])"
		arg = scope
	}
	rows, err := c.s.db.QueryContext(c.r.Context(), `SELECT id,coalesce(resolution_tier,'')
 FROM search_scenes WHERE `+where+" ORDER BY added_at_unix DESC,id DESC", arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	ids := []int64{}
	total := 0
	for rows.Next() {
		var id int64
		var tier string
		if err := rows.Scan(&id, &tier); err != nil {
			return nil, err
		}
		counts[tier]++
		if total >= (page-1)*search.PageSize && len(ids) < search.PageSize {
			ids = append(ids, id)
		}
		total++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	cards, err := c.cards("hits", 0, ids)
	if err != nil {
		return nil, err
	}
	resolutionFacets(facets, counts)
	return obj{"scenes": cards, "total": total, "facets": facets}, nil
}

func (c catalog) find(suggest bool) (any, error) {
	ctx := c.r.Context()
	facets := map[string][]entity{}
	fields := map[int64]string{}
	for _, kind := range []string{"tags", "performers", "studios"} {
		list, e := c.entities(kind)
		if e != nil {
			return nil, e
		}
		facets[kind] = list
	}
	for _, v := range facets["tags"] {
		fields[v.ID] = map[string]string{"custom": "custom_ids", "local": "tag_ids", "stashdb": "tag_ids", "whisparr": "whisparr_tag_ids"}[v.Source]
	}
	params := c.r.URL.Query()
	f, e := search.Parse(params, fields)
	if e != nil {
		return nil, e
	}
	index := c.s.index
	delete(params, "page")
	plain := !suggest && len(params) == 0
	if plain && !index.Ready(c.revision) {
		return c.browse(facets, f.Page, nil)
	}
	// Apply completeness filters to the authorized scope before facet counts and paging.
	rows, e := c.s.db.QueryContext(ctx, `SELECT s.id,
 CASE $4::text WHEN 'thumbnail' THEN coalesce(s.poster,'') ELSE '' END
 FROM scenes s LEFT JOIN user_scene_interactions i ON i.scene_id=s.id AND i.user_id=$1
 WHERE s.id IN (SELECT scene_id FROM visible_ids($1)) AND (NOT $6 OR s.has_pictures) AND (NOT $5 OR s.manual) AND (NOT s.photo_only OR $4 <> 'trickplay') AND (NOT $2 OR i.favorite) AND (NOT $3 OR coalesce(i.watch_count,0)=0)
 AND ($4 <> 'trickplay' OR NOT EXISTS (SELECT FROM preview_ready r WHERE r.scene_id=s.id AND r.path=s.path))
 AND ($4 <> 'performers' OR NOT EXISTS (SELECT FROM scene_performers sp WHERE sp.scene_id=s.id))
 AND ($4 <> 'tags' OR NOT EXISTS (SELECT FROM scene_tags st JOIN tags t ON t.id=st.tag_id WHERE st.scene_id=s.id AND t.source IN ('stashdb','whisparr')))`, c.uid, f.Favorite, f.Unseen, f.Missing, f.Manual, f.Pictures)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	ids := []int64{}
	var images *os.Root
	if f.Missing == "thumbnail" {
		images, _ = os.OpenRoot(c.images)
		if images != nil {
			defer images.Close()
		}
	}
	for rows.Next() {
		var id int64
		var asset string
		if e = rows.Scan(&id, &asset); e != nil {
			return nil, e
		}
		if f.Missing == "thumbnail" && images != nil && imageKey.MatchString(asset) {
			if info, err := images.Stat(asset); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
				continue
			}
		}
		ids = append(ids, id)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	scoped := !suggest && !plain && f.ScopedOnly()
	if scoped && !index.Ready(c.revision) {
		index.Changed()
		return c.browse(facets, f.Page, ids)
	}
	if !plain && !index.Ready(c.revision) {
		if e = index.Await(ctx, c.revision); e != nil {
			return nil, e
		}
	}
	// SQL has already applied the live photo flag. Do not intersect it with
	// an older indexed flag while the scanner is publishing a batch.
	f.Pictures = false
	searchCtx := ctx
	if plain || scoped {
		// Leave time for the SQL fallback within the HTTP write deadline.
		var cancel context.CancelFunc
		searchCtx, cancel = context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
	}
	res, e := index.Find(searchCtx, f, ids, false)
	if e != nil && scoped && ctx.Err() == nil {
		return c.browse(facets, f.Page, ids)
	}
	if e != nil && plain && ctx.Err() == nil {
		return c.browse(facets, f.Page, nil)
	}
	if e != nil {
		return nil, e
	}
	var hits []int64
	for _, hit := range res.Hits {
		hits = append(hits, hit.ID)
	}
	cards, e := c.cards("hits", 0, hits)
	if e != nil {
		return nil, e
	}
	if suggest {
		people := map[int64]entity{}
		var scope []int64
		for _, p := range facets["performers"] {
			people[p.ID] = p
			scope = append(scope, p.ID)
		}
		matches, e := index.Find(ctx, f, scope, true)
		if e != nil {
			return nil, e
		}
		performers, tags := []entity{}, []entity{}
		for _, hit := range matches.Hits {
			if p, ok := people[hit.ID]; ok {
				performers = append(performers, p)
			}
		}
		for _, v := range facets["tags"] {
			if search.MatchesTag(v.Name, f.Q) {
				tags = append(tags, v)
			}
		}
		return obj{"scenes": cards[:min(6, len(cards))], "performers": performers, "tags": tags[:min(8, len(tags))]}, nil
	}
	d := res.FacetDistribution
	for kind, list := range facets {
		for i, v := range list {
			field := fields[v.ID]
			switch kind {
			case "performers":
				field = "performer_ids"
			case "studios":
				field = "studio_id"
			}
			list[i].Count = d[field][fmt.Sprint(v.ID)]
		}
	}
	subcounts := map[int64]int{}
	for _, child := range facets["studios"] {
		subcounts[child.Parent] += child.Count
	}
	for i, v := range facets["studios"] {
		facets["studios"][i].Count += subcounts[v.ID]
	}
	resolutionFacets(facets, d["resolution_tier"])
	return obj{"scenes": cards, "total": res.TotalHits, "facets": facets}, nil
}
func (s *server) catalogRoutes(router chi.Router, k signingKey, images string) {
	for _, route := range []string{"home", "search", "suggest", "tags", "performers", "performers/{id}", "studios", "studios/{id}"} {
		router.Get("/api/"+route, func(w http.ResponseWriter, r *http.Request) {
			u, e := s.current(r)
			if e != nil {
				w.WriteHeader(401)
				return
			}
			c := catalog{s: s, k: k, r: r, uid: u.ID, images: images}
			var id int64
			if raw := chi.URLParam(r, "id"); raw != "" {
				id, e = strconv.ParseInt(raw, 10, 64)
				if e != nil || id <= 0 {
					w.WriteHeader(404)
					return
				}
			}
			for attempt := 0; attempt < 3; attempt++ {
				rev, e := s.index.Revision(r.Context())
				if e != nil {
					break
				}
				c.revision = rev
				var data any
				switch route {
				case "home":
					data, e = c.home()
				case "search", "suggest":
					data, e = c.find(route == "suggest")
				default:
					data, e = c.directory(strings.Split(route, "/")[0], id)
				}
				if errors.Is(e, search.Invalid) {
					w.WriteHeader(400)
					return
				}
				if e != nil {
					break
				}
				now, e := s.index.Revision(r.Context())
				if e != nil {
					break
				}
				if now != rev {
					continue
				}
				if data == nil {
					w.WriteHeader(404)
					return
				}
				respond(w, 200, data)
				return
			}
			w.WriteHeader(503)
		})
	}
	s.writeRoutes(router)
}
