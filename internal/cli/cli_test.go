package cli

import (
	"errors"
	"io"
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantFmt  string
		wantN    int
		wantNeed []string
		wantList []string
		wantPos  []string
	}{
		{name: "defaults", wantFmt: "standard", wantN: 4, wantList: []string{"a", "b"}},
		{name: "flags before args", args: []string{"--format", "expanded", "deck.txt"}, wantFmt: "expanded", wantN: 4, wantList: []string{"a", "b"}, wantPos: []string{"deck.txt"}},
		{name: "flags after args", args: []string{"deck.txt", "-f", "glc", "-t", "2"}, wantFmt: "glc", wantN: 2, wantList: []string{"a", "b"}, wantPos: []string{"deck.txt"}},
		{name: "stdin dash", args: []string{"-", "--turns=1"}, wantFmt: "standard", wantN: 1, wantList: []string{"a", "b"}, wantPos: []string{"-"}},
		{name: "repeatable keeps commas", args: []string{"-n", "1 Rare Candy", "--need", "2 Lucario, Riolu"}, wantFmt: "standard", wantN: 4, wantNeed: []string{"1 Rare Candy", "2 Lucario, Riolu"}, wantList: []string{"a", "b"}},
		{name: "slice splits and replaces default", args: []string{"--list", "sv, me", "--list", "xy"}, wantFmt: "standard", wantN: 4, wantList: []string{"sv", "me", "xy"}},
		{name: "after --", args: []string{"x", "--", "-f", "y"}, wantFmt: "standard", wantN: 4, wantList: []string{"a", "b"}, wantPos: []string{"x", "-f", "y"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fs := NewFlagSet("test", ContinueOnError)
			fs.SetOutput(io.Discard)
			format := fs.StringP("format", "f", "standard", "")
			turns := fs.IntP("turns", "t", 4, "")
			need := fs.StringArrayP("need", "n", nil, "")
			list := fs.StringSlice("list", []string{"a", "b"}, "")
			if err := fs.Parse(tt.args); err != nil {
				t.Fatal(err)
			}
			if *format != tt.wantFmt || *turns != tt.wantN {
				t.Errorf("format, turns = %q, %d; want %q, %d", *format, *turns, tt.wantFmt, tt.wantN)
			}
			if !reflect.DeepEqual(*need, tt.wantNeed) {
				t.Errorf("need = %q, want %q", *need, tt.wantNeed)
			}
			if !reflect.DeepEqual(*list, tt.wantList) {
				t.Errorf("list = %q, want %q", *list, tt.wantList)
			}
			if got := fs.Args(); len(got) != len(tt.wantPos) || (len(got) > 0 && !reflect.DeepEqual(got, tt.wantPos)) {
				t.Errorf("args = %q, want %q", got, tt.wantPos)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	fs := NewFlagSet("test", ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Bool("json", false, "")
	if err := fs.Parse([]string{"deck.txt", "--nope"}); err == nil {
		t.Error("want error for an unknown flag after an argument")
	}
	fs = NewFlagSet("test", ContinueOnError)
	fs.SetOutput(io.Discard)
	if err := fs.Parse([]string{"--help"}); !errors.Is(err, ErrHelp) {
		t.Errorf("err = %v, want ErrHelp", err)
	}
}
