package gate

import (
	"bufio"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestTopic(t *testing.T) {
	ok := []string{"refs/heads/zero/fix-login", "refs/heads/zero/a", "refs/heads/zero/" + strings.Repeat("a", 63)}
	bad := []string{"refs/heads/zero/", "refs/heads/zero/Fix", "refs/heads/zero/-x", "refs/heads/zero/a/b",
		"refs/heads/zero/" + strings.Repeat("a", 64), "refs/heads/main", "refs/tags/zero/a", "refs/heads/zero/a..b"}
	for _, r := range ok {
		if _, got := Topic(r); !got {
			t.Errorf("Topic(%q) refused", r)
		}
	}
	for _, r := range bad {
		if _, got := Topic(r); got {
			t.Errorf("Topic(%q) accepted", r)
		}
	}
}

// owners is a fake ownership record: ref -> workspace ID.
func owners(m map[string]string) Owner { return func(ref string) string { return m[ref] } }

func TestCheckRefs(t *testing.T) {
	a, n := strings.Repeat("a", 40), strings.Repeat("b", 40)
	ws := "z-0123456789ab"
	other := "z-ba9876543210"
	mine := owners(map[string]string{"refs/heads/zero/mine": ws})
	theirs := owners(map[string]string{"refs/heads/zero/theirs": other})
	type tc struct {
		name string
		ups  []Update
		own  Owner
		ok   bool
	}
	cases := []tc{
		{"create a free topic", []Update{{ZeroSHA, n, "refs/heads/zero/fix-a"}}, owners(nil), true},
		{"create two topics", []Update{{ZeroSHA, n, "refs/heads/zero/a"}, {ZeroSHA, n, "refs/heads/zero/b"}}, owners(nil), true},
		{"update own", []Update{{a, n, "refs/heads/zero/mine"}}, mine, true},
		{"update own with a create", []Update{{a, n, "refs/heads/zero/mine"}, {ZeroSHA, n, "refs/heads/zero/new"}}, mine, true},
		{"update a foreign topic", []Update{{a, n, "refs/heads/zero/theirs"}}, theirs, false},
		{"update a branch with no record", []Update{{a, n, "refs/heads/zero/free"}}, owners(nil), false},
		{"create a topic another workspace owns", []Update{{ZeroSHA, n, "refs/heads/zero/theirs"}}, theirs, false},
		{"second path segment", []Update{{ZeroSHA, n, "refs/heads/zero/mine/fix"}}, mine, false},
		{"delete own", []Update{{a, ZeroSHA, "refs/heads/zero/mine"}}, mine, false},
		{"tag", []Update{{ZeroSHA, n, "refs/tags/v1"}}, owners(nil), false},
		{"main", []Update{{a, n, "refs/heads/main"}}, owners(nil), false},
		{"zero/<name> without a record", []Update{{a, n, "refs/heads/zero/developer"}}, owners(nil), false},
		{"mixed own and main", []Update{{a, n, "refs/heads/zero/mine"}, {a, n, "refs/heads/main"}}, mine, false},
		{"path traversal", []Update{{ZeroSHA, n, "refs/heads/zero/../../main"}}, owners(nil), false},
		{"no updates", nil, owners(nil), false},
	}
	for _, c := range cases {
		err := CheckRefs(c.ups, ws, c.own)
		if (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestReadCommands(t *testing.T) {
	a, n := strings.Repeat("a", 40), strings.Repeat("b", 40)
	line := a + " " + n + " refs/heads/x\x00report-status\n"
	in := fmt.Sprintf("%04x%s0000PACK", len(line)+4, line)
	ups, _, err := ReadCommands(bufio.NewReader(strings.NewReader(in)))
	if err != nil || len(ups) != 1 || ups[0].Ref != "refs/heads/x" {
		t.Fatalf("%v %v", ups, err)
	}
	if _, _, err := ReadCommands(bufio.NewReader(strings.NewReader("0005"))); err == nil {
		t.Fatal("truncated accepted")
	}
}

func TestWriteCommands(t *testing.T) {
	a, n := strings.Repeat("a", 40), strings.Repeat("b", 40)
	ups := []Update{{a, n, "refs/heads/zero/x"}}
	cmd := func(caps string) string { return PktLine(a + " " + n + " refs/heads/zero/x\x00" + caps + "\n") }
	skip := PktLine("ci.skip\n")
	for _, c := range []struct{ caps, skipCI, want string }{
		{"report-status", "n", cmd("report-status") + "0000"},
		{"report-status", "y", cmd("report-status push-options") + "0000" + skip + "0000"},
		{"report-status push-options", "y", cmd("report-status push-options") + "0000" + skip},
	} {
		if got := WriteCommands(ups, c.caps, c.skipCI == "y"); got != c.want {
			t.Errorf("caps %q skip %s:\n got %q\nwant %q", c.caps, c.skipCI, got, c.want)
		}
	}
	// what was written parses back to the same updates
	got, _, err := ReadCommands(bufio.NewReader(strings.NewReader(WriteCommands(ups, "x", true))))
	if err != nil || len(got) != 1 || got[0] != ups[0] {
		t.Fatalf("%v %v", got, err)
	}
}

func TestPushOptions(t *testing.T) {
	in := PktLine("merge_request.create\n") + PktLine("merge_request.target=main") + "0000PACK"
	br := bufio.NewReader(strings.NewReader(in))
	opts, err := ReadOptions(br)
	if err != nil || !slices.Equal(opts, []string{"merge_request.create", "merge_request.target=main"}) {
		t.Fatalf("%q %v", opts, err)
	}
	if rest, _ := io.ReadAll(br); string(rest) != "PACK" {
		t.Errorf("rest %q", rest)
	}
	if got := WriteOptions(opts); got != PktLine("merge_request.create\n")+PktLine("merge_request.target=main\n")+"0000" {
		t.Errorf("written %q", got)
	}
	for caps, ok := range map[string]bool{"report-status push-options": true, "report-status": true, "push-options=1": false, "a Push-Options": false, "push-options-x": false} {
		if (CheckCaps(caps) == nil) != ok {
			t.Errorf("CheckCaps(%q) ok = %v", caps, !ok)
		}
	}
	if CheckOptions(nil, false) != nil {
		t.Error("no options refused")
	}
	for _, bad := range []string{"", "0003", "zzzz", "0009ab"} {
		if _, err := ReadOptions(bufio.NewReader(strings.NewReader(bad))); err == nil {
			t.Errorf("ReadOptions(%q) passes", bad)
		}
	}
}

// FuzzGateCommands feeds arbitrary bytes to the gate's parser (#100): it must
// not panic, and whatever it accepts must survive the rewrite unchanged.
func FuzzGateCommands(f *testing.F) {
	a, n := strings.Repeat("a", 40), strings.Repeat("b", 40)
	f.Add(PktLine(a+" "+n+" refs/heads/zero/dev\x00report-status push-options\n") + "0000PACK")
	f.Add(PktLine(a+" "+n+" refs/heads/main\n") + PktLine(a+" "+ZeroSHA+" refs/heads/zero/dev\n") + "0000")
	f.Add("0000")
	f.Add("ffff")
	f.Fuzz(func(t *testing.T, in string) {
		ups, caps, err := ReadCommands(bufio.NewReader(strings.NewReader(in)))
		if err != nil {
			return
		}
		if len(ups) > MaxRefUpdates {
			t.Fatalf("%d updates accepted", len(ups))
		}
		CheckRefs(ups, "z-0123456789ab", func(string) string { return "" })
		for _, skip := range []bool{false, true} {
			again, _, err := ReadCommands(bufio.NewReader(strings.NewReader(WriteCommands(ups, caps, skip))))
			if err != nil || !slices.Equal(again, ups) {
				t.Fatalf("rewrite changed the commands: %v %v -> %v", err, ups, again)
			}
		}
	})
}

func TestReadCommandsLimits(t *testing.T) {
	a := strings.Repeat("a", 40)
	one := PktLine(a + " " + a + " refs/heads/zero/dev\n")
	if _, _, err := ReadCommands(bufio.NewReader(strings.NewReader(strings.Repeat(one, MaxRefUpdates+1) + "0000"))); err == nil {
		t.Error("too many ref updates accepted")
	}
	long := PktLine(a + " " + a + " refs/heads/zero/" + strings.Repeat("x", MaxCommandLine) + "\n")
	if _, _, err := ReadCommands(bufio.NewReader(strings.NewReader(long + "0000"))); err == nil {
		t.Error("overlong command accepted")
	}
}

// The agent may ask for a merge request only when gitlab.mr.create is granted;
// every other push option is refused (#189, #134).
func TestCheckOptions(t *testing.T) {
	for _, c := range []struct {
		name     string
		opts     []string
		mrCreate bool
		ok       bool
	}{
		{"create granted", []string{"merge_request.create"}, true, true},
		{"title and target", []string{"merge_request.create", "merge_request.title=fix parser", "merge_request.target=develop"}, true, true},
		{"create not granted", []string{"merge_request.create"}, false, false},
		{"title not granted", []string{"merge_request.title=x"}, false, false},
		{"empty title", []string{"merge_request.create", "merge_request.title="}, true, false},
		{"empty target", []string{"merge_request.target= "}, true, false},
		{"ci.variable", []string{"ci.variable=A=b"}, true, false},
		{"ci.skip", []string{"ci.skip"}, true, false},
		{"merge when pipeline succeeds", []string{"merge_request.merge_when_pipeline_succeeds"}, true, false},
		{"newline in value", []string{"merge_request.title=x\nci.variable=A=b"}, true, false},
		{"nul in value", []string{"merge_request.title=x\x00"}, true, false},
		{"one bad among good", []string{"merge_request.create", "ci.skip"}, true, false},
		{"empty option", []string{""}, true, false},
		{"none", nil, false, true},
	} {
		err := CheckOptions(c.opts, c.mrCreate)
		if (err == nil) != c.ok {
			t.Errorf("%s: CheckOptions(%q, %v) = %v", c.name, c.opts, c.mrCreate, err)
		}
	}
}

// ParseMR reads the title and target the agent sent; neither is forwarded.
func TestParseMR(t *testing.T) {
	for _, c := range []struct {
		opts []string
		want MROptions
	}{
		{nil, MROptions{}},
		{[]string{"merge_request.create"}, MROptions{Create: true}},
		{[]string{"merge_request.create", "merge_request.title=fix parser", "merge_request.target=develop"}, MROptions{true, "fix parser", "develop"}},
		{[]string{"merge_request.title=a=b"}, MROptions{Title: "a=b"}},
	} {
		if got := ParseMR(c.opts); got != c.want {
			t.Errorf("ParseMR(%q) = %+v, want %+v", c.opts, got, c.want)
		}
	}
}
