package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	flag "github.com/spf13/pflag"

	"github.com/mxygem/deckstrat/internal/cardimg"
	"github.com/mxygem/deckstrat/internal/catalog"
	"github.com/mxygem/deckstrat/internal/tag"
)

// images indexes a directory of card images and tags the cards it finds.
// Text tags are free; vision tags need --vision and --yes.
func (e *env) images(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("images", flag.ContinueOnError)
	dir := fs.String("dir", "", "directory of card images (required)")
	formatID := fs.StringP("format", "f", "standard", "format whose pool to tag, or all")
	storePath := fs.String("store", DefaultStore, "tag store file")
	workers := fs.Int("workers", 8, "images resolved and tagged at once")
	limit := fs.Int("limit", 0, "tag at most this many cards (0 means all)")
	vision := fs.Bool("vision", false, "tag unresolved and text-less cards with Claude vision")
	yes := fs.Bool("yes", false, "confirm a paid vision run")
	dryRun := fs.Bool("dry-run", false, "report what would be tagged and exit")
	retag := fs.Bool("retag", false, "retag cards that already have tags")
	refresh := fs.Bool("refresh", false, "rebuild the image index")
	indexOnly := fs.Bool("index-only", false, "build and save the image index, tag nothing")
	model := fs.String("model", tag.DefaultModel, "Claude model")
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
	jobs, skipped := plan(ix, store, poolKeys, *vision, *retag)
	if *limit > 0 && len(jobs) > *limit {
		jobs = jobs[:*limit]
	}

	var visionJobs []job
	for _, j := range jobs {
		if j.vision {
			visionJobs = append(visionJobs, j)
		}
	}
	textJobs := len(jobs) - len(visionJobs)
	fmt.Fprintf(e.stdout, "to tag: %d from text, %d from images; skipped %d\n", textJobs, len(visionJobs), skipped)

	if *dryRun || (len(visionJobs) > 0 && !*yes) {
		if len(visionJobs) > 0 {
			tokens, bytes, err := estimateImages(visionJobs)
			if err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "vision input: %d images, %.1f MB, about %d image tokens\n",
				len(visionJobs), float64(bytes)/(1<<20), tokens)
		}
		if *dryRun {
			return nil
		}
		return fmt.Errorf("%d vision calls need --yes", len(visionJobs))
	}

	for _, j := range jobs {
		if j.vision {
			continue
		}
		tags, err := tag.Rules{}.Tag(ctx, j.card)
		if err != nil {
			return err
		}
		store.Put(j.card, tags)
	}
	if textJobs > 0 {
		if err := store.Save(*storePath); err != nil {
			return err
		}
	}

	if len(visionJobs) > 0 {
		err := e.tagImages(ctx, store, *storePath, visionJobs, *workers, *model)
		if saveErr := store.Save(*storePath); saveErr != nil {
			fmt.Fprintln(e.stderr, "warning: can't save the store:", saveErr)
		}
		if err != nil {
			return err
		}
	}
	if err := store.Save(*storePath); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "wrote %s\n", *storePath)
	return nil
}

// job is one card to tag. card is nil for an image the catalog does not
// have; key is then the synthetic store key.
type job struct {
	entry  cardimg.Entry
	card   *catalog.Card
	key    string
	vision bool
}

func plan(ix *cardimg.Index, store *tag.Store, poolKeys map[string]bool, vision, retag bool) ([]job, int) {
	var jobs []job
	skipped := 0
	for _, en := range ix.Images {
		if en.Card != nil {
			if poolKeys != nil && !poolKeys[en.Card.FunctionalKey()] {
				skipped++
				continue
			}
			if !retag && store.Get(en.Card) != nil {
				skipped++
				continue
			}
			jobs = append(jobs, job{entry: en, card: en.Card, key: tag.KeyOf(en.Card), vision: vision && !hasGameplayText(en.Card)})
			continue
		}
		if !vision {
			skipped++
			continue
		}
		key := tag.ImageKey(en.Ref.Set, en.Ref.Number, en.Ref.Name)
		if !retag && store.GetKey(key) != nil {
			skipped++
			continue
		}
		jobs = append(jobs, job{entry: en, key: key, vision: true})
	}
	return jobs, skipped
}

func hasGameplayText(c *catalog.Card) bool {
	return c.Text != "" || len(c.Attacks) > 0 || len(c.Abilities) > 0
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

// tagImages sends images to Claude in parallel, caching each result by
// image content, prompt version and model.
func (e *env) tagImages(ctx context.Context, store *tag.Store, storePath string, jobs []job, workers int, model string) error {
	if workers <= 0 {
		workers = 8
	}
	claude := &tag.Claude{Client: anthropic.NewClient(), Model: model}
	cacheDir := filepath.Join(e.cfg.CacheDir, "tagimg")
	in := make(chan job)
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		ok, fail int
		firstErr error
	)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range in {
				tags, err := e.tagOne(ctx, claude, cacheDir, model, j)
				mu.Lock()
				if err != nil {
					fail++
					if firstErr == nil {
						firstErr = err
					}
					fmt.Fprintln(e.stderr, " ", err)
				} else {
					if j.card != nil {
						store.Put(j.card, tags)
					} else {
						store.PutKey(j.key, &tag.Entry{Name: j.entry.Ref.Name}, tags)
					}
					ok++
					if ok%200 == 0 {
						if err := store.Save(storePath); err != nil {
							fmt.Fprintln(e.stderr, "warning: can't save the store:", err)
						}
					}
					fmt.Fprintf(e.stderr, "\rtagged %d/%d", ok+fail, len(jobs))
				}
				mu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		in <- j
	}
	close(in)
	wg.Wait()
	fmt.Fprintln(e.stderr)
	if firstErr != nil {
		return fmt.Errorf("%d of %d vision calls failed; first: %w", fail, len(jobs), firstErr)
	}
	return nil
}

func (e *env) tagOne(ctx context.Context, claude *tag.Claude, cacheDir, model string, j job) ([]tag.Tag, error) {
	data, err := os.ReadFile(j.entry.Ref.Path)
	if err != nil {
		return nil, err
	}
	path := filepath.Join(cacheDir, imageCacheKey(data, model)+".json")
	if b, err := os.ReadFile(path); err == nil {
		var tags []tag.Tag
		if json.Unmarshal(b, &tags) == nil {
			return tags, nil
		}
	}
	card := j.card
	if card == nil {
		card = &catalog.Card{Name: j.entry.Ref.Name, SetName: j.entry.Ref.Set, Number: j.entry.Ref.Number, SetCode: j.entry.Ref.Code}
	}
	for attempt := 0; ; attempt++ {
		tags, err := claude.TagImage(ctx, card, data)
		if err == nil {
			if b, err := json.Marshal(tags); err == nil {
				if err := os.MkdirAll(cacheDir, 0o755); err == nil {
					os.WriteFile(path, b, 0o644)
				}
			}
			return tags, nil
		}
		if attempt >= 2 || ctx.Err() != nil {
			return nil, err
		}
		time.Sleep(time.Duration(1<<attempt) * time.Second)
	}
}

func imageCacheKey(data []byte, model string) string {
	h := sha256.New()
	h.Write([]byte(tag.PromptVersion + "\x00" + tag.Vocab().Version + "\x00" + model + "\x00"))
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil)[:16])
}

// estimateImages sums image tokens at roughly width*height/750 per image.
func estimateImages(jobs []job) (tokens int, bytes int64, err error) {
	for _, j := range jobs {
		f, err := os.Open(j.entry.Ref.Path)
		if err != nil {
			return 0, 0, err
		}
		cfg, _, err := image.DecodeConfig(f)
		f.Close()
		if err != nil {
			return 0, 0, err
		}
		tokens += cfg.Width * cfg.Height / 750
		if fi, err := os.Stat(j.entry.Ref.Path); err == nil {
			bytes += fi.Size()
		}
	}
	return tokens, bytes, nil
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
