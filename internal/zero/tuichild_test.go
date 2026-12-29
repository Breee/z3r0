package zero

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The TUI runs no zero child (#401). Its work is in-process or through the API.
// The one child is the agent: the ssh attach that gets the terminal, built in
// agentCmd. This test fails on a new exec in the TUI until it is listed here.
var tuiChildExceptions = []string{
	"Command:tuirun.go",  // agentCmd: the ssh attach, the one child with the terminal
	"agentCmd:tuirun.go", // the call of agentCmd by the screen
}

func TestTUIChildExceptionsListed(t *testing.T) {
	re := regexp.MustCompile(`(?m)\b(exec\.Command|agentCmd)\(`)
	var found []string
	files, _ := os.ReadDir(".")
	for _, f := range files {
		n := f.Name()
		if !strings.HasPrefix(n, "tui") || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
			continue
		}
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), "func ") && !strings.Contains(line, "(") {
				continue
			}
			// a definition line names the function, not a call
			if d := regexp.MustCompile(`^func (\([^)]*\) )?(agentCmd)\(`); d.MatchString(line) {
				continue
			}
			for _, m := range re.FindAllStringSubmatch(line, -1) {
				found = append(found, strings.TrimPrefix(m[1], "exec.")+":"+n)
			}
		}
	}
	slices.Sort(found)
	found = slices.Compact(found)
	want := append([]string(nil), tuiChildExceptions...)
	slices.Sort(want)
	want = slices.Compact(want)
	if !slices.Equal(found, want) {
		t.Fatalf("the TUI's child-zero calls changed\n got: %v\nwant: %v\nupdate tuiChildExceptions and the PR body", found, want)
	}
}
