package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSnapshotFile(t *testing.T, dir, name, body string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTrimDecks(t *testing.T) {
	full := t.TempDir()
	writeSnapshotFile(t, full, "cards.json", `[
		{"id":"me01-076","localId":"076","name":"Riolu","setId":"me01"},
		{"id":"me01-001","localId":"001","name":"Bulbasaur","setId":"me01"},
		{"id":"sve-006","localId":"006","name":"Fighting Energy","setId":"sve"}
	]`)
	writeSnapshotFile(t, full, "sets.json", `[{"id":"me01","name":"Mega Evolution","abbreviation":{"official":"MEG"}}]`)
	writeSnapshotFile(t, full, "series/me.json", `{"id":"me"}`)
	writeSnapshotFile(t, full, "sets/me01.json", `{"id":"me01"}`)
	for _, id := range []string{"me01-076", "me01-001", "sve-006"} {
		writeSnapshotFile(t, full, "cards/"+id+".json", `{"id":"`+id+`"}`)
	}
	deckFile := filepath.Join(t.TempDir(), "deck.txt")
	if err := os.WriteFile(deckFile, []byte("Pokémon: 4\n4 Riolu MEG 76\n\nEnergy: 2\n2 Basic {F} Energy SVE 6\n1 Missing Card\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	other := filepath.Join(filepath.Dir(deckFile), "other.txt")
	if err := os.WriteFile(other, []byte("1 Bulbasaur MEG 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(t.TempDir(), "out")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--decks", deckFile, "--from", full, "--dir", dst}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	for _, f := range []string{"cards/me01-076.json", "cards/sve-006.json", "sets.json", "series/me.json", "sets/me01.json"} {
		if _, err := os.Stat(filepath.Join(dst, f)); err != nil {
			t.Errorf("missing %s", f)
		}
	}
	if _, err := os.Stat(filepath.Join(dst, "cards", "me01-001.json")); !os.IsNotExist(err) {
		t.Error("Bulbasaur should be left out")
	}

	// A glob after --decks arrives as extra arguments, which count too.
	dst2 := filepath.Join(t.TempDir(), "out2")
	if code := run([]string{"--from", full, "--dir", dst2, "--decks", deckFile, other}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dst2, "cards", "me01-001.json")); err != nil {
		t.Error("Bulbasaur from the second decklist should be kept")
	}
	if code := run([]string{"stray.txt"}, &stdout, &stderr); code != 2 {
		t.Errorf("stray argument: exit %d, want 2", code)
	}
	if !strings.Contains(stderr.String(), `"Missing Card"`) {
		t.Errorf("stderr should name the missing card: %s", stderr.String())
	}
	if !strings.Contains(stdout.String(), "wrote 2 card names") {
		t.Errorf("stdout = %q", stdout.String())
	}
}
