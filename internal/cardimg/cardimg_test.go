package cardimg

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/mxygem/deckstrat/internal/catalog"
	"github.com/mxygem/deckstrat/internal/catalog/catalogtest"
)

func TestParse(t *testing.T) {
	tests := []struct {
		path string
		want Ref
	}{
		{
			path: "/cards/151/001 - Bulbasaur 151 Mew 001.jpg",
			want: Ref{Set: "151", Code: "Mew", Number: "001", Name: "Bulbasaur"},
		},
		{
			path: "/cards/black-white-promos/- Altaria Black White Promos Bwp Bw48.jpg",
			want: Ref{Set: "black-white-promos", Code: "Bwp", Number: "Bw48", Name: "Altaria"},
		},
		{
			path: "/cards/best-of-game/3 - Professor Elm Best Of Game 3.jpg",
			want: Ref{Set: "best-of-game", Code: "Game", Number: "3", Name: "Professor Elm"},
		},
		{
			path: "/cards/ascended-heroes/010 - Mega Meganium Ex Ascended Heroes Asc 010.jpg",
			want: Ref{Set: "ascended-heroes", Code: "Asc", Number: "010", Name: "Mega Meganium Ex"},
		},
	}
	for _, tt := range tests {
		got, ok := Parse(tt.path)
		if !ok {
			t.Fatalf("Parse(%q) failed", tt.path)
		}
		got.Path = ""
		if got != tt.want {
			t.Errorf("Parse(%q) = %+v, want %+v", tt.path, got, tt.want)
		}
	}
	if _, ok := Parse("/cards/151/Bulbasaur.jpg"); ok {
		t.Error("Parse accepted a filename with no code and number")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Ascended Heroes":            "ascended-heroes",
		"Pokémon Futsal Promos 2020": "pokemon-futsal-promos-2020",
		"Black & White":              "black-white",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolve(t *testing.T) {
	cat := &catalogtest.Fake{Cards: []catalog.Card{
		{ID: "sv03.5-001", Name: "Bulbasaur", SetID: "sv03.5", SetCode: "MEW", Number: "001", Category: catalog.Pokemon},
		{ID: "sv03.5-002", Name: "Ivysaur", SetID: "sv03.5", SetCode: "MEW", Number: "002", Category: catalog.Pokemon},
	}}
	ctx := context.Background()

	// By the filename's set code.
	card, err := Resolve(ctx, cat, Ref{Code: "Mew", Number: "001", Name: "Bulbasaur"}, nil)
	if err != nil || card == nil || card.ID != "sv03.5-001" {
		t.Fatalf("by code: %v, %v", card, err)
	}

	// By the folder's set ID when the code is unusable.
	card, err = Resolve(ctx, cat, Ref{Code: "Nope", Number: "1", Name: "Ivysaur"}, []string{"sv03.5"})
	if err != nil || card == nil || card.ID != "sv03.5-002" {
		t.Fatalf("by set ID: %v, %v", card, err)
	}

	// Nothing matches.
	card, err = Resolve(ctx, cat, Ref{Code: "Nope", Number: "99", Name: "Missing"}, []string{"sv03.5"})
	if err != nil || card != nil {
		t.Fatalf("missing card: %v, %v", card, err)
	}
}

func TestBuild(t *testing.T) {
	dir := t.TempDir()
	setDir := filepath.Join(dir, "151")
	if err := os.MkdirAll(setDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(setDir, "001 - Bulbasaur 151 Mew 001.jpg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cat := &catalogtest.Fake{Cards: []catalog.Card{
		{ID: "sv03.5-001", Name: "Bulbasaur", SetID: "sv03.5", SetCode: "MEW", Number: "001", Category: catalog.Pokemon},
	}}
	ix, err := Build(context.Background(), dir, cat, Options{Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	if got := ix.Count(); got.Images != 1 || got.Resolved != 1 {
		t.Fatalf("Count = %+v", got)
	}
	if ix.Images[0].Card.ID != "sv03.5-001" {
		t.Errorf("resolved %v", ix.Images[0].Card)
	}
}

func TestSlugMap(t *testing.T) {
	m := SlugMap([]NamedSet{
		{ID: "swsh10", Name: "Astral Radiance"},
		{ID: "swsh10tg", Name: "Astral Radiance Trainer Gallery"},
		{ID: "sv03.5", Name: "151"},
	})
	if got := m["astral-radiance"]; len(got) != 2 || got[0] != "swsh10" || got[1] != "swsh10tg" {
		t.Errorf("astral-radiance = %v", got)
	}
	if got := m["151"]; len(got) != 1 || got[0] != "sv03.5" {
		t.Errorf("151 = %v", got)
	}
}
