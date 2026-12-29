package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Breee/z3r0/internal/zero"
)

// A question of an operation: the CLI asks y or n in its own terminal. These
// cases do not need a pty: the terminal is a flag, the answer a reader.
func widen() zero.Operation {
	return zero.Operation{Result: &zero.Result{Kind: "widen", Lines: []string{"network example.org"}}}
}

func TestQuestionYes(t *testing.T) {
	var out bytes.Buffer
	if !answerQuestion(true, strings.NewReader("y\n"), &out, widen(), false) {
		t.Fatal("y is not a yes")
	}
	if !strings.Contains(out.String(), "network example.org") || !strings.Contains(out.String(), "[y/N]") {
		t.Errorf("the question did not show the lines: %q", out.String())
	}
	if !answerQuestion(true, strings.NewReader("yes\n"), &out, widen(), false) {
		t.Error("yes is not a yes")
	}
}

func TestQuestionNo(t *testing.T) {
	for _, in := range []string{"n\n", "no\n", "\n", ""} {
		var out bytes.Buffer
		if answerQuestion(true, strings.NewReader(in), &out, widen(), false) {
			t.Errorf("answer %q is a yes", in)
		}
	}
}

// Without a terminal nothing is read and the answer is no (ADR 0096).
func TestQuestionNonInteractive(t *testing.T) {
	var out bytes.Buffer
	if answerQuestion(false, strings.NewReader("y\n"), &out, widen(), false) {
		t.Fatal("no terminal, y piped in: the answer was yes")
	}
	if out.Len() != 0 {
		t.Errorf("no terminal, but the question was written: %q", out.String())
	}
}

// --approve answers yes to both kinds, with or without a terminal, and asks nothing.
func TestQuestionApprove(t *testing.T) {
	var out bytes.Buffer
	for _, tty := range []bool{true, false} {
		if !answerQuestion(tty, strings.NewReader("n\n"), &out, widen(), true) {
			t.Errorf("--approve (tty %v) is not a yes", tty)
		}
	}
	first := zero.Operation{Result: &zero.Result{Kind: "first_run", Lines: []string{"x"}}}
	if !answerQuestion(false, strings.NewReader(""), &out, first, true) {
		t.Error("--approve does not answer the first run")
	}
	if out.Len() != 0 {
		t.Errorf("--approve asked: %q", out.String())
	}
}

// An operation with no question is no answer.
func TestQuestionNone(t *testing.T) {
	if answerQuestion(true, strings.NewReader("y\n"), &bytes.Buffer{}, zero.Operation{}, true) {
		t.Error("no question, --approve: yes")
	}
}
