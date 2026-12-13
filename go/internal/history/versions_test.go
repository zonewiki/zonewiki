package history

import "testing"

// A version is found in a page's log by its whole id, or a git commit's
// by the start of it; a store's id that isn't a git commit's (the SQLite
// store's decimal ones) only whole, so 1 is never taken for 12.
func TestVersionIndexTakesOnlyAGitIDsStart(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	entries := []GitEntry{{Sha: "12"}, {Sha: sha}, {Sha: "1"}}
	for v, want := range map[string]int{"1": 2, "12": 0, "2": -1, "0123456": 1, sha: 1, "": -1, "123": -1} {
		if got := VersionIndex(entries, v); got != want {
			t.Errorf("VersionIndex(%q) = %d, want %d", v, got, want)
		}
	}
}
