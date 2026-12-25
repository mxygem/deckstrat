package tcgdex

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/mxygem/deckstrat/internal/catalog"
)

// Trim copies the snapshot in src to dst, keeping only the cards named
// in names, in every printing. Names match like an exact search: case
// is ignored, and a suffix such as " (Delta Species)" is dropped first.
// Series and set files are copied whole, so set code lookups still
// work. It returns the names that matched no card.
func Trim(src, dst string, names []string) (missing []string, err error) {
	if filepath.Clean(src) == filepath.Clean(dst) {
		return nil, fmt.Errorf("trim: source and destination are both %s", src)
	}
	var cards []indexCard
	if err := readJSON(filepath.Join(src, "cards.json"), &cards); err != nil {
		return nil, fmt.Errorf("trim: reading %s: %w", src, err)
	}
	want := map[string]bool{}
	for _, n := range names {
		want[strings.ToLower(n)] = false
	}

	kept := []indexCard{}
	for _, c := range cards {
		key := strings.ToLower(c.Name)
		if _, ok := want[key]; !ok {
			key = strings.ToLower(catalog.RuleName(c.Name))
			if _, ok := want[key]; !ok {
				continue
			}
		}
		want[key] = true
		if err := copyFile(src, dst, filepath.Join("cards", c.ID+".json")); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		kept = append(kept, c)
	}

	for _, sub := range []string{"series", "sets"} {
		entries, err := os.ReadDir(filepath.Join(src, sub))
		if err != nil {
			return nil, fmt.Errorf("trim: %w", err)
		}
		for _, e := range entries {
			if e.Type().IsRegular() {
				if err := copyFile(src, dst, filepath.Join(sub, e.Name())); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := copyFile(src, dst, "sets.json"); err != nil {
		return nil, err
	}
	if err := writeJSON(dst, "cards.json", kept); err != nil {
		return nil, err
	}

	for _, n := range names {
		if !want[strings.ToLower(n)] {
			missing = append(missing, n)
		}
	}
	return missing, nil
}

func copyFile(src, dst, name string) error {
	b, err := os.ReadFile(filepath.Join(src, name))
	if err != nil {
		return err
	}
	return writeFile(dst, name, b)
}
