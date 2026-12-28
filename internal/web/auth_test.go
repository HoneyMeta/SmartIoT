package web

import "testing"

func TestAllowed(t *testing.T) {
	for _, x := range []struct {
		list, ip string
		want     bool
	}{
		{"203.0.113.10, 10.0.0.0/8", "10.2.3.4", true}, {"203.0.113.10, 10.0.0.0/8", "203.0.113.10", true}, {"203.0.113.10，10.0.0.0/8", "203.0.113.1", false},
		{"10.0.0.1", "::ffff:10.0.0.1", true}, {"10.0.0.1", "10.0.0.11", false}, {"2001:db8::/32", "2001:db8::5", true}, {"nonsense", "10.0.0.1", false}, {"10.0.0.0/8", "", false},
	} {
		if got := allowed(x.list, x.ip); got != x.want {
			t.Errorf("allowed(%q, %q) = %v", x.list, x.ip, got)
		}
	}
}
