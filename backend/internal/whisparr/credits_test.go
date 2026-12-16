package whisparr

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestErosCredits(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RequestURI() != "/api/v3/credit?movieId=4" || r.Header.Get("X-Api-Key") != "test" {
			t.Errorf("unexpected request %s", r.URL)
			w.WriteHeader(404)
			return
		}
		fmt.Fprint(w, `[{"foreignId":"a","personName":"A","type":"cast"},{"performerForeignId":"b","personName":"B","type":"cast"},{"foreignId":"x","type":"crew","personName":"Staff"}]`)
	}))
	defer srv.Close()
	i := Instance{URL: srv.URL, Key: "test"}
	people := map[string]person{"a": {Name: "A"}}
	m := movie{ID: 1, PerformerForeignIDs: json.RawMessage(`["a","a"]`)}
	cast, ok := i.credits(t.Context(), m, people)
	if !ok || len(cast) != 1 || cast[0].PerformerForeignID != "a" {
		t.Fatal(cast, ok)
	}
	m.ID = 4
	m.PerformerForeignIDs = json.RawMessage(`["a","b"]`)
	cast, ok = i.credits(t.Context(), m, people)
	if !ok || len(cast) != 2 || cast[1].Performer.Name != "B" || cast[1].PerformerForeignID != "b" {
		t.Fatal(cast, ok)
	}
}
