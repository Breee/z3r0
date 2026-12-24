package main

import (
	"slices"
	"testing"

	"github.com/spf13/cobra"
)

// zero mr hands its flags to dispatch as --title X and --target Y (#189).
func TestMRGivenFlags(t *testing.T) {
	root := newRoot()
	root.SetArgs([]string{"mr", "--title", "fix parser", "--target", "develop"})
	var got []string
	mr := findCmd(root, "mr")
	if mr == nil {
		t.Fatal("no mr command")
	}
	mr.RunE = func(c *cobra.Command, a []string) error {
		got = given(c)
		return nil
	}
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	for _, want := range [][]string{{"--title", "fix parser"}, {"--target", "develop"}} {
		if !slices.Contains(got, want[0]) || !slices.Contains(got, want[1]) {
			t.Errorf("given = %q, want %q", got, want)
		}
	}
}

func findCmd(root *cobra.Command, name string) *cobra.Command {
	for _, c := range root.Commands() {
		if c.Name() == name {
			return c
		}
	}
	return nil
}
