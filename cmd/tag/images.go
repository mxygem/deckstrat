package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	flag "github.com/mxygem/deckstrat/internal/cli"

	"github.com/mxygem/deckstrat/internal/cardimg"
	"github.com/mxygem/deckstrat/internal/catalog"
	"github.com/mxygem/deckstrat/internal/tag"
)

// images indexes a directory of card images and tags the cards it finds.
func (e *env) images(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("images", flag.ContinueOnError)
	dir := fs.String("dir", "", "directory of card images (required)")
	formatID := fs.StringP("format", "f", "standard", "format whose pool to tag, or all")
	storePath := fs.String("store", DefaultStore, "tag store file")
	workers := fs.Int("workers", 8, "images resolved and tagged at once")
	limit := fs.Int("limit", 0, "tag at most this many cards (0 means all)")
	dryRun := fs.Bool("dry-run", false, "report what would be tagged and exit")
	retag := fs.Bool("retag", false, "retag cards that already have tags")
	refresh := fs.Bool("refresh", false, "rebuild the image index")
	indexOnly := fs.Bool("index-only", false, "build and save the image index, tag nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *dir == "" {
		return fmt.Errorf("--dir is required")
	}

	ix, err := e.imageIndex(ctx, *dir, *workers, *refresh)
	if err != nil {
		return err
	}
	s := ix.Count()
	fmt.Fprintf(e.stdout, "images: %d, resolved %d, unresolved %d\n", s.Images, s.Resolved, s.Unresolved)
	if *indexOnly {
		return nil
	}

	var poolKeys map[string]bool
	if *formatID != "all" {
		p, err := e.loadPool(ctx, *formatID, false)
		if err != nil {
			return err
		}
		poolKeys = make(map[string]bool, len(p.Cards))
		for _, c := range p.Cards {
			poolKeys[c.FunctionalKey()] = true
		}
	}

	store, err := tag.LoadStore(*storePath)
	if err != nil {
		return err
	}
	jobs, skipped := plan(ix, store, poolKeys, *retag)
	if *limit > 0 && len(jobs) > *limit {
		jobs = jobs[:*limit]
	}
	fmt.Fprintf(e.stdout, "to tag: %d; skipped %d\n", len(jobs), skipped)
	if *dryRun {
		return nil
	}

	for _, j := range jobs {
		tags, err := tag.Rules{}.Tag(ctx, j.card)
		if err != nil {
			return err
		}
		store.Put(j.card, tags)
	}
	if err := store.Save(*storePath); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "wrote %s\n", *storePath)
	return nil
}

// job is one catalog card to tag from its text.
type job struct {
	entry cardimg.Entry
	card  *catalog.Card
}

func plan(ix *cardimg.Index, store *tag.Store, poolKeys map[string]bool, retag bool) ([]job, int) {
	var jobs []job
	skipped := 0
	for _, en := range ix.Images {
		if en.Card == nil {
			skipped++
			continue
		}
		if poolKeys != nil && !poolKeys[en.Card.FunctionalKey()] {
			skipped++
			continue
		}
		if !retag && store.Get(en.Card) != nil {
			skipped++
			continue
		}
		jobs = append(jobs, job{entry: en, card: en.Card})
	}
	return jobs, skipped
}

func (e *env) imageIndex(ctx context.Context, dir string, workers int, refresh bool) (*cardimg.Index, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(abs))
	path := filepath.Join(e.cfg.CacheDir, "images", hex.EncodeToString(sum[:8])+".json")
	if !refresh {
		if ix, err := loadIndex(path); err == nil {
			return ix, nil
		}
	}
	sets, err := e.client.Sets(ctx)
	if err != nil {
		return nil, err
	}
	named := make([]cardimg.NamedSet, len(sets))
	for i, s := range sets {
		named[i] = cardimg.NamedSet{ID: s.ID, Name: s.Name}
	}
	fmt.Fprintf(e.stderr, "indexing %s\n", abs)
	ix, err := cardimg.Build(ctx, abs, e.client, cardimg.Options{
		Workers:    workers,
		SlugToSets: cardimg.SlugMap(named),
		Progress:   progress(e.stderr, "indexed"),
	})
	if err != nil {
		return nil, err
	}
	if err := saveIndex(path, ix); err != nil {
		fmt.Fprintln(e.stderr, "warning: can't save the image index:", err)
	}
	return ix, nil
}

func loadIndex(path string) (*cardimg.Index, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var ix cardimg.Index
	if err := json.Unmarshal(b, &ix); err != nil {
		return nil, err
	}
	return &ix, nil
}

func saveIndex(path string, ix *cardimg.Index) error {
	b, err := json.Marshal(ix)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

func progress(w io.Writer, label string) func(done, total int) {
	last := time.Now()
	return func(done, total int) {
		if done != total && time.Since(last) < 2*time.Second {
			return
		}
		fmt.Fprintf(w, "\r%s %d/%d", label, done, total)
		if done == total {
			fmt.Fprintln(w)
		}
		last = time.Now()
	}
}
