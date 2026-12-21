package tcgdex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mxygem/deckstrat/internal/catalog"
)

// snapshotServer serves one series ("me") with one set ("me01") holding
// two fixture cards, Bulbasaur and Mega Lucario ex.
func snapshotServer(t *testing.T) *httptest.Server {
	t.Helper()
	set := map[string]any{}
	b, err := os.ReadFile(filepath.Join("testdata", "sets", "me01.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &set); err != nil {
		t.Fatal(err)
	}
	set["cards"] = []map[string]string{
		{"id": "me01-001", "localId": "001", "name": "Bulbasaur"},
		{"id": "me01-077", "localId": "077", "name": "Mega Lucario ex"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		switch {
		case r.URL.Path == "/series/me":
			w.Write([]byte(`{"id":"me","name":"Mega Evolution","sets":[{"id":"me01","name":"Mega Evolution"}]}`))
		case r.URL.Path == "/sets/me01":
			json.NewEncoder(w).Encode(set)
		case len(parts) == 2 && parts[0] == "cards":
			serveFile(w, r, filepath.Join("cards", parts[1]+".json"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSnapshotAndMirror(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	online := New(WithBaseURL(snapshotServer(t).URL))
	if err := Snapshot(ctx, online, dir, []string{"me"}, nil); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"cards.json", "sets.json", "series/me.json", "sets/me01.json", "cards/me01-001.json", "cards/me01-077.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("snapshot is missing %s", f)
		}
	}

	// The base URL points nowhere: every answer must come from the mirror.
	c := New(WithBaseURL("http://offline.invalid/v2/en"), WithHTTPClient(&http.Client{Transport: Transport(dir, nil)}))

	card, err := c.Get(ctx, "me01-077")
	if err != nil {
		t.Fatal(err)
	}
	if card.Name != "Mega Lucario ex" || card.SetCode != "MEG" || card.Series != "me" {
		t.Errorf("Get: got %s %s %s", card.Name, card.SetCode, card.Series)
	}

	card, err = c.GetByCode(ctx, "MEG", "77", "Mega Lucario ex")
	if err != nil {
		t.Fatal(err)
	}
	if card.ID != "me01-077" {
		t.Errorf("GetByCode: got %s, want me01-077", card.ID)
	}

	refs, err := c.Search(ctx, catalog.Query{Name: "lucario"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "me01-077" {
		t.Errorf("Search contains: got %+v", refs)
	}
	refs, err = c.Search(ctx, catalog.Query{Name: "lucario", Exact: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 0 {
		t.Errorf("Search exact: got %+v, want none", refs)
	}
	refs, err = c.Search(ctx, catalog.Query{Name: "bulbasaur", Exact: true, SetID: "me01"})
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 1 || refs[0].ID != "me01-001" {
		t.Errorf("Search exact in set: got %+v", refs)
	}

	ids, err := c.SetIDsForCode(ctx, "MEG")
	if err != nil || len(ids) != 1 || ids[0] != "me01" {
		t.Errorf("SetIDsForCode: got %v, %v", ids, err)
	}
	sets, err := c.SeriesSets(ctx, "me")
	if err != nil || len(sets) != 1 || sets[0] != "me01" {
		t.Errorf("SeriesSets: got %v, %v", sets, err)
	}
	cards, err := c.SetCards(ctx, "me01")
	if err != nil || len(cards) != 2 {
		t.Errorf("SetCards: got %v, %v", cards, err)
	}

	if _, err := c.Get(ctx, "sv03-125"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("Get of a card not in the snapshot: got %v, want ErrNotFound", err)
	}
}

func TestMirrorWithoutSnapshot(t *testing.T) {
	c := New(WithBaseURL("http://offline.invalid/v2/en"), WithHTTPClient(&http.Client{Transport: NewMirror(t.TempDir())}))
	_, err := c.Get(context.Background(), "me01-077")
	if err == nil || !strings.Contains(err.Error(), "cmd/snapshot") {
		t.Errorf("got %v, want an error that says how to build the snapshot", err)
	}
}

func TestTransportOnline(t *testing.T) {
	online := http.DefaultTransport
	if got := Transport("", online); got != online {
		t.Error("an empty offline dir should keep the online transport")
	}
}
