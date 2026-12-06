// Package odds computes exact draw probabilities for a decklist: mulligan
// chance, the chance to have cards by a given turn and the chance they are
// prized.
//
// The model follows the current Pokémon TCG setup:
//
//   - Draw an opening hand. With no Basic Pokémon, shuffle it back and draw
//     again, so every figure is conditioned on a hand with a Basic.
//   - Set aside Prize cards from the rest of the deck.
//   - Draw one card at the start of each turn. Since 2020 the player going
//     first draws on turn 1 too, so turn N has handSize+N cards seen either
//     way.
//
// Cards drawn after setup are a uniform sample of the cards not in hand, so
// prizes do not change draw odds; they only cap how many draws exist.
//
// Every figure is exact. Nothing is simulated, and only the deck's own
// draws count: cards that search or draw (Ultra Ball, Professor's Research)
// are not followed. To count them, add them to a Need's names as outs.
package odds

import (
	"errors"
	"fmt"
	"strings"
)

// Card is one distinct card in the deck. Printings of the same card should
// be merged into one Card.
type Card struct {
	Name  string
	Qty   int
	Basic bool // a Basic Pokémon, which makes a hand playable
}

// Need is "at least Min cards from Names". Several names make them
// interchangeable outs, e.g. Riolu or Buddy-Buddy Poffin.
type Need struct {
	Names []string
	Min   int
}

func (n Need) String() string {
	s := strings.Join(n.Names, " or ")
	switch {
	case n.Min > 1 && len(n.Names) > 1:
		s = fmt.Sprintf("%d of %s", n.Min, s)
	case n.Min > 1:
		s = fmt.Sprintf("%d %s", n.Min, s)
	}
	return s
}

// Rules are the setup numbers.
type Rules struct {
	HandSize int
	Prizes   int
}

// Standard is the 7-card hand and 6 prizes used by every current format.
var Standard = Rules{HandSize: 7, Prizes: 6}

// MaxNeeds caps how many needs one question may combine. Work grows
// quickly with each one.
const MaxNeeds = 4

// ErrNoBasics means the deck can never draw a playable hand.
var ErrNoBasics = errors.New("deck has no Basic Pokémon, so every hand is a mulligan")

// Calc answers questions about one deck.
type Calc struct {
	cards  []Card
	rules  Rules
	size   int
	basics int
	binom  [][]float64
}

// New checks the deck and prepares a Calc.
func New(cards []Card, r Rules) (*Calc, error) {
	c := &Calc{rules: r}
	seen := map[string]bool{}
	for _, card := range cards {
		if card.Qty < 1 {
			return nil, fmt.Errorf("%s: quantity %d", card.Name, card.Qty)
		}
		key := fold(card.Name)
		if seen[key] {
			return nil, fmt.Errorf("%s is listed twice; merge printings first", card.Name)
		}
		seen[key] = true
		c.cards = append(c.cards, card)
		c.size += card.Qty
		if card.Basic {
			c.basics += card.Qty
		}
	}
	if r.HandSize < 1 || r.Prizes < 0 || c.size < r.HandSize+r.Prizes {
		return nil, fmt.Errorf("a %d-card deck cannot fill a %d-card hand and %d prizes", c.size, r.HandSize, r.Prizes)
	}
	if c.basics == 0 {
		return nil, ErrNoBasics
	}
	c.binom = binomials(c.size)
	return c, nil
}

// Size is the number of cards in the deck.
func (c *Calc) Size() int { return c.size }

// Basics is the number of Basic Pokémon in the deck.
func (c *Calc) Basics() int { return c.basics }

// MaxTurn is the last turn with a card left to draw.
func (c *Calc) MaxTurn() int { return c.size - c.rules.HandSize - c.rules.Prizes }

// Mulligan is the chance one opening hand has no Basic Pokémon.
func (c *Calc) Mulligan() float64 {
	return c.binom[c.size-c.basics][c.rules.HandSize] / c.binom[c.size][c.rules.HandSize]
}

// ExpectedMulligans is the average number of mulligans before a playable
// hand, which is also the average number of extra cards the opponent may
// draw.
func (c *Calc) ExpectedMulligans() float64 {
	q := c.Mulligan()
	return q / (1 - q)
}

// ByTurn is the chance that every need is met among the opening hand and
// the draws of turns 1 through turn. Turn 0 is the opening hand alone.
//
// Each card seen fills at most one need. When needs share a card, as in
// "Charmander or Dawn" and "Rare Candy or Dawn", one Dawn cannot cover
// both, and two needs for the same card ask for two copies.
func (c *Calc) ByTurn(needs []Need, turn int) (float64, error) {
	if turn < 0 || turn > c.MaxTurn() {
		return 0, fmt.Errorf("turn %d is outside 0 to %d", turn, c.MaxTurn())
	}
	if len(needs) == 0 {
		return 0, errors.New("no needs given")
	}
	if len(needs) > MaxNeeds {
		return 0, fmt.Errorf("at most %d needs at once", MaxNeeds)
	}
	masks, err := c.masks(needs)
	if err != nil {
		return 0, err
	}
	cats := categorize(c.cards, masks)
	groups := needGroups(needs)

	hand, rest := c.rules.HandSize, c.size-c.rules.HandSize
	var ok, playable float64
	enumerate(cats.counts, hand, c.binom, func(h []int, hw float64) {
		if !cats.has(h, basicBit, 1) {
			return
		}
		playable += hw
		left := make([]int, len(h))
		for i := range h {
			left[i] = cats.counts[i] - h[i]
		}
		seen := make([]int, len(h))
		enumerate(left, turn, c.binom, func(d []int, dw float64) {
			for i := range d {
				seen[i] = h[i] + d[i]
			}
			for _, g := range groups {
				if !cats.has(seen, g.bits, g.min) {
					return
				}
			}
			ok += hw * dw
		})
	})
	return ok / (playable * c.binom[rest][turn]), nil
}

// Prizes describes where a group of cards lands among the prizes, given a
// playable opening hand.
type Prizes struct {
	Any float64 // at least one copy prized
	All float64 // every copy prized, so none can be drawn this game
}

// Prized is the chance that copies of the named cards are prized.
func (c *Calc) Prized(names ...string) (Prizes, error) {
	masks, err := c.masks([]Need{{Names: names, Min: 1}})
	if err != nil {
		return Prizes{}, err
	}
	cats := categorize(c.cards, masks)
	total := cats.total(needBit(0))

	hand, rest := c.rules.HandSize, c.size-c.rules.HandSize
	var anyW, allW, playable float64
	enumerate(cats.counts, hand, c.binom, func(h []int, hw float64) {
		if !cats.has(h, basicBit, 1) {
			return
		}
		playable += hw
		inHand := cats.sum(h, needBit(0))
		left := total - inHand
		// The prizes are a uniform sample of the rest; only the group's
		// count matters.
		for p := 1; p <= left && p <= c.rules.Prizes; p++ {
			w := hw * c.binom[left][p] * c.binom[rest-left][c.rules.Prizes-p]
			anyW += w
			if p == total {
				allW += w
			}
		}
	})
	d := playable * c.binom[rest][c.rules.Prizes]
	return Prizes{Any: anyW / d, All: allW / d}, nil
}

// group is a set of needs and what they demand together: at least min
// seen cards that count toward one of them.
type group struct {
	bits int
	min  int
}

// needGroups returns one group per non-empty set of needs. The seen cards
// can be shared out so each card fills at most one need, and every need
// gets its minimum, exactly when every group is met (Hall's theorem for
// demands). With no shared cards only single needs can bind, so this
// matches checking each need alone.
func needGroups(needs []Need) []group {
	var gs []group
	for set := 1; set < 1<<len(needs); set++ {
		var g group
		for i, n := range needs {
			if set&(1<<i) != 0 {
				g.bits |= needBit(i)
				g.min += n.Min
			}
		}
		gs = append(gs, g)
	}
	return gs
}

const basicBit = 1

func needBit(i int) int { return 1 << (i + 1) }

// masks gives each card a bitmask: basicBit if it is a Basic and
// needBit(i) if it counts toward needs[i].
func (c *Calc) masks(needs []Need) ([]int, error) {
	m := make([]int, len(c.cards))
	for i, card := range c.cards {
		if card.Basic {
			m[i] |= basicBit
		}
	}
	for ni, n := range needs {
		if n.Min < 1 {
			return nil, fmt.Errorf("need %q: minimum must be at least 1", n)
		}
		if len(n.Names) == 0 {
			return nil, fmt.Errorf("need %d names no cards", ni+1)
		}
		for _, name := range n.Names {
			found := false
			for i, card := range c.cards {
				if fold(card.Name) == fold(name) {
					m[i] |= needBit(ni)
					found = true
				}
			}
			if !found {
				return nil, fmt.Errorf("%q is not in the deck", name)
			}
		}
	}
	return m, nil
}

// cats groups cards that behave the same for a question: those with the
// same mask.
type cats struct {
	masks  []int
	counts []int
}

func categorize(cards []Card, masks []int) cats {
	idx := map[int]int{}
	var cs cats
	for i, card := range cards {
		j, ok := idx[masks[i]]
		if !ok {
			j = len(cs.masks)
			idx[masks[i]] = j
			cs.masks = append(cs.masks, masks[i])
			cs.counts = append(cs.counts, 0)
		}
		cs.counts[j] += card.Qty
	}
	return cs
}

// sum counts the cards in v whose mask shares any bit with bit.
func (cs cats) sum(v []int, bit int) int {
	n := 0
	for i, m := range cs.masks {
		if m&bit != 0 {
			n += v[i]
		}
	}
	return n
}

func (cs cats) has(v []int, bit, min int) bool { return cs.sum(v, bit) >= min }

func (cs cats) total(bit int) int { return cs.sum(cs.counts, bit) }

// enumerate calls fn for every way to take k cards from the categories,
// with the number of card combinations that give it. fn must not keep v.
func enumerate(counts []int, k int, binom [][]float64, fn func(v []int, ways float64)) {
	v := make([]int, len(counts))
	// room[i] is how many cards categories i.. can still supply.
	room := make([]int, len(counts)+1)
	for i := len(counts) - 1; i >= 0; i-- {
		room[i] = room[i+1] + counts[i]
	}
	var rec func(i, left int, ways float64)
	rec = func(i, left int, ways float64) {
		if i == len(counts) {
			if left == 0 {
				fn(v, ways)
			}
			return
		}
		lo := left - room[i+1]
		if lo < 0 {
			lo = 0
		}
		for x := lo; x <= left && x <= counts[i]; x++ {
			v[i] = x
			rec(i+1, left-x, ways*binom[counts[i]][x])
		}
		v[i] = 0
	}
	if k <= room[0] {
		rec(0, k, 1)
	}
}

// binomials is Pascal's triangle up to n. Products of them can pass
// float64's exact integer range, but rounding error stays around 1e-15,
// far below anything shown.
func binomials(n int) [][]float64 {
	b := make([][]float64, n+1)
	for i := range b {
		b[i] = make([]float64, n+1)
		b[i][0] = 1
		for j := 1; j <= i; j++ {
			b[i][j] = b[i-1][j-1] + b[i-1][j]
		}
	}
	return b
}

func fold(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}
