package workspace

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCheckImage(t *testing.T) {
	cases := []struct {
		name string
		w    Workspace
		ok   bool
	}{
		{"none", Workspace{}, true},
		{"reference", Workspace{Image: "localhost/z3r0-dev:latest"}, true},
		{"digest", Workspace{Image: "ghcr.io/x/y@sha256:abc"}, true},
		{"spaces", Workspace{Image: "two images"}, false},
		{"tab", Workspace{Image: "tab\tinside"}, false},
		{"build only", Workspace{Build: &Build{Context: "."}}, true},
		{"both keys", Workspace{Image: "node", Build: &Build{Context: "."}}, false},
		{"build without context", Workspace{Build: &Build{}}, false},
	}
	for _, tc := range cases {
		err := checkImage("api", &tc.w)
		if (err == nil) != tc.ok {
			t.Errorf("%s: checkImage err=%v, want ok=%v", tc.name, err, tc.ok)
		}
		if err != nil && !strings.Contains(err.Error(), "workspace api") {
			t.Errorf("%s: error does not name the workspace: %v", tc.name, err)
		}
	}
}

// TestLoadBuildKey: build: is a short form (context) or a long form; both keys set is refused naming the workspace.
func TestLoadBuildKey(t *testing.T) {
	cases := []struct {
		name, yaml string
		want       Build
		wantErr    string
	}{
		{name: "short", yaml: "workspaces:\n  api:\n    directories: [/src/api]\n    build: .\n", want: Build{Context: "."}},
		{name: "long", yaml: "workspaces:\n  api:\n    directories: [/src/api]\n    build: { context: ., dockerfile: docker/Dockerfile, args: { GO_VERSION: \"1.24\" }, target: dev }\n",
			want: Build{Context: ".", Dockerfile: "docker/Dockerfile", Args: map[string]string{"GO_VERSION": "1.24"}, Target: "dev"}},
		{name: "both keys", yaml: "workspaces:\n  api:\n    directories: [/src/api]\n    image: node\n    build: .\n", wantErr: "workspace api: image and build are exclusive"},
		{name: "empty scalar", yaml: "workspaces:\n  api:\n    directories: [/src/api]\n    build: \"\"\n", wantErr: "build needs a context"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", home)
			dir := filepath.Join(home, "zero")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			c, err := Load()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			got := c.Workspaces["api"].Build
			if got == nil || !reflect.DeepEqual(*got, tc.want) {
				t.Errorf("Build = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestSetBuildApproved: the hash lands in config.yaml, or in the workspace's own file.
func TestSetBuildApproved(t *testing.T) {
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	dir := filepath.Join(home, "zero")
	if err := os.MkdirAll(filepath.Join(dir, "workspaces.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("workspaces:\n  api:\n    directories: [/src/api]\n    build: .\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "workspaces.d", "web.yaml"), []byte("directories: [/src/web]\nbuild: .\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetBuildApproved("api", "abc"); err != nil {
		t.Fatal(err)
	}
	if err := c.SetBuildApproved("web", "def"); err != nil {
		t.Fatal(err)
	}
	c2, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := c2.Workspaces["api"].BuildApproved; got != "abc" {
		t.Errorf("api build_approved = %q, want abc", got)
	}
	if got := c2.Workspaces["web"].BuildApproved; got != "def" {
		t.Errorf("web build_approved = %q, want def", got)
	}
}

// TestLoadImageKey: image: is read from config.yaml and from workspaces.d, and a bad value is refused naming the workspace.
func TestLoadImageKey(t *testing.T) {
	cases := []struct {
		name, yaml, dropin, wantImg, wantErr string
	}{
		{name: "inline", yaml: "workspaces:\n  api:\n    directories: [/src/api]\n    image: localhost/api:1\n", wantImg: "localhost/api:1"},
		{name: "absent is empty", yaml: "workspaces:\n  api:\n    directories: [/src/api]\n", wantImg: ""},
		{name: "bad inline", yaml: "workspaces:\n  api:\n    directories: [/src/api]\n    image: \"a b\"\n", wantErr: "workspace api: image"},
		{name: "dropin", yaml: "workspaces: {}\n", dropin: "directories: [/src/web]\nimage: localhost/web:2\n", wantImg: "localhost/web:2"},
		{name: "bad dropin", yaml: "workspaces: {}\n", dropin: "directories: [/src/web]\nimage: \"a b\"\n", wantErr: "web.yaml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", home)
			dir := filepath.Join(home, "zero")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(tc.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.dropin != "" {
				d := filepath.Join(dir, "workspaces.d")
				if err := os.MkdirAll(d, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(d, "web.yaml"), []byte(tc.dropin), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			c, err := Load()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			name := "api"
			if tc.dropin != "" {
				name = "web"
			}
			if got := c.Workspaces[name].Image; got != tc.wantImg {
				t.Errorf("Image = %q, want %q", got, tc.wantImg)
			}
		})
	}
}
