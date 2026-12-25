// Command snapshot saves TCGdex card data to a directory so deckstrat
// can run with no network. Point DECKSTRAT_OFFLINE_DIR at the directory
// to use it.
//
//	snapshot [--dir data/tcgdex] [--series bw,xy,sm,swsh,sv,me]
//
// With --decks it trims a saved snapshot to the cards in some decklists,
// in every printing, and needs no network:
//
//	snapshot --decks testdata/decks/*.txt [--from data/tcgdex] [--dir data/tcgdex-decks]
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/mxygem/deckstrat/internal/catalog/tcgdex"
	flag "github.com/mxygem/deckstrat/internal/cli"
	"github.com/mxygem/deckstrat/internal/deck"
)

// DefaultSeries covers every series that Standard, Expanded and Gym
// Leader Challenge draw from.
var DefaultSeries = []string{"bw", "xy", "sm", "swsh", "sv", "me"}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	fs.SetOutput(stderr)
	dir := fs.String("dir", "", "directory to write to (default data/tcgdex, or data/tcgdex-decks with --decks)")
	series := fs.StringSlice("series", DefaultSeries, "TCGdex series to save")
	decks := fs.StringSlice("decks", nil, "decklist files: trim the --from snapshot to their cards")
	from := fs.String("from", "data/tcgdex", "saved snapshot to trim, with --decks")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if len(*decks) > 0 {
		if *dir == "" {
			*dir = "data/tcgdex-decks"
		}
		// A shell glob after --decks arrives as extra arguments.
		return trim(*from, *dir, append(*decks, fs.Args()...), stdout, stderr)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "snapshot: unexpected arguments %q (decklists go after --decks)\n", fs.Args())
		return 2
	}
	if *dir == "" {
		*dir = "data/tcgdex"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	client := tcgdex.New(tcgdex.WithHTTPClient(&http.Client{Timeout: 30 * time.Second}))
	last := time.Now()
	err := tcgdex.Snapshot(ctx, client, *dir, *series, func(done, total int) {
		if done == total || time.Since(last) > 2*time.Second {
			fmt.Fprintf(stderr, "\rcards %d/%d", done, total)
			last = time.Now()
		}
	})
	fmt.Fprintln(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "snapshot:", err)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %s; set DECKSTRAT_OFFLINE_DIR=%s to use it\n", *dir, *dir)
	return 0
}

// trim writes the cards named in the decklists, from the snapshot in
// from, to dir.
func trim(from, dir string, decks []string, stdout, stderr io.Writer) int {
	var names []string
	seen := map[string]bool{}
	for _, path := range decks {
		f, err := os.Open(path)
		if err != nil {
			fmt.Fprintln(stderr, "snapshot:", err)
			return 1
		}
		d, unparsed, err := deck.ParseTCGLive(f)
		f.Close()
		if err != nil {
			fmt.Fprintf(stderr, "snapshot: %s: %v\n", path, err)
			return 1
		}
		for _, u := range unparsed {
			fmt.Fprintf(stderr, "snapshot: %s:%d: skipped %q: %s\n", path, u.LineNo, u.Text, u.Reason)
		}
		for _, l := range d.Lines {
			if n := deck.CatalogName(l.Name); !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}

	missing, err := tcgdex.Trim(from, dir, names)
	if err != nil {
		fmt.Fprintln(stderr, "snapshot:", err)
		return 1
	}
	for _, n := range missing {
		fmt.Fprintf(stderr, "snapshot: no card named %q in %s\n", n, from)
	}
	fmt.Fprintf(stdout, "wrote %d card names to %s; set DECKSTRAT_OFFLINE_DIR=%s to use it\n", len(names)-len(missing), dir, dir)
	return 0
}
