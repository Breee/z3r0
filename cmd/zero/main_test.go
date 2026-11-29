package main

import (
	"errors"
	"testing"
)

func TestScreenAsRoot(t *testing.T) {
	if !screenAsRoot(0) {
		t.Error("root is allowed to run a screen")
	}
	if screenAsRoot(1000) {
		t.Error("a login user may not run a screen")
	}
}

func TestScreenArgs(t *testing.T) {
	args, err := screenArgs("/bin/zero", true,
		func(bool) ([]string, error) { return nil, nil },
		func(string) ([]string, error) { return nil, nil })
	if err != nil || args != nil {
		t.Errorf("no pick should leave without command: %v, %v", args, err)
	}

	args, err = screenArgs("/bin/zero", true,
		func(bool) ([]string, error) { return []string{"up"}, nil },
		func(string) ([]string, error) { t.Error("home ran after the tutorial answered"); return nil, nil })
	if err != nil || args == nil || args[0] != "up" {
		t.Errorf("tutorial answer was dropped: %v, %v", args, err)
	}

	args, err = screenArgs("/bin/zero", false,
		func(bool) ([]string, error) { t.Error("tutorial was offered"); return nil, nil },
		func(exe string) ([]string, error) { return []string{exe, "opencode"}, nil })
	if err != nil || len(args) != 2 || args[0] != "/bin/zero" {
		t.Errorf("home answer was dropped: %v, %v", args, err)
	}

	want := errors.New("no screen")
	args, err = screenArgs("/bin/zero", false, nil,
		func(string) ([]string, error) { return nil, want })
	if !errors.Is(err, want) || args != nil {
		t.Errorf("screen error was dropped: %v, %v", args, err)
	}
}
