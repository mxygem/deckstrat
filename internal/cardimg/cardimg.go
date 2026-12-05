// Package cardimg indexes a directory of card images and resolves each
// file to a catalog card from its filename.
//
// Image filenames follow "NNN - Name Set Name Code Number.jpg", as in
// "010 - Mega Meganium Ex Ascended Heroes Asc 010.jpg". The set code and
// collector number identify the printing; the name is used to break ties
// when a code is shared.
package cardimg

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/mxygem/deckstrat/internal/catalog"
)

// Ref is one image file's parsed identity.
type Ref struct {
	Path   string `json:"path"`
	Set    string `json:"set"`    // folder slug, e.g. "ascended-heroes"
	Code   string `json:"code"`   // set code from the filename, e.g. "Asc"
	Number string `json:"number"` // collector number, e.g. "010"
	Name   string `json:"name"`   // card name parsed from the filename
}

// Entry is one image and the card it resolved to.
type Entry struct {
	Ref   Ref           `json:"ref"`
	Card  *catalog.Card `json:"card,omitempty"`
	Error string        `json:"error,omitempty"`
}

// Index is a directory's images with the cards they resolved to.
type Index struct {
	Root   string  `json:"root"`
	Images []Entry `json:"images"`
}

// Stats counts an index.
type Stats struct {
	Images     int
	Resolved   int
	Unresolved int
}

// Count returns the index's totals.
func (ix *Index) Count() Stats {
	s := Stats{Images: len(ix.Images)}
	for _, e := range ix.Images {
		if e.Card != nil {
			s.Resolved++
		} else {
			s.Unresolved++
		}
	}
	return s
}

var (
	leadingRe = regexp.MustCompile(`^(?:\d+\s*-\s*|-\s*)`)
	numberRe  = regexp.MustCompile(`^[A-Za-z0-9]+$`)
	codeRe    = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]*$`)
)

// Parse reads a filename into a Ref. It reports false for names that do
// not carry a set code and number.
func Parse(path string) (Ref, bool) {
	set := filepath.Base(filepath.Dir(path))
	base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	rest := leadingRe.ReplaceAllString(base, "")
	fields := strings.Fields(rest)
	if len(fields) < 2 {
		return Ref{}, false
	}
	number := fields[len(fields)-1]
	code := fields[len(fields)-2]
	if !numberRe.MatchString(number) || !codeRe.MatchString(code) {
		return Ref{}, false
	}
	name := trimSetName(strings.Join(fields[:len(fields)-2], " "), set)
	return Ref{Path: path, Set: set, Code: code, Number: number, Name: name}, true
}

// trimSetName drops the set name from the end of a parsed card name. The
// filename may carry only part of the set name once the code and number
// are removed ("Professor Elm Best Of" for "Best Of Game"), so it matches
// the longest suffix of the name against a prefix of the set name.
func trimSetName(name, slug string) string {
	words := strings.Fields(name)
	setWords := strings.Fields(strings.ReplaceAll(slug, "-", " "))
	k := 0
	for i := 1; i <= len(setWords) && i <= len(words); i++ {
		tail := normalize(strings.Join(words[len(words)-i:], " "))
		head := normalize(strings.Join(setWords[:i], " "))
		if tail == head {
			k = i
		}
	}
	if k == 0 {
		return name
	}
	return strings.Join(words[:len(words)-k], " ")
}

func normalize(s string) string {
	s = strings.ToLower(strings.NewReplacer("é", "e", "É", "e", "’", "'").Replace(s))
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Slug turns a set name into a folder slug: "Ascended Heroes" becomes
// "ascended-heroes".
func Slug(name string) string {
	return strings.ReplaceAll(normalize(name), " ", "-")
}

// Options controls Build.
type Options struct {
	// Workers is how many images to resolve at once. Zero means 8.
	Workers int
	// SlugToSets maps a folder slug to the set IDs it may hold, including
	// subsets such as "swsh10tg" for "astral-radiance".
	SlugToSets map[string][]string
	// Progress, if set, is called after each image.
	Progress func(done, total int)
}

// Build walks root and resolves every image file it finds.
func Build(ctx context.Context, root string, cat catalog.Catalog, opts Options) (*Index, error) {
	paths, err := imageFiles(root)
	if err != nil {
		return nil, err
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = 8
	}
	ix := &Index{Root: root, Images: make([]Entry, len(paths))}
	var (
		mu   sync.Mutex
		done int
		wg   sync.WaitGroup
	)
	jobs := make(chan int)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				e := Entry{Ref: Ref{Path: paths[i]}}
				ref, ok := Parse(paths[i])
				if !ok {
					e.Error = "filename has no set code and number"
				} else {
					e.Ref = ref
					card, err := Resolve(ctx, cat, ref, opts.SlugToSets[ref.Set])
					switch {
					case err != nil:
						e.Error = err.Error()
					case card == nil:
						e.Error = "no matching card in the catalog"
					default:
						e.Card = card
					}
				}
				ix.Images[i] = e
				mu.Lock()
				done++
				if opts.Progress != nil {
					opts.Progress(done, len(paths))
				}
				mu.Unlock()
			}
		}()
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	sort.Slice(ix.Images, func(i, j int) bool { return ix.Images[i].Ref.Path < ix.Images[j].Ref.Path })
	return ix, nil
}

func imageFiles(root string) ([]string, error) {
	var paths []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".jpg", ".jpeg", ".png", ".webp":
			paths = append(paths, path)
		}
		return nil
	})
	return paths, err
}

// Resolve finds the catalog card for a Ref. It tries the filename's set
// code first, then each set ID for the image's folder, then a name search
// inside those sets. A nil card with a nil error means nothing matched.
func Resolve(ctx context.Context, cat catalog.Catalog, ref Ref, setIDs []string) (*catalog.Card, error) {
	if card, err := byCode(ctx, cat, ref); err != nil || card != nil {
		return card, err
	}
	for _, setID := range setIDs {
		for _, n := range numberVariants(ref.Number) {
			card, err := cat.Get(ctx, setID+"-"+n)
			if err != nil {
				if !isNotFound(err) {
					return nil, err
				}
				continue
			}
			if ref.Name == "" || catalog.NamesAgree(ref.Name, card.Name) {
				return card, nil
			}
		}
	}
	if ref.Name != "" {
		for _, setID := range setIDs {
			refs, err := cat.Search(ctx, catalog.Query{Name: ref.Name, Exact: true, SetID: setID})
			if err != nil {
				return nil, err
			}
			var match []catalog.Ref
			for _, r := range refs {
				if catalog.NamesAgree(ref.Name, r.Name) {
					match = append(match, r)
				}
			}
			if len(match) == 1 {
				return cat.Get(ctx, match[0].ID)
			}
		}
	}
	return nil, nil
}

func byCode(ctx context.Context, cat catalog.Catalog, ref Ref) (*catalog.Card, error) {
	if !codeRe.MatchString(ref.Code) {
		return nil, nil
	}
	card, err := cat.GetByCode(ctx, ref.Code, ref.Number, ref.Name)
	if isNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// GetByCode returns the card at the number when no name agrees. That
	// may be a different card than the photo shows, so fall through to the
	// set and name lookups instead.
	if ref.Name != "" && !catalog.NamesAgree(ref.Name, card.Name) {
		return nil, nil
	}
	return card, nil
}

func numberVariants(n string) []string {
	out := []string{n}
	if t := strings.TrimLeft(n, "0"); t != "" && t != n {
		out = append(out, t)
	}
	if len(n) < 3 {
		out = append(out, fmt.Sprintf("%03s", n))
	}
	return out
}

func isNotFound(err error) bool {
	return errors.Is(err, catalog.ErrNotFound)
}

// NamedSet is a set's ID and display name.
type NamedSet struct {
	ID   string
	Name string
}

// SlugMap groups set IDs by the folder slug of their name. A subset whose
// ID starts with a main set's ID (swsh10tg under swsh10) is added to the
// main set's slug, because its images live in the same folder.
func SlugMap(sets []NamedSet) map[string][]string {
	m := map[string][]string{}
	for _, s := range sets {
		slug := Slug(s.Name)
		m[slug] = append(m[slug], s.ID)
	}
	for _, s := range sets {
		for _, main := range sets {
			if s.ID != main.ID && strings.HasPrefix(s.ID, main.ID) {
				slug := Slug(main.Name)
				m[slug] = append(m[slug], s.ID)
			}
		}
	}
	for slug, ids := range m {
		sort.Strings(ids)
		m[slug] = slices.Compact(ids)
	}
	return m
}
