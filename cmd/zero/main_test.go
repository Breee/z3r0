package main

import "testing"

func TestScreenAsRoot(t *testing.T) {
	if !screenAsRoot(0) {
		t.Error("root is allowed to run a screen")
	}
	if screenAsRoot(1000) {
		t.Error("a login user may not run a screen")
	}
}
