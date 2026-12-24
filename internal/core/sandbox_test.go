package core

import (
	"os"
	"strings"
	"testing"
)

// fakeRT records the calls a RuntimeProvider makes on its Runtime.
type fakeRT struct {
	Runtime
	calls []string
}

func (f *fakeRT) Name() string            { return "fake" }
func (f *fakeRT) Reachable() bool         { return true }
func (f *fakeRT) List() ([]string, error) { return []string{"a", "b"}, nil }
func (f *fakeRT) Stopped(n string) bool   { return n == "b" }
func (f *fakeRT) Delete(n string) error   { f.calls = append(f.calls, "delete "+n); return nil }
func (f *fakeRT) SetRule(n, r string, _ map[string]any) error {
	f.calls = append(f.calls, "setrule "+n+" "+r)
	return nil
}
func (f *fakeRT) AllowEgress(n, r, bin, acc string, hosts []string) error {
	f.calls = append(f.calls, "egress "+n+" "+r+" "+bin+" "+acc+" "+strings.Join(hosts, ","))
	return nil
}
func (f *fakeRT) Create(n, img, pol string, creds, env []string, src, dst string) error {
	b, err := os.ReadFile(pol)
	if err != nil {
		return err
	}
	f.calls = append(f.calls, "create "+n+" "+img+" "+string(b)+" "+src+">"+dst)
	return nil
}

func TestRuntimeProviderList(t *testing.T) {
	p := RuntimeProvider{&fakeRT{}}
	got, err := p.List()
	if err != nil || len(got) != 2 || got[0] != (Sandbox{"a", "running"}) || got[1] != (Sandbox{"b", "stopped"}) {
		t.Fatalf("List = %v, %v", got, err)
	}
}

func TestRuntimeProviderCreateWritesPolicy(t *testing.T) {
	f := &fakeRT{}
	p := RuntimeProvider{f}
	err := p.Create(SandboxSpec{Name: "x", Image: "img", Policy: []byte("pol"), Mounts: []Mount{{"/s", "/d"}}})
	if err != nil || f.calls[0] != "create x img pol /s>/d" {
		t.Fatalf("Create: %v %v", err, f.calls)
	}
	if err := p.Create(SandboxSpec{Mounts: []Mount{{"a", "b"}, {"c", "d"}}}); err == nil {
		t.Fatal("two mounts must fail")
	}
}

func TestRuntimeProviderSetEgress(t *testing.T) {
	f := &fakeRT{}
	p := RuntimeProvider{f}
	if err := p.SetEgress("x", "zen", nil); err != nil {
		t.Fatal(err)
	}
	if err := p.SetEgress("x", "zen", []Egress{{Host: "h", Binary: "/bin/o", Write: true}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetEgress("x", "zen", []Egress{{Host: "h", Binary: "/bin/o", Paths: []string{"/a"}}}); err == nil {
		t.Fatal("paths must be refused, not widened")
	}
	want := []string{"setrule x zen", "egress x zen /bin/o read-write h"}
	for i, w := range want {
		if f.calls[i] != w {
			t.Fatalf("call %d = %q, want %q", i, f.calls[i], w)
		}
	}
}
