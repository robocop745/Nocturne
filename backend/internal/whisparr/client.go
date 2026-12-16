package whisparr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"nocturne/internal/imaging"
	"nocturne/internal/scanner"
	"strings"
	"time"
)

type Instance struct {
	ID       int64             `json:"id"`
	URL      string            `json:"url"`
	Mappings []scanner.Mapping `json:"mappings"`
	Key      string            `json:"-"`
}
type image struct{ CoverType, URL, RemoteURL string }
type person struct {
	Name, FullName, ForeignID, StashID, Gender string
	Aliases                                    []string
	Images                                     []image
}
type credit struct {
	PerformerForeignID string
	Performer          person
}
type studio struct {
	ForeignID, Title, Name string
	Images                 []image
}
type movie struct {
	ID, MovieFileID                                                                                    int64
	Title, Path, Overview, ReleaseDate, StudioTitle, StudioForeignID, StashID, ForeignID, RemotePoster string
	HasFile                                                                                            *bool
	MovieFile                                                                                          struct {
		ID                 int64
		Path, RelativePath string
	}
	Images  []image
	Tags    []int64
	Genres  []string
	Credits []credit
	// Eros versions differ in the shape of the optional summary fields.
	PerformerForeignIDs, PerformerNames json.RawMessage
}

var client = &http.Client{Timeout: 45 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type responseError int

func (e responseError) Error() string { return fmt.Sprintf("Whisparr HTTP %d", e) }
func (i Instance) get(ctx context.Context, path string, out any) error {
	req, e := http.NewRequestWithContext(ctx, "GET", i.URL+"/api/v3/"+path, nil)
	if e != nil {
		return e
	}
	req.Header.Set("X-Api-Key", i.Key)
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return responseError(res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 256<<20)).Decode(out)
}
func (i Instance) Test(ctx context.Context) error {
	var status struct{ Version string }
	if e := i.get(ctx, "system/status", &status); e != nil {
		return e
	}
	if status.Version == "" {
		return errors.New("missing version")
	}
	return nil
}
func (i Instance) cover(ctx context.Context, cache imaging.Cache, images []image, kind string, width int) string {
	base, _ := url.Parse(i.URL + "/")
	for _, img := range images {
		if kind != "" && !strings.EqualFold(img.CoverType, kind) {
			continue
		}
		for _, raw := range []string{img.URL, img.RemoteURL} {
			if raw == "" {
				continue
			}
			u, e := base.Parse(raw)
			if e != nil || u.User != nil {
				continue
			}
			same := u.Scheme == base.Scheme && u.Host == base.Host
			if !same && (u.Scheme != "https" || (u.Host != "stashdb.org" && !strings.HasSuffix(u.Host, ".stashdb.org"))) {
				continue
			}
			req, e := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
			if e != nil {
				continue
			}
			if same {
				req.Header.Set("X-Api-Key", i.Key)
			}
			res, e := client.Do(req)
			if e != nil {
				continue
			}
			if res.StatusCode == 200 {
				file, err := cache.Download(ctx, res.Body, width)
				res.Body.Close()
				if err == nil {
					return file
				}
			} else {
				res.Body.Close()
			}
		}
	}
	return ""
}
