// Package cli is a small layer over the standard flag package. It adds
// the few things deckstrat's commands use: one-letter shorthands, flags
// that collect a list, and flags after positional arguments
// ("validate deck.txt --format expanded").
package cli

import (
	"flag"
	"strings"
)

// ErrorHandling and its values are the standard flag package's.
type ErrorHandling = flag.ErrorHandling

const (
	ContinueOnError = flag.ContinueOnError
	ExitOnError     = flag.ExitOnError
	PanicOnError    = flag.PanicOnError
)

// ErrHelp is returned by Parse when -h or --help is given.
var ErrHelp = flag.ErrHelp

// FlagSet is a flag.FlagSet with shorthand and list flags.
type FlagSet struct {
	*flag.FlagSet
}

// NewFlagSet returns an empty FlagSet.
func NewFlagSet(name string, handling ErrorHandling) *FlagSet {
	return &FlagSet{flag.NewFlagSet(name, handling)}
}

// alias registers short as another name for the flag called name.
func (f *FlagSet) alias(name, short string) {
	if short == "" {
		return
	}
	f.Var(f.Lookup(name).Value, short, "shorthand for --"+name)
}

// StringP is String with a one-letter shorthand.
func (f *FlagSet) StringP(name, short, value, usage string) *string {
	p := f.String(name, value, usage)
	f.alias(name, short)
	return p
}

// IntP is Int with a one-letter shorthand.
func (f *FlagSet) IntP(name, short string, value int, usage string) *int {
	p := f.Int(name, value, usage)
	f.alias(name, short)
	return p
}

// StringSlice defines a list flag. Each use adds comma-separated values;
// the first use replaces the default.
func (f *FlagSet) StringSlice(name string, value []string, usage string) *[]string {
	v := &listValue{list: append([]string(nil), value...), split: true}
	f.Var(v, name, usage)
	return &v.list
}

// StringArrayP defines a repeatable flag with a shorthand. Each use adds
// one value, commas and all; the first use replaces the default.
func (f *FlagSet) StringArrayP(name, short string, value []string, usage string) *[]string {
	v := &listValue{list: append([]string(nil), value...)}
	f.Var(v, name, usage)
	f.alias(name, short)
	return &v.list
}

// Parse parses args. Unlike the standard package it keeps going past
// positional arguments, so flags may come before or after them. After
// "--", everything is positional. Args, NArg and Arg return the
// positional arguments.
func (f *FlagSet) Parse(args []string) error {
	var positional []string
	for {
		if err := f.FlagSet.Parse(args); err != nil {
			return err
		}
		rest := f.FlagSet.Args()
		if len(rest) == 0 {
			break
		}
		if used := len(args) - len(rest); used > 0 && args[used-1] == "--" {
			positional = append(positional, rest...)
			break
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
	// A leading "--" makes the standard parser keep the rest as is.
	return f.FlagSet.Parse(append([]string{"--"}, positional...))
}

type listValue struct {
	list  []string
	split bool
	set   bool
}

func (v *listValue) String() string {
	if v == nil {
		return ""
	}
	return strings.Join(v.list, ",")
}

func (v *listValue) Set(s string) error {
	if !v.set {
		v.list, v.set = nil, true
	}
	if !v.split {
		v.list = append(v.list, s)
		return nil
	}
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			v.list = append(v.list, part)
		}
	}
	return nil
}
