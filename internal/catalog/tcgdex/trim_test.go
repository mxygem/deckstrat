package tcgdex

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/mxygem/deckstrat/internal/catalog"
)

func TestTrim(t *testing.T) {
	ctx := context.Background()
	full := t.TempDir()
	online := New(WithBaseURL(snapshotServer(t).URL))
	if err := Snapshot(ctx, online, full, []string{"me"}, nil); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "decks")
	missing, err := Trim(full, dst, []string{"mega lucario EX", "Ultra Ball"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(missing, []string{"Ultra Ball"}) {
		t.Errorf("missing = %q, want [Ultra Ball]", missing)
	}
	if _, err := os.Stat(filepath.Join(dst, "cards", "me01-001.json")); !os.IsNotExist(err) {
		t.Error("Bulbasaur should be left out")
	}

	c := New(WithBaseURL("http://offline.invalid/v2/en"), WithHTTPClient(&http.Client{Transport: Transport(dst, nil)}))
	card, err := c.GetByCode(ctx, "MEG", "77", "Mega Lucario ex")
	if err != nil {
		t.Fatal(err)
	}
	if card.ID != "me01-077" {
		t.Errorf("GetByCode: got %s, want me01-077", card.ID)
	}
	if _, err := c.Get(ctx, "me01-001"); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("Get trimmed card: err = %v, want ErrNotFound", err)
	}
	refs, err := c.Search(ctx, catalog.Query{Name: "Lucario"})
	if err != nil || len(refs) != 1 {
		t.Errorf("Search: %d refs, err %v; want 1", len(refs), err)
	}

	if _, err := Trim(full, full, nil); err == nil {
		t.Error("want error when source and destination match")
	}
}
