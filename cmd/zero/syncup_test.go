package main

import (
	"os"
	"strings"
	"testing"
)

// Item 2: zero up through apiDispatch pulls the team config first. The call is
// in apiDispatch (the path zero up takes now), so this reads the source: a
// later edit that drops the call fails here, and so does a call placed after
// the API's up.
func TestUpSyncsTeamConfigBeforeApiUp(t *testing.T) {
	src, err := os.ReadFile("cli.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	i := strings.Index(s, "zero.SyncTeamConfig(os.Stderr)")
	j := strings.Index(s, "zero.Action(cmd, name, body, ask")
	if i < 0 {
		t.Fatal("apiDispatch does not sync the team config before zero up")
	}
	if i > j {
		t.Fatal("the team config is synced after the API's up started")
	}
}
