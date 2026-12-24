package github

import (
	"slices"
	"testing"

	"github.com/Breee/z3r0/internal/core"
)

func TestParseRemote(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:Breee/z3r0.git":           "Breee/z3r0",
		"https://github.com/Breee/z3r0":           "Breee/z3r0",
		"https://user@github.com/Breee/z3r0.git/": "Breee/z3r0",
		"ssh://git@github.com:22/Breee/z3r0.git":  "Breee/z3r0",
	} {
		got, ok := ParseRemote(in)
		if !ok || got != want {
			t.Errorf("ParseRemote(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"git@gitlab.com:a/b.git", "https://github.com/a", "https://github.com/a/b/c"} {
		if _, ok := ParseRemote(in); ok {
			t.Errorf("ParseRemote(%q) accepted", in)
		}
	}
}

func TestEgressAllowsFetchRefusesPush(t *testing.T) {
	allow, deny, err := Forge{}.Egress([]string{"Breee/z3r0"})
	if err != nil {
		t.Fatal(err)
	}
	if len(allow) != 2 || allow[0].Path != "/Breee/z3r0.git/info/refs" {
		t.Fatalf("allow = %+v", allow)
	}
	if len(deny) == 0 || deny[0].Path != "/**/git-receive-pack" {
		t.Fatalf("deny = %+v", deny)
	}
	if _, _, err := (Forge{}).Egress([]string{"Breee/*"}); err == nil {
		t.Error("glob path accepted")
	}
}

func TestPermissions(t *testing.T) {
	got, err := Forge{}.Permissions([]string{"git.read", "git.push", "github.pr.read"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"metadata:read", "contents:read", "contents:write", "pull_requests:read"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if _, err := (Forge{}).Permissions([]string{"gitlab.mr.read"}, nil); err == nil {
		t.Error("gitlab capability accepted by github")
	}
	if _, err := (Forge{}).Permissions(nil, []string{"get_project"}); err == nil {
		t.Error("tool accepted before tools exist")
	}
}

func TestNotBuiltMintsNothing(t *testing.T) {
	if _, _, err := (Forge{}).Mint("x", nil, nil); err == nil {
		t.Error("Mint returned no error")
	}
	var _ core.ForgeHost = Forge{}
}
