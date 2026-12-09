//go:build faultpoints

package atomicfile

import "testing"

// The fault point fails the nth write that comes to its step, and only it;
// a value it can't read is an error.
func TestFaultFromFailsTheNthAtItsStep(t *testing.T) {
	stop, err := faultFrom("sync:2:fail")
	if err != nil {
		t.Fatal(err)
	}
	got := []bool{stop("sync", "a") != nil, stop("write", "b") != nil, stop("sync", "c") != nil, stop("sync", "d") != nil}
	if want := []bool{false, false, true, false}; !equalBools(got, want) {
		t.Errorf("sync:2:fail failed %v, want %v", got, want)
	}
	for _, v := range []string{"sync", "sync:0:fail", "sync:x:kill", "sync:1:stop", "sync:1:fail:more"} {
		if _, err := faultFrom(v); err == nil {
			t.Errorf("ZONE_FAULT=%q: no error", v)
		}
	}
}

func equalBools(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
