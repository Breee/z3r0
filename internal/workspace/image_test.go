package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckImage(t *testing.T) {
	cases := []struct {
		img string
		ok  bool
	}{
		{"", true},
		{"localhost/z3r0-dev:latest", true},
		{"ghcr.io/x/y@sha256:abc", true},
		{"two images", false},
		{"tab\tinside", false},
	}
	for _, tc := range cases {
		err := checkImage(tc.img)
		if (err == nil) != tc.ok {
			t.Errorf("checkImage(%q) err=%v, want ok=%v", tc.img, err, tc.ok)
		}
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
