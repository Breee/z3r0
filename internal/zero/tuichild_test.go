package zero

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The TUI runs zero as a child for a few actions only; up, down, rm, stop,
// status, logs and rename go through the API (ADR 0096). This test lists the
// exceptions by the function that starts them. A new child call in the TUI
// fails the test until it is added here and in the PR body.
var tuiChildExceptions = []string{
	"bg:tui.go",          // vscode open (not an API route)
	"bg:tuinew.go",       // workspace new and add (in-process by ADR 0096)
	"bg:tuirun.go",       // remove a directory: workspace drop (in-process)
	"runZero:tuirun.go",  // doctor (in-process; works with zero-cp down)
	"agentCmd:tuirun.go", // the agent: the one child that gets the terminal
}

func TestTUIChildExceptionsListed(t *testing.T) {
	re := regexp.MustCompile(`(?m)\b(m\.bg|runZero|agentCmd)\(`)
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
			if d := regexp.MustCompile(`^func (\([^)]*\) )?(bg|runZero|agentCmd)\(`); d.MatchString(line) {
				continue
			}
			for _, m := range re.FindAllStringSubmatch(line, -1) {
				found = append(found, strings.TrimPrefix(m[1], "m.")+":"+n)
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
