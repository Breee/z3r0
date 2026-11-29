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
