// Package ops is the operation store of the API (ADR 0096): an operation has
// an ID, a state, progress lines, and waits for the user's answer when its work
// stops on a widened policy. It knows no workspace, sandbox or terminal: the
// work is passed in by the caller, and the answer is given through Confirm.
// Nothing here prompts. A missing answer is a no.
package ops

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/Breee/z3r0/internal/core"
)

// States of an operation.
const (
	Running           = "running"
	NeedsConfirmation = "needs_confirmation"
	Succeeded         = "succeeded"
	Failed            = "failed"
)

// Timeout is how long a stop waits for the answer; then it is a no. A variable
// so a test can shorten it.
var Timeout = 5 * time.Minute

// Retention is how long a finished operation stays readable; then it is
// dropped. A variable so a test can shorten it.
var Retention = 10 * time.Minute

// Error is the failure of an operation, its message already clean.
type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Kinds of a question the user answers (Result.Kind).
const (
	FirstRun = "first_run" // the workspace has no policy yet; the policy is shown
	Widen    = "widen"     // a policy widens; the lines that widen are shown
	Rm       = "rm"        // the sandbox is removed; what only the sandbox holds is shown
)

// Result is the question of a needs_confirmation stop (Kind, and the Lines
// shown), or the last line of a finished operation (Text).
type Result struct {
	Kind  string   `json:"kind,omitempty"`
	Lines []string `json:"lines,omitempty"`
	Text  string   `json:"text,omitempty"`
}

// Approval is the record of one question the operation asked and the user
// answered. Shown is a hash of the lines shown, so the record says which
// question was answered without keeping the text. Answer is "yes" or "no";
// By is how it was decided: "answered" (the client sent it), "timeout" (no
// answer in time: a no).
type Approval struct {
	Kind   string    `json:"kind"`
	Shown  string    `json:"shown"`
	Answer string    `json:"answer"`
	By     string    `json:"by"`
	At     time.Time `json:"at"`
}

// Decided values of Approval.By.
const (
	ByAnswered = "answered"
	ByTimeout  = "timeout"
)

// Operation is what the API answers for up, down and rm.
type Operation struct {
	ID        string     `json:"id"`
	Workspace string     `json:"workspace"`
	Kind      string     `json:"kind"`
	State     string     `json:"state"`
	Progress  []string   `json:"progress"`
	Error     *Error     `json:"error,omitempty"`
	Result    *Result    `json:"result,omitempty"`
	Approvals []Approval `json:"approvals"`
}

// Work is what an operation does. It calls ask with the kind of question and
// the lines shown; ask returns true only for a yes. Its output is the progress.
type Work func(ask func(kind string, lines []string) bool, out io.Writer) error

// Errors of Confirm.
var (
	ErrUnknown    = errors.New("no such operation")
	ErrNotWaiting = errors.New("operation is not waiting for an answer")
)

type op struct {
	o        Operation
	pending  bool
	answer   chan bool
	asked    Approval  // the open question, recorded when it is decided
	last     string    // last non-empty line written, kept even past maxProgressLines
	finished time.Time // zero while running
}

// Operations is what the API needs from the store. The API depends on this
// interface; the store is the one implementation.
type Operations interface {
	Start(workspace, kind string, work Work) Operation
	Get(id string) (Operation, bool)
	Confirm(id string, yes bool) error
}

// Store holds the operations of one server. It lives in memory.
type Store struct {
	mu      sync.Mutex
	m       map[string]*op
	timeout time.Duration // how long a stop waits; copied from Timeout by New
}

// New returns an empty store. Its stops wait Timeout as it is now.
func New() Operations { return &Store{m: map[string]*op{}, timeout: Timeout} }

func newID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "op-" + hex.EncodeToString(b)
}

// Start runs work in the background and returns the operation as it is now.
func (s *Store) Start(workspace, kind string, work Work) Operation {
	st := &op{o: Operation{ID: newID(), Workspace: workspace, Kind: kind, State: Running, Progress: []string{}, Approvals: []Approval{}}}
	s.mu.Lock()
	s.sweep(time.Now())
	s.m[st.o.ID] = st
	snap := st.o
	s.mu.Unlock()
	go s.run(st, work)
	return snap
}

func (s *Store) run(st *op, work Work) {
	w := &progress{s: s, st: st}
	err := work(func(kind string, lines []string) bool { return s.ask(st, kind, lines) }, w)
	w.flush()
	s.finish(st, err)
}

// ask stops the operation until the answer comes or Timeout passes. It returns
// true only for yes; no answer, a no and a timeout are all false.
func (s *Store) ask(st *op, kind string, lines []string) bool {
	ch := make(chan bool, 1)
	s.mu.Lock()
	st.pending, st.answer = true, ch
	st.o.State = NeedsConfirmation
	st.o.Result = &Result{Kind: kind, Lines: append([]string(nil), lines...)}
	st.asked = Approval{Kind: kind, Shown: shownHash(lines)}
	s.mu.Unlock()
	select {
	case yes := <-ch:
		return yes
	case <-time.After(s.timeout):
		return s.expire(st, ch)
	}
}

// shownHash identifies the lines a question showed.
func shownHash(lines []string) string {
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// decide records the answer to the open question. The caller holds mu.
func (st *op) decide(answer, by string) {
	a := st.asked
	a.Answer, a.By, a.At = answer, by, time.Now()
	st.o.Approvals = append(st.o.Approvals, a)
}

// expire ends a stop whose time is up. If an answer was given at the boundary
// (Confirm took it before this lock), that answer is the one taken: a yes that
// got 202 is never dropped. Otherwise the stop is no.
func (s *Store) expire(st *op, ch chan bool) bool {
	s.mu.Lock()
	if st.pending && st.answer == ch {
		st.pending = false
		st.o.State = Running
		st.o.Result = nil
		st.decide("no", ByTimeout)
		s.mu.Unlock()
		return false
	}
	s.mu.Unlock()
	// Confirm cleared pending and sends its answer once to the buffered ch
	return <-ch
}

// sweep drops the finished operations older than Retention. The caller holds mu.
func (s *Store) sweep(now time.Time) {
	for id, st := range s.m {
		if !st.finished.IsZero() && now.Sub(st.finished) > Retention {
			delete(s.m, id)
		}
	}
}

func (s *Store) finish(st *op, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.finished = time.Now()
	st.pending = false
	st.o.Result = nil
	if st.last != "" {
		st.o.Result = &Result{Text: st.last}
	}
	if err != nil {
		st.o.State = Failed
		code := "failed"
		var coded interface{ ErrorCode() string }
		if errors.As(err, &coded) {
			code = coded.ErrorCode()
		}
		st.o.Error = &Error{Code: code, Message: core.Clean(err.Error())}
		return
	}
	st.o.State = Succeeded
}

// Get returns a copy of the operation.
func (s *Store) Get(id string) (Operation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sweep(time.Now())
	st, ok := s.m[id]
	if !ok {
		return Operation{}, false
	}
	return st.o, true
}

// Confirm gives the answer to a waiting operation. Only the first answer to a
// stop is taken; any other is ErrNotWaiting.
func (s *Store) Confirm(id string, yes bool) error {
	s.mu.Lock()
	st, ok := s.m[id]
	if !ok {
		s.mu.Unlock()
		return ErrUnknown
	}
	if !st.pending {
		s.mu.Unlock()
		return ErrNotWaiting
	}
	st.pending = false
	st.o.State = Running
	st.o.Result = nil
	ans := "no"
	if yes {
		ans = "yes"
	}
	st.decide(ans, ByAnswered)
	ch := st.answer
	s.mu.Unlock()
	select {
	case ch <- yes: // buffered for the one answer: never blocks
	default:
		return ErrNotWaiting
	}
	return nil
}

// progress turns the work's output into progress lines, cleaned of control
// bytes, as they are written.
type progress struct {
	s   *Store
	st  *op
	buf bytes.Buffer
}

// Limits of what an operation keeps: a line longer than maxLineBytes is cut
// (a partial line without a newline is cut the same way), and at most
// maxProgressLines lines are kept. Both bound the memory of one operation.
const (
	maxLineBytes     = 4096
	maxProgressLines = 2000
)

func (p *progress) Write(b []byte) (int, error) {
	p.buf.Write(b)
	for {
		line, err := p.buf.ReadString('\n')
		if err != nil {
			p.buf.WriteString(line) // keep the partial line for the next write
			break
		}
		p.add(line)
	}
	if p.buf.Len() > maxLineBytes {
		// a partial line that never ends is cut here, not kept whole
		p.add(p.buf.String())
		p.buf.Reset()
	}
	return len(b), nil
}

func (p *progress) flush() {
	if p.buf.Len() > 0 {
		p.add(p.buf.String())
		p.buf.Reset()
	}
}

func (p *progress) add(line string) {
	line = core.Clean(strings.TrimSpace(line))
	if len(line) > maxLineBytes {
		line = line[:maxLineBytes]
	}
	if line == "" {
		return
	}
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	p.st.last = line
	if len(p.st.o.Progress) >= maxProgressLines {
		return
	}
	p.st.o.Progress = append(p.st.o.Progress, line)
}
