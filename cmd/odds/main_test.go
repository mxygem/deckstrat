package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/mxygem/deckstrat/internal/catalog"
	"github.com/mxygem/deckstrat/internal/catalog/catalogtest"
)

var fake = &catalogtest.Fake{Cards: []catalog.Card{
	{ID: "me01-076", Name: "Riolu", Category: catalog.Pokemon, Stage: "Basic", SetCode: "MEG", Number: "076", Series: "me"},
	{ID: "me01-077", Name: "Mega Lucario ex", Category: catalog.Pokemon, Stage: "Stage1", Suffix: "ex", SetCode: "MEG", Number: "077", Series: "me"},
	{ID: "me01-130", Name: "Switch", Category: catalog.Trainer, TrainerType: "Item", SetCode: "MEG", Number: "130", Series: "me"},
	{ID: "sve-006", Name: "Fighting Energy", Category: catalog.Energy, EnergyType: "Normal", SetCode: "SVE", Number: "006", Series: "sv"},
}}

const list = "Pokémon: 7\n4 Riolu MEG 76\n3 Mega Lucario ex MEG 77\nTrainer: 4\n4 Switch MEG 130\nEnergy: 49\n49 Basic {F} Energy SVE 6\n"

func TestRun(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		deck     string
		wantCode int
		wantOut  []string
		notOut   []string
	}{
		{
			name:     "table",
			args:     []string{"-"},
			deck:     list,
			wantCode: 0,
			// 4 Basics: C(56,7)/C(60,7) = 0.6005
			wantOut: []string{"60 cards, 4 Basic Pokémon", "Mulligan: 60.1% per hand", "4 Riolu ", "3 Mega Lucario ex", "49 Fighting Energy", "T4", "All prized"},
			notOut:  []string{"warning:", "T5"},
		},
		{
			name:     "needs",
			args:     []string{"-n", "Mega Lucario ex", "--need", "2 Basic {F} Energy", "-t", "2", "-"},
			deck:     list,
			wantCode: 0,
			wantOut:  []string{"Need ", "Mega Lucario ex ", "2 Fighting Energy", "all of the above"},
		},
		{
			name:     "outs",
			args:     []string{"-n", "Riolu, Switch", "-"},
			deck:     list,
			wantCode: 0,
			wantOut:  []string{"Riolu or Switch"},
			notOut:   []string{"all of the above"},
		},
		{
			name:     "unmatched line warns",
			args:     []string{"-"},
			deck:     "Pokémon: 5\n4 Riolu MEG 76\n1 Iono PAL 185\nEnergy: 55\n55 Fighting Energy SVE 6\n",
			wantCode: 0,
			wantOut:  []string{`warning: unmatched line 3: "1 Iono PAL 185"`, "counted as a non-Basic card, so if it is a Basic", "1 Iono "},
		},
		{
			name:     "short deck warns",
			args:     []string{"-"},
			deck:     "4 Riolu MEG 76\n50 Fighting Energy SVE 6\n",
			wantCode: 0,
			wantOut:  []string{"warning: deck has 54 cards, not 60"},
		},
		{name: "unknown need", args: []string{"-n", "Pikachu", "-"}, deck: list, wantCode: 2},
		{name: "bad need count", args: []string{"-n", "0 Riolu", "-"}, deck: list, wantCode: 2},
		{name: "too many needs", args: []string{"-n", "Riolu", "-n", "Riolu", "-n", "Riolu", "-n", "Riolu", "-n", "Riolu", "-"}, deck: list, wantCode: 2},
		{name: "no basics", args: []string{"-"}, deck: "4 Switch MEG 130\n56 Fighting Energy SVE 6\n", wantCode: 2},
		{name: "no file", args: nil, wantCode: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := run(tt.args, strings.NewReader(tt.deck), &out, &errOut, fake)
			if code != tt.wantCode {
				t.Fatalf("code = %d, want %d\nstdout:\n%s\nstderr:\n%s", code, tt.wantCode, out.String(), errOut.String())
			}
			for _, w := range tt.wantOut {
				if !strings.Contains(out.String(), w) {
					t.Errorf("output missing %q:\n%s", w, out.String())
				}
			}
			for _, w := range tt.notOut {
				if strings.Contains(out.String(), w) {
					t.Errorf("output has %q:\n%s", w, out.String())
				}
			}
		})
	}
}

func TestRunJSON(t *testing.T) {
	var out bytes.Buffer
	code := run([]string{"--json", "-t", "2", "-n", "Riolu", "-"}, strings.NewReader(list), &out, &bytes.Buffer{}, fake)
	if code != 0 {
		t.Fatalf("code = %d", code)
	}
	var got report
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if got.Cards != 60 || got.Basics != 4 || got.Turns != 2 || len(got.Rows) != 4 || len(got.Needs) != 1 {
		t.Fatalf("report = %+v", got)
	}
	riolu := got.Rows[0]
	if riolu.Name != "Riolu" || !riolu.Basic || len(riolu.ByTurn) != 3 {
		t.Fatalf("riolu row = %+v", riolu)
	}
	// Riolu is the only Basic, so a playable hand always has one.
	if riolu.ByTurn[0] != 1 {
		t.Errorf("Riolu in hand = %v, want 1", riolu.ByTurn[0])
	}
	if got.Warnings == nil {
		t.Error("warnings should be [] not null")
	}
}

func TestMergePrintings(t *testing.T) {
	cat := &catalogtest.Fake{Cards: append(append([]catalog.Card{}, fake.Cards...),
		catalog.Card{ID: "sv01-001", Name: "Riolu", Category: catalog.Pokemon, Stage: "Basic", SetCode: "SVI", Number: "001", Series: "sv"})}
	var out bytes.Buffer
	code := run([]string{"-"}, strings.NewReader("2 Riolu MEG 76\n2 Riolu SVI 1\n56 Fighting Energy SVE 6\n"), &out, &bytes.Buffer{}, cat)
	if code != 0 {
		t.Fatalf("code = %d\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "4 Riolu ") || strings.Contains(out.String(), "2 Riolu") {
		t.Errorf("printings not merged:\n%s", out.String())
	}
}
