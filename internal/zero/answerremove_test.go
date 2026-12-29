package zero

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Item 3 (#402): the rm question shows the lines it asks about (the unpushed
// work) before it asks, and -y is the only automatic yes; no terminal is no.
func TestAnswerRemoveShowsLinesBeforeAsking(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "in")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString("n\n")
	f.Seek(0, 0)
	var out bytes.Buffer
	lines := []string{"unpushed: 2 commits on feature-x"}
	if askRemove(lines, f, &out) {
		t.Fatal("n is a yes")
	}
	got := out.String()
	if i, j := strings.Index(got, lines[0]), strings.Index(got, "[y/N]"); i < 0 || j < 0 || i > j {
		t.Fatalf("the unpushed work is not shown before the question: %q", got)
	}
}

func TestAnswerRemoveYesFlagAndNoTerminal(t *testing.T) {
	if !answerRemove(true, nil, nil, &bytes.Buffer{}) {
		t.Fatal("-y is not a yes")
	}
	// no terminal: the answer is no, nothing is read
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "in"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString("y\n")
	if answerRemove(false, []string{"x"}, f, &bytes.Buffer{}) {
		t.Fatal("a non-terminal answered yes")
	}
}
