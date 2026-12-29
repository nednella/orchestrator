package agent

import "testing"

func TestOlder(t *testing.T) {
	for version, want := range map[string]bool{"1.5.25": true, "1.5.26": false, "1.5.26-beta": false, "1.6.4": false, "0.9.99": true, "2.0.0": false, "": false, "next": false} {
		if got := Older(version, [3]int{1, 5, 26}); got != want {
			t.Errorf("Older(%q) = %v", version, got)
		}
	}
}
