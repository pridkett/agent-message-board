package main

import "testing"

// stringFlag rejects any flag it does not recognize, so a command that accepts
// siblings cannot use it: each flag rejects the others. That shipped briefly and
// made `coord user register --handle h --display-name n` and
// `coord register --name n --no-user` both fail with "unknown flag" — invisible
// to unit tests, caught only by running the real binary.
func TestParseNamedFlagsAcceptsSiblings(t *testing.T) {
	values, flags, err := parseNamedFlags(
		[]string{"--handle", "pwagstrom", "--display-name", "Patrick Wagstrom"},
		[]string{"--handle", "--display-name"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if values["--handle"] != "pwagstrom" || values["--display-name"] != "Patrick Wagstrom" {
		t.Fatalf("values = %v", values)
	}
	if len(flags) != 0 {
		t.Fatalf("flags = %v", flags)
	}
}

func TestParseNamedFlagsMixesValueAndBoolFlags(t *testing.T) {
	values, flags, err := parseNamedFlags(
		[]string{"--name", "agent-1", "--no-user"},
		[]string{"--name"}, []string{"--user", "--no-user"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if values["--name"] != "agent-1" {
		t.Fatalf("name = %q", values["--name"])
	}
	if !flags["--no-user"] || flags["--user"] {
		t.Fatalf("flags = %v", flags)
	}
}

func TestParseNamedFlagsAcceptsEqualsForm(t *testing.T) {
	values, _, err := parseNamedFlags([]string{"--handle=abc"}, []string{"--handle"}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if values["--handle"] != "abc" {
		t.Fatalf("handle = %q", values["--handle"])
	}
}

func TestParseNamedFlagsRejectsMisuse(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"unknown flag", []string{"--nope"}},
		{"missing value", []string{"--handle"}},
		{"repeated value flag", []string{"--handle", "a", "--handle", "b"}},
		{"value on a boolean flag", []string{"--no-user=yes"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := parseNamedFlags(tc.args, []string{"--handle"}, []string{"--no-user"}); err == nil {
				t.Fatalf("expected an error for %v", tc.args)
			}
		})
	}
}
