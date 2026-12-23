package pagefiles

import "testing"

func TestHasAnyPrefix(t *testing.T) {
	if !HasAnyPrefix("https://a", "http://", "https://") {
		t.Error("the second prefix isn't found")
	}
	if HasAnyPrefix("a/#b", "/", "#") {
		t.Error("a prefix is found inside the text")
	}
	if HasAnyPrefix("a") {
		t.Error("a prefix is found where none is asked for")
	}
}
