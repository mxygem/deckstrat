// Command odds prints draw odds for a TCG Live decklist: the mulligan
// chance and, for each card, the chance to have it by each turn and the
// chance it is prized.
//
//	odds deck.txt
//	odds --need "Riolu, Buddy-Buddy Poffin" --need "2 Basic {F} Energy" deck.txt
//	pbpaste | odds -
//
// Every figure assumes a playable opening hand (mulligans are redrawn) and
// counts only the deck's own draws, not search cards. To count search
// cards, list them as outs in a --need.
//
// It exits 0 on success and 2 on usage or catalog errors.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mxygem/deckstrat/internal/catalog"
	"github.com/mxygem/deckstrat/internal/catalog/tcgdex"
	flag "github.com/mxygem/deckstrat/internal/cli"
	"github.com/mxygem/deckstrat/internal/config"
	"github.com/mxygem/deckstrat/internal/deck"
	"github.com/mxygem/deckstrat/internal/httpcache"
	"github.com/mxygem/deckstrat/internal/odds"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, nil))
}

// run executes the command and returns its exit code. A nil cat means the
// cached TCGdex catalog.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, cat catalog.Catalog) int {
	fs := flag.NewFlagSet("odds", flag.ContinueOnError)
	fs.SetOutput(stderr)
	turns := fs.IntP("turns", "t", 4, "show odds through this turn")
	needFlags := fs.StringArrayP("need", "n", nil, `cards you need, as "[count] name[, name...]"; names are interchangeable outs (repeatable, up to 4)`)
	asJSON := fs.Bool("json", false, "print the result as JSON")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "usage: odds [flags] <decklist file | ->")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "odds:", err)
		return 2
	}
	if *turns < 0 {
		return fail(errors.New("--turns must be 0 or more"))
	}
	if len(*needFlags) > odds.MaxNeeds {
		return fail(fmt.Errorf("at most %d --need flags", odds.MaxNeeds))
	}
	var needs []odds.Need
	for _, s := range *needFlags {
		n, err := parseNeed(s)
		if err != nil {
			return fail(err)
		}
		needs = append(needs, n)
	}

	if cat == nil {
		cfg, err := config.Load(config.Options{})
		if err != nil {
			return fail(err)
		}
		cache := httpcache.New(filepath.Join(cfg.CacheDir, "tcgdex"), 24*time.Hour)
		cat = tcgdex.New(tcgdex.WithHTTPClient(&http.Client{Transport: tcgdex.Transport(cfg.OfflineDir, cache), Timeout: 15 * time.Second}))
	}

	in := stdin
	if name := fs.Arg(0); name != "-" {
		file, err := os.Open(name)
		if err != nil {
			return fail(err)
		}
		defer file.Close()
		in = file
	}
	d, unparsed, err := deck.ParseTCGLive(in)
	if err != nil {
		return fail(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	entries, unmatched, err := deck.Resolve(ctx, cat, d)
	if err != nil {
		return fail(err)
	}

	cards, warnings := merge(entries, unmatched)
	for _, u := range unparsed {
		warnings = append(warnings, fmt.Sprintf("unreadable line %d: %q: %s; it is left out", u.LineNo, u.Text, u.Reason))
	}
	if n := d.Count(); n != 60 {
		warnings = append(warnings, fmt.Sprintf("deck has %d cards, not 60", n))
	}

	c, err := odds.New(cards, odds.Standard)
	if err != nil {
		return fail(err)
	}
	if *turns > c.MaxTurn() {
		*turns = c.MaxTurn()
	}
	rep, err := build(c, cards, needs, *turns)
	if err != nil {
		return fail(err)
	}
	rep.Warnings = append(rep.Warnings, warnings...)
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(rep)
	} else {
		printText(stdout, rep)
	}
	return 0
}

// merge combines printings by name. Lines that could not be matched keep
// their written name and are treated as not Basic, with a warning, so the
// deck still adds up.
func merge(entries []deck.Entry, unmatched []deck.Unmatched) ([]odds.Card, []string) {
	var (
		cards    []odds.Card
		warnings []string
		at       = map[string]int{}
	)
	add := func(name string, qty int, basic bool) {
		key := strings.ToLower(name)
		if i, ok := at[key]; ok {
			cards[i].Qty += qty
			cards[i].Basic = cards[i].Basic || basic
			return
		}
		at[key] = len(cards)
		cards = append(cards, odds.Card{Name: name, Qty: qty, Basic: basic})
	}
	for _, e := range entries {
		add(e.Card.Name, e.Line.Qty, e.Card.IsBasicPokemon())
	}
	for _, u := range unmatched {
		add(deck.CatalogName(u.Line.Name), u.Line.Qty, false)
		w := fmt.Sprintf("unmatched line %d: %q: %s; counted as a non-Basic card", u.Line.LineNo, u.Line.String(), u.Reason)
		if u.Line.Section == "Pokémon" {
			w += ", so if it is a Basic the mulligan odds are too high"
		}
		warnings = append(warnings, w)
	}
	return cards, warnings
}

var needRe = regexp.MustCompile(`^(\d+)\s+(.+)$`)

// parseNeed reads "[count] name[, name...]".
func parseNeed(s string) (odds.Need, error) {
	n := odds.Need{Min: 1}
	s = strings.TrimSpace(s)
	if m := needRe.FindStringSubmatch(s); m != nil {
		min, err := strconv.Atoi(m[1])
		if err != nil || min < 1 || min > 60 {
			return n, fmt.Errorf("--need %q: count must be 1 to 60", s)
		}
		n.Min, s = min, m[2]
	}
	for _, name := range strings.Split(s, ",") {
		if name = strings.TrimSpace(name); name != "" {
			n.Names = append(n.Names, deck.CatalogName(name))
		}
	}
	if len(n.Names) == 0 {
		return n, fmt.Errorf("--need %q names no cards", s)
	}
	return n, nil
}

type report struct {
	Cards             int       `json:"cards"`
	Basics            int       `json:"basics"`
	Mulligan          float64   `json:"mulligan"`
	ExpectedMulligans float64   `json:"expected_mulligans"`
	Turns             int       `json:"turns"`
	Rows              []row     `json:"rows"`
	Needs             []needRow `json:"needs,omitempty"`
	Warnings          []string  `json:"warnings"`
}

type row struct {
	Name string `json:"name"`
	Qty  int    `json:"qty"`
	// ByTurn[0] is the opening hand, ByTurn[n] is by turn n.
	ByTurn    []float64 `json:"by_turn"`
	Prized    float64   `json:"prized"`
	AllPrized float64   `json:"all_prized"`
	Basic     bool      `json:"basic"`
}

type needRow struct {
	Need   string    `json:"need"`
	ByTurn []float64 `json:"by_turn"`
}

func build(c *odds.Calc, cards []odds.Card, needs []odds.Need, turns int) (report, error) {
	rep := report{
		Cards: c.Size(), Basics: c.Basics(), Turns: turns,
		Mulligan: c.Mulligan(), ExpectedMulligans: c.ExpectedMulligans(),
		Warnings: []string{},
	}
	byTurn := func(ns []odds.Need) ([]float64, error) {
		out := make([]float64, turns+1)
		for t := range out {
			p, err := c.ByTurn(ns, t)
			if err != nil {
				return nil, err
			}
			out[t] = p
		}
		return out, nil
	}
	for _, card := range cards {
		bt, err := byTurn([]odds.Need{{Names: []string{card.Name}, Min: 1}})
		if err != nil {
			return rep, err
		}
		p, err := c.Prized(card.Name)
		if err != nil {
			return rep, err
		}
		rep.Rows = append(rep.Rows, row{Name: card.Name, Qty: card.Qty, ByTurn: bt, Prized: p.Any, AllPrized: p.All, Basic: card.Basic})
	}
	for _, n := range needs {
		bt, err := byTurn([]odds.Need{n})
		if err != nil {
			return rep, err
		}
		rep.Needs = append(rep.Needs, needRow{Need: n.String(), ByTurn: bt})
	}
	if len(needs) > 1 {
		bt, err := byTurn(needs)
		if err != nil {
			return rep, err
		}
		rep.Needs = append(rep.Needs, needRow{Need: "all of the above", ByTurn: bt})
	}
	return rep, nil
}

func pct(p float64) string {
	switch {
	case p == 0:
		return "0%"
	case p < 0.0005:
		return "<0.1%"
	case p > 0.9995 && p < 1:
		return ">99.9%"
	}
	return strconv.FormatFloat(p*100, 'f', 1, 64) + "%"
}

func printText(w io.Writer, rep report) {
	for _, s := range rep.Warnings {
		fmt.Fprintln(w, "warning:", s)
	}
	if len(rep.Warnings) > 0 {
		fmt.Fprintln(w)
	}
	fmt.Fprintf(w, "%d cards, %d Basic Pokémon\n", rep.Cards, rep.Basics)
	fmt.Fprintf(w, "Mulligan: %s per hand, %.2f extra cards for your opponent on average\n\n", pct(rep.Mulligan), rep.ExpectedMulligans)
	fmt.Fprintln(w, "Chance to have at least one, after a playable opening hand. Turn N counts")
	fmt.Fprintln(w, "your draw for that turn, going first or second. Search cards are not counted.")
	fmt.Fprintln(w)

	width := len("Need")
	for _, r := range rep.Rows {
		width = max(width, len(strconv.Itoa(r.Qty))+1+len([]rune(r.Name)))
	}
	for _, n := range rep.Needs {
		width = max(width, len([]rune(n.Need)))
	}
	header := func(first string, prizes bool) {
		fmt.Fprintf(w, "%-*s %7s", width, first, "Hand")
		for t := 1; t <= rep.Turns; t++ {
			fmt.Fprintf(w, " %7s", "T"+strconv.Itoa(t))
		}
		if prizes {
			fmt.Fprintf(w, " %7s %10s", "Prized", "All prized")
		}
		fmt.Fprintln(w)
	}
	cells := func(bt []float64) {
		for _, p := range bt {
			fmt.Fprintf(w, " %7s", pct(p))
		}
	}

	header("Card", true)
	for _, r := range rep.Rows {
		name := strconv.Itoa(r.Qty) + " " + r.Name
		fmt.Fprintf(w, "%-*s", width+len(name)-len([]rune(name)), name)
		cells(r.ByTurn)
		all := pct(r.AllPrized)
		if r.Qty == 1 {
			all = "same"
		}
		fmt.Fprintf(w, " %7s %10s\n", pct(r.Prized), all)
	}
	if len(rep.Needs) > 0 {
		fmt.Fprintln(w)
		header("Need", false)
		for _, n := range rep.Needs {
			fmt.Fprintf(w, "%-*s", width+len(n.Need)-len([]rune(n.Need)), n.Need)
			cells(n.ByTurn)
			fmt.Fprintln(w)
		}
	}
}
