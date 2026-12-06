package odds

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// lucario is testdata/decks/lucario_standard.txt.
var lucario = []Card{
	{Name: "Riolu", Qty: 4, Basic: true},
	{Name: "Mega Lucario ex", Qty: 3},
	{Name: "Makuhita", Qty: 3, Basic: true},
	{Name: "Hariyama", Qty: 3},
	{Name: "Ultra Ball", Qty: 4},
	{Name: "Buddy-Buddy Poffin", Qty: 4},
	{Name: "Boss's Orders", Qty: 2},
	{Name: "Lillie's Determination", Qty: 4},
	{Name: "Night Stretcher", Qty: 2},
	{Name: "Switch", Qty: 4},
	{Name: "Premium Power Pro", Qty: 4},
	{Name: "Prime Catcher", Qty: 1},
	{Name: "Fighting Energy", Qty: 22},
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.6f, want %.6f (±%g)", what, got, want, tol)
	}
}

// choose is a direct binomial, independent of the package's table.
func choose(n, k int) float64 {
	r := 1.0
	for i := 0; i < k; i++ {
		r = r * float64(n-i) / float64(i+1)
	}
	return r
}

func TestMulligan(t *testing.T) {
	c, err := New(lucario, Standard)
	if err != nil {
		t.Fatal(err)
	}
	if c.Basics() != 7 || c.Size() != 60 {
		t.Fatalf("basics %d, size %d", c.Basics(), c.Size())
	}
	want := choose(53, 7) / choose(60, 7)
	near(t, "Mulligan", c.Mulligan(), want, 1e-12)
	near(t, "ExpectedMulligans", c.ExpectedMulligans(), want/(1-want), 1e-12)
}

// With every card a Basic no hand is a mulligan, so the answers are plain
// hypergeometric numbers.
func TestAllBasicsMatchesHypergeometric(t *testing.T) {
	c, err := New([]Card{{Name: "A", Qty: 4, Basic: true}, {Name: "B", Qty: 1, Basic: true}, {Name: "C", Qty: 55, Basic: true}}, Standard)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "Mulligan", c.Mulligan(), 0, 0)
	for turn := 0; turn <= 4; turn++ {
		seen := 7 + turn
		got, err := c.ByTurn([]Need{{Names: []string{"A"}, Min: 1}}, turn)
		if err != nil {
			t.Fatal(err)
		}
		near(t, "A by turn", got, 1-choose(56, seen)/choose(60, seen), 1e-12)

		got, err = c.ByTurn([]Need{{Names: []string{"A"}, Min: 2}}, turn)
		if err != nil {
			t.Fatal(err)
		}
		want := 1 - choose(56, seen)/choose(60, seen) - 4*choose(56, seen-1)/choose(60, seen)
		near(t, "2 A by turn", got, want, 1e-12)
	}

	p, err := c.Prized("B")
	if err != nil {
		t.Fatal(err)
	}
	near(t, "1-of prized", p.Any, 6.0/60, 1e-12)
	near(t, "1-of all prized", p.All, 6.0/60, 1e-12)

	p, err = c.Prized("A")
	if err != nil {
		t.Fatal(err)
	}
	near(t, "4-of any prized", p.Any, 1-choose(56, 6)/choose(60, 6), 1e-12)
	near(t, "4-of all prized", p.All, choose(56, 2)/choose(60, 6), 1e-12)
}

// simulate plays out setup by shuffling, independent of the exact math.
func simulate(cards []Card, trials, turn int, seed uint64, needs [][]string, mins []int, prized string) (byTurn, anyPrized, allPrized float64) {
	var deck []int // index into cards
	for i, c := range cards {
		for j := 0; j < c.Qty; j++ {
			deck = append(deck, i)
		}
	}
	idx := map[string]int{}
	for i, c := range cards {
		idx[c.Name] = i
	}
	r := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	var hits, anyP, allP int
	for t := 0; t < trials; t++ {
		for {
			r.Shuffle(len(deck), func(a, b int) { deck[a], deck[b] = deck[b], deck[a] })
			basic := false
			for _, i := range deck[:7] {
				basic = basic || cards[i].Basic
			}
			if basic {
				break
			}
		}
		// hand 0..6, prizes 7..12, draws from 13.
		seen := append(append([]int{}, deck[:7]...), deck[13:13+turn]...)
		ok := true
		for ni, names := range needs {
			n := 0
			for _, i := range seen {
				for _, name := range names {
					if idx[name] == i {
						n++
					}
				}
			}
			ok = ok && n >= mins[ni]
		}
		if ok {
			hits++
		}
		if prized != "" {
			n := 0
			for _, i := range deck[7:13] {
				if i == idx[prized] {
					n++
				}
			}
			if n > 0 {
				anyP++
			}
			if n == cards[idx[prized]].Qty {
				allP++
			}
		}
	}
	f := float64(trials)
	return float64(hits) / f, float64(anyP) / f, float64(allP) / f
}

func TestMatchesSimulation(t *testing.T) {
	if testing.Short() {
		t.Skip("simulation is slow")
	}
	c, err := New(lucario, Standard)
	if err != nil {
		t.Fatal(err)
	}
	const trials = 200_000
	// 4 standard errors at p = 0.5 over 200k trials is about 0.0045.
	const tol = 0.0045
	cases := []struct {
		name  string
		names [][]string
		mins  []int
		turn  int
	}{
		{"Riolu in hand", [][]string{{"Riolu"}}, []int{1}, 0},
		{"Riolu or Poffin by T1", [][]string{{"Riolu", "Buddy-Buddy Poffin"}}, []int{1}, 1},
		{"Lucario and Premium Power Pro by T2", [][]string{{"Mega Lucario ex"}, {"Premium Power Pro"}}, []int{1, 1}, 2},
		{"2 Fighting Energy and a Riolu by T1", [][]string{{"Fighting Energy"}, {"Riolu"}}, []int{2, 1}, 1},
		{"Makuhita (a Basic) by T3", [][]string{{"Makuhita"}}, []int{1}, 3},
	}
	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var needs []Need
			for j := range tc.names {
				needs = append(needs, Need{Names: tc.names[j], Min: tc.mins[j]})
			}
			got, err := c.ByTurn(needs, tc.turn)
			if err != nil {
				t.Fatal(err)
			}
			sim, _, _ := simulate(lucario, trials, tc.turn, uint64(i+1), tc.names, tc.mins, "")
			near(t, "exact vs simulated", got, sim, tol)
		})
	}
	t.Run("prizes", func(t *testing.T) {
		for i, name := range []string{"Riolu", "Prime Catcher", "Boss's Orders"} {
			p, err := c.Prized(name)
			if err != nil {
				t.Fatal(err)
			}
			_, anyP, allP := simulate(lucario, trials, 0, uint64(100+i), [][]string{{name}}, []int{1}, name)
			near(t, name+" any prized", p.Any, anyP, tol)
			near(t, name+" all prized", p.All, allP, tol)
		}
	})
}

// Drawing a Basic in hand is guaranteed for a need that is every Basic.
func TestConditionedOnPlayableHand(t *testing.T) {
	c, err := New(lucario, Standard)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.ByTurn([]Need{{Names: []string{"Riolu", "Makuhita"}, Min: 1}}, 0)
	if err != nil {
		t.Fatal(err)
	}
	near(t, "a Basic in opening hand", got, 1, 1e-12)
}

func TestMoreTurnsNeverHurt(t *testing.T) {
	c, err := New(lucario, Standard)
	if err != nil {
		t.Fatal(err)
	}
	prev := -1.0
	for turn := 0; turn <= 10; turn++ {
		p, err := c.ByTurn([]Need{{Names: []string{"Mega Lucario ex"}, Min: 2}}, turn)
		if err != nil {
			t.Fatal(err)
		}
		if p < prev {
			t.Fatalf("turn %d: %.4f < %.4f", turn, p, prev)
		}
		prev = p
	}
}

func TestErrors(t *testing.T) {
	if _, err := New([]Card{{Name: "Switch", Qty: 60}}, Standard); !errors.Is(err, ErrNoBasics) {
		t.Errorf("no basics: %v", err)
	}
	if _, err := New([]Card{{Name: "Riolu", Qty: 10, Basic: true}}, Standard); err == nil {
		t.Error("10-card deck accepted")
	}
	if _, err := New([]Card{{Name: "Riolu", Qty: 4, Basic: true}, {Name: "riolu", Qty: 56}}, Standard); err == nil {
		t.Error("duplicate name accepted")
	}

	c, err := New(lucario, Standard)
	if err != nil {
		t.Fatal(err)
	}
	for name, needs := range map[string][]Need{
		"unknown card": {{Names: []string{"Pikachu"}, Min: 1}},
		"zero min":     {{Names: []string{"Riolu"}, Min: 0}},
		"no names":     {{Min: 1}},
		"none":         nil,
		"too many":     {{[]string{"Riolu"}, 1}, {[]string{"Switch"}, 1}, {[]string{"Hariyama"}, 1}, {[]string{"Makuhita"}, 1}, {[]string{"Ultra Ball"}, 1}},
	} {
		if _, err := c.ByTurn(needs, 1); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := c.ByTurn([]Need{{Names: []string{"Riolu"}, Min: 1}}, c.MaxTurn()+1); err == nil {
		t.Error("turn past the deck accepted")
	}
	if _, err := c.Prized("Pikachu"); err == nil {
		t.Error("unknown prized card accepted")
	}
}

func TestNameMatchIgnoresCaseAndSpacing(t *testing.T) {
	c, err := New(lucario, Standard)
	if err != nil {
		t.Fatal(err)
	}
	a, err := c.ByTurn([]Need{{Names: []string{"mega  lucario EX"}, Min: 1}}, 2)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := c.ByTurn([]Need{{Names: []string{"Mega Lucario ex"}, Min: 1}}, 2)
	near(t, "folded name", a, b, 0)
}

// bruteByTurn deals every hand and every set of draws from a small deck of
// physical cards and checks the needs by trying every way to give each
// seen card to one need or none.
func bruteByTurn(cards []Card, r Rules, needs []Need, turn int) float64 {
	var deck []int // card index per physical card
	for i, c := range cards {
		for range c.Qty {
			deck = append(deck, i)
		}
	}
	counts := func(seen []int, assign []int) bool {
		got := make([]int, len(needs))
		for k, ni := range assign {
			if ni < 0 {
				continue
			}
			ok := false
			for _, name := range needs[ni].Names {
				ok = ok || fold(name) == fold(cards[seen[k]].Name)
			}
			if !ok {
				return false
			}
			got[ni]++
		}
		for i, n := range needs {
			if got[i] < n.Min {
				return false
			}
		}
		return true
	}
	memo := map[string]bool{}
	met := func(seen []int) bool {
		key := fmt.Sprint(slices.Sorted(slices.Values(seen)))
		if v, ok := memo[key]; ok {
			return v
		}
		assign := make([]int, len(seen))
		var rec func(k int) bool
		rec = func(k int) bool {
			if k == len(seen) {
				return counts(seen, assign)
			}
			for ni := -1; ni < len(needs); ni++ {
				assign[k] = ni
				if rec(k + 1) {
					return true
				}
			}
			return false
		}
		memo[key] = rec(0)
		return memo[key]
	}
	var subsets func(from []int, k int, fn func(pick, rest []int))
	subsets = func(from []int, k int, fn func(pick, rest []int)) {
		var pick []int
		var rec func(i int, rest []int)
		rec = func(i int, rest []int) {
			if len(pick) == k {
				fn(pick, append(append([]int{}, rest...), from[i:]...))
				return
			}
			if i == len(from) || len(from)-i < k-len(pick) {
				return
			}
			pick = append(pick, from[i])
			rec(i+1, rest)
			pick = pick[:len(pick)-1]
			rec(i+1, append(rest, from[i]))
		}
		rec(0, nil)
	}
	all := make([]int, len(deck))
	for i := range all {
		all[i] = i
	}
	var ok, total float64
	subsets(all, r.HandSize, func(hand, rest []int) {
		basic := false
		for _, p := range hand {
			basic = basic || cards[deck[p]].Basic
		}
		if !basic {
			return
		}
		subsets(rest, turn, func(draw, _ []int) {
			total++
			var seen []int
			for _, p := range append(append([]int{}, hand...), draw...) {
				seen = append(seen, deck[p])
			}
			if met(seen) {
				ok++
			}
		})
	})
	return ok / total
}

func TestSharedOutsFillOneNeedEach(t *testing.T) {
	small := []Card{
		{Name: "Charmander", Qty: 3, Basic: true},
		{Name: "Rare Candy", Qty: 2},
		{Name: "Dawn", Qty: 2},
		{Name: "Energy", Qty: 5},
	}
	r := Rules{HandSize: 4, Prizes: 1}
	c, err := New(small, r)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]Need{
		"same card twice":   {{Names: []string{"Charmander"}, Min: 1}, {Names: []string{"Charmander"}, Min: 1}},
		"shared out":        {{Names: []string{"Charmander", "Dawn"}, Min: 1}, {Names: []string{"Rare Candy", "Dawn"}, Min: 1}},
		"shared with count": {{Names: []string{"Dawn", "Rare Candy"}, Min: 2}, {Names: []string{"Dawn"}, Min: 1}},
		"three overlapping": {{Names: []string{"Charmander", "Dawn"}, Min: 1}, {Names: []string{"Rare Candy", "Dawn"}, Min: 1}, {Names: []string{"Dawn", "Energy"}, Min: 2}},
		"no overlap":        {{Names: []string{"Charmander"}, Min: 1}, {Names: []string{"Rare Candy"}, Min: 1}},
	}
	for name, needs := range cases {
		t.Run(name, func(t *testing.T) {
			for turn := 0; turn <= 3; turn++ {
				got, err := c.ByTurn(needs, turn)
				if err != nil {
					t.Fatal(err)
				}
				near(t, fmt.Sprintf("turn %d", turn), got, bruteByTurn(small, r, needs, turn), 1e-12)
			}
		})
	}

	// Two needs for one card are the same as asking for two copies.
	twice, _ := c.ByTurn(cases["same card twice"], 2)
	two, _ := c.ByTurn([]Need{{Names: []string{"Charmander"}, Min: 2}}, 2)
	near(t, "Charmander twice vs 2 Charmander", twice, two, 1e-12)
}
