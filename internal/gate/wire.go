// Package gate holds the wire format of a git push as the push gate reads and
// writes it, and the checks on what a sandbox may push.
package gate

import (
	"bufio"
	"crypto/sha1"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ZeroSHA is the object name git uses for "no object".
const ZeroSHA = "0000000000000000000000000000000000000000"

// Limits on what the gate parses from a sandbox (#100). A normal push names a
// handful of refs in short lines.
const (
	MaxRefUpdates  = 32
	MaxCommandLine = 1024
)

type Update struct{ Old, New, Ref string }

// ReadCommands reads the ref update commands of a receive-pack request up to
// the first flush packet. caps is the capability list of the first command.
func ReadCommands(r *bufio.Reader) (ups []Update, caps string, err error) {
	for {
		head := make([]byte, 4)
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, "", fmt.Errorf("truncated request")
		}
		n, err := strconv.ParseUint(string(head), 16, 16)
		if err != nil {
			return nil, "", fmt.Errorf("bad pkt-line")
		}
		if n == 0 {
			return ups, caps, nil
		}
		if n < 4 {
			return nil, "", fmt.Errorf("unsupported pkt-line")
		}
		if n > MaxCommandLine {
			return nil, "", fmt.Errorf("command line longer than %d bytes", MaxCommandLine)
		}
		if len(ups) == MaxRefUpdates {
			return nil, "", fmt.Errorf("more than %d ref updates in one push", MaxRefUpdates)
		}
		line := make([]byte, n-4)
		if _, err := io.ReadFull(r, line); err != nil {
			return nil, "", fmt.Errorf("truncated request")
		}
		s, c, _ := strings.Cut(string(line), "\x00")
		if len(ups) == 0 {
			caps = strings.TrimSpace(c)
		}
		f := strings.Fields(s)
		if len(f) != 3 || len(f[0]) != 40 || len(f[1]) != 40 {
			return nil, "", fmt.Errorf("unsupported command %q", s)
		}
		ups = append(ups, Update{f[0], f[1], f[2]})
	}
}

// ReadOptions reads the push options that follow the commands when the
// client announced push-options, up to their flush packet.
func ReadOptions(r *bufio.Reader) ([]string, error) {
	var opts []string
	for {
		head := make([]byte, 4)
		if _, err := io.ReadFull(r, head); err != nil {
			return nil, fmt.Errorf("truncated request")
		}
		n, err := strconv.ParseUint(string(head), 16, 16)
		if err != nil || (n != 0 && n < 4) {
			return nil, fmt.Errorf("unsupported pkt-line")
		}
		if n == 0 {
			return opts, nil
		}
		if n > MaxCommandLine || len(opts) == MaxRefUpdates {
			return nil, fmt.Errorf("push options too long or too many")
		}
		line := make([]byte, n-4)
		if _, err := io.ReadFull(r, line); err != nil {
			return nil, fmt.Errorf("truncated request")
		}
		opts = append(opts, strings.TrimSuffix(string(line), "\n"))
	}
}

// CheckCaps refuses a capability that git reads as push-options but the gate
// would not ("push-options=x"): its options would reach the forge unchecked.
func CheckCaps(caps string) error {
	for _, c := range strings.Fields(caps) {
		if c != "push-options" && strings.HasPrefix(strings.ToLower(c), "push-options") {
			return fmt.Errorf("capability %q not allowed", c)
		}
	}
	return nil
}

// MROptions is the merge request the agent asks for with push options (#189):
// merge_request.create opens it on the gate's side, title and target are its
// values. Without create nothing is opened.
type MROptions struct {
	Create        bool
	Title, Target string
}

// CheckOptions refuses the agent's push options unless they ask for a merge
// request the workspace may have (gitlab.mr.create): only merge_request.create,
// merge_request.title=X and merge_request.target=X pass, with non-empty values
// and no control characters. Every other option (ci.variable, merge when
// pipeline succeeds, remove source branch, ...) is refused, because the forge
// would act on it with only push permission (#134). The gate forwards none of
// them; it opens the merge request itself (#189).
func CheckOptions(opts []string, mrCreate bool) error {
	for _, o := range opts {
		if !mrCreate || strings.ContainsAny(o, "\n\x00") || !allowedOption(o) {
			return fmt.Errorf("push option %q not allowed", o)
		}
	}
	return nil
}

// allowedOption: the three merge request options with a value.
func allowedOption(o string) bool {
	if o == "merge_request.create" {
		return true
	}
	for _, p := range []string{"merge_request.title=", "merge_request.target="} {
		if v, ok := strings.CutPrefix(o, p); ok {
			return strings.TrimSpace(v) != ""
		}
	}
	return false
}

// ParseMR reads the merge request options of a push; Create is false when
// none asks for one. Call it only after CheckOptions passed.
func ParseMR(opts []string) MROptions {
	var m MROptions
	for _, o := range opts {
		if o == "merge_request.create" {
			m.Create = true
		} else if v, ok := strings.CutPrefix(o, "merge_request.title="); ok {
			m.Title = v
		} else if v, ok := strings.CutPrefix(o, "merge_request.target="); ok {
			m.Target = v
		}
	}
	return m
}

func PktLine(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

// WriteCommands is the command section of a receive-pack request for ups.
// With skipCI the push option ci.skip is added (#102): the forge records the
// pipeline as skipped, so agent-written CI code runs only when a human starts
// it. The rest of the request must follow: the client's own push options if
// it announced push-options (WriteOptions), then the pack.
func WriteCommands(ups []Update, caps string, skipCI bool) string {
	hadOpts := slices.Contains(strings.Fields(caps), "push-options")
	if skipCI && !hadOpts {
		caps = strings.TrimSpace(caps + " push-options")
	}
	var b strings.Builder
	for i, u := range ups {
		l := u.Old + " " + u.New + " " + u.Ref
		if i == 0 {
			l += "\x00" + caps
		}
		b.WriteString(PktLine(l + "\n"))
	}
	b.WriteString("0000")
	if skipCI {
		b.WriteString(PktLine("ci.skip\n"))
		if !hadOpts {
			b.WriteString("0000")
		}
	}
	return b.String()
}

// WriteOptions is the client's push option section after WriteCommands.
func WriteOptions(opts []string) string {
	var b strings.Builder
	for _, o := range opts {
		b.WriteString(PktLine(o + "\n"))
	}
	return b.String() + "0000"
}

// topicRe is the one path segment after zero/ (ADR 0085): a branch below it
// would conflict with the branch itself in git.
var topicRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// TopicRef is the branch of one merge request: refs/heads/zero/<topic>.
func TopicRef(topic string) string { return "refs/heads/zero/" + topic }

// Topic returns the topic of a ref the gate may write, and false for every
// other ref (other heads, tags, nested paths, a bad topic).
func Topic(ref string) (string, bool) {
	t, ok := strings.CutPrefix(ref, "refs/heads/zero/")
	return t, ok && topicRe.MatchString(t)
}

// Owner tells which workspace created a zero/<topic> branch; "" when no
// record says so. The gate asks it for every ref it may update.
type Owner func(ref string) string

// CheckRefs allows, for a workspace with the ID ws (ADR 0085): a create of a
// free zero/<topic> (old id all zeros) and an update of a zero/<topic> that
// ws created (owner(ref) == ws). Deletes, tags, other refs and branches of
// other workspaces are refused.
func CheckRefs(ups []Update, ws string, owner Owner) error {
	if len(ups) == 0 {
		return fmt.Errorf("no ref updates")
	}
	for _, u := range ups {
		if _, ok := Topic(u.Ref); !ok || strings.Contains(u.Ref, "..") {
			return fmt.Errorf("%s: only refs/heads/zero/<topic> may be pushed (one path segment)", u.Ref)
		}
		if u.New == ZeroSHA {
			return fmt.Errorf("%s: delete not allowed", u.Ref)
		}
		if u.Old == ZeroSHA {
			if o := owner(u.Ref); o != "" && o != ws {
				return fmt.Errorf("%s was not created by this workspace; push a new zero/<topic>", u.Ref)
			}
			continue
		}
		if owner(u.Ref) != ws {
			return fmt.Errorf("%s was not created by this workspace; push a new zero/<topic>", u.Ref)
		}
	}
	return nil
}

// ReadReport is nil when a report-status answer says the pack was unpacked
// and ref was updated; otherwise the error carries the forge's line.
func ReadReport(r *bufio.Reader, ref string) error {
	lines, err := ReadOptions(r)
	if err != nil {
		return fmt.Errorf("forge answer not understood")
	}
	if len(lines) > 0 && lines[0] == "unpack ok" && slices.Contains(lines[1:], "ok "+ref) {
		return nil
	}
	return fmt.Errorf("forge refused the push: %s", strings.Join(lines, "; "))
}

// EmptyPack is a pack without objects: the objects of a checked push are
// already on the forge.
func EmptyPack() []byte {
	p := []byte("PACK\x00\x00\x00\x02\x00\x00\x00\x00")
	sum := sha1.Sum(p)
	return append(p, sum[:]...)
}
