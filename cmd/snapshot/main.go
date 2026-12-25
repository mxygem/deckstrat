// Command snapshot saves TCGdex card data to a directory so deckstrat
// can run with no network. Point DECKSTRAT_OFFLINE_DIR at the directory
// to use it.
//
//	snapshot [--dir data/tcgdex] [--series bw,xy,sm,swsh,sv,me]
package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"time"

	flag "github.com/mxygem/deckstrat/internal/cli"

	"github.com/mxygem/deckstrat/internal/catalog/tcgdex"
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
	dir := fs.String("dir", "data/tcgdex", "directory to write the snapshot to")
	series := fs.StringSlice("series", DefaultSeries, "TCGdex series to save")
	if err := fs.Parse(args); err != nil {
		return 2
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
