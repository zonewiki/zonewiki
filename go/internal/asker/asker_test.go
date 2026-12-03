package asker

import "testing"

// A limit's names are names, each whole: one holding a blank is no two
// spaces, and gives neither.
func TestALimitsNamesAreEachWhole(t *testing.T) {
	a := User("alice").WithSpaces([]string{"dev main", "ops"})
	for _, name := range []string{"dev", "main"} {
		if a.HasSpace(name) {
			t.Errorf("given %q, it has %s", "dev main", name)
		}
	}
	if !a.HasSpace("ops") {
		t.Error("given ops, it hasn't it")
	}
	if none := User("alice").WithSpaces(nil); none.HasSpace("main") || !none.Narrowed() {
		t.Errorf("given no space: %+v", none)
	}
}
