package install

import "testing"

func TestUsableUser(t *testing.T) {
	cases := []struct {
		name, login string
		want        bool
	}{
		{"zero", "bree", true},
		{"_sandbox", "bree", true},
		{"zero-2", "bree", true},
		{"a", "bree", true},
		{"a234567890123456789012345678901b", "bree", true},
		{"root", "bree", false},
		{"bree", "bree", false},
		{"", "bree", false},
		{"Zero", "bree", false},
		{"2zero", "bree", false},
		{"zero user", "bree", false},
		{"zero;id", "bree", false},
		{"zero\n", "bree", false},
		{"a2345678901234567890123456789012b", "bree", false},
	}
	for _, c := range cases {
		if got := usableUser(c.name, c.login); got != c.want {
			t.Errorf("usableUser(%q, %q) = %v, want %v", c.name, c.login, got, c.want)
		}
	}
}

func TestValidLogin(t *testing.T) {
	for _, c := range []struct {
		name string
		want bool
	}{
		{"bree", true}, {"_svc", true}, {"zero-2", true}, {"host$", true},
		{"a234567890123456789012345678901b", true},
		{"", false}, {"root", false}, {"Root", false}, {"2zero", false},
		{"zero user", false}, {"zero;id", false}, {"zero\n", false},
		{"a2345678901234567890123456789012b", false}, {"../etc", false},
	} {
		if got := validLogin(c.name); got != c.want {
			t.Errorf("validLogin(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestUseScreen(t *testing.T) {
	for _, c := range []struct{ flags, plain, term, want bool }{
		{false, false, true, true},
		{true, false, true, false},
		{false, true, true, false},
		{false, false, false, false},
	} {
		if got := useScreen(c.flags, c.plain, c.term); got != c.want {
			t.Errorf("useScreen(%v, %v, %v) = %v", c.flags, c.plain, c.term, got)
		}
	}
}
