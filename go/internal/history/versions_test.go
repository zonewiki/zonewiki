package history

import (
	"testing"

	"zonewiki/internal/storage"
)

// A version is found in a page's log by its whole id, or a git commit's
// by the start of it; a store's id that isn't a git commit's (the SQLite
// store's decimal ones) only whole, so 1 is never taken for 12.
func TestVersionIndexTakesOnlyAGitIDsStart(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	entries := []GitEntry{{Sha: storage.VersionAt{ID: "12"}}, {Sha: storage.VersionAt{ID: storage.Version(sha)}}, {Sha: storage.VersionAt{ID: "1"}}}
	for v, want := range map[string]int{"1": 2, "12": 0, "2": -1, "0123456": 1, sha: 1, "": -1, "123": -1} {
		if got := VersionIndex(entries, v); got != want {
			t.Errorf("VersionIndex(%q) = %d, want %d", v, got, want)
		}
	}
}

// ShortID shows an id carried as a string as a person sees it: a git
// commit's whole id its first 7, a SQLite store's number (or a prefix
// already cut) as it is.
func TestShortIDCutsOnlyAGitCommitsWholeID(t *testing.T) {
	sha := "0123456789abcdef0123456789abcdef01234567"
	for id, want := range map[string]string{sha: "0123456", "412": "412", sha[:12]: sha[:12], "": ""} {
		if got := ShortID(id); got != want {
			t.Errorf("ShortID(%q) = %q, want %q", id, got, want)
		}
	}
}

func TestTheVersionThatMadeThePageReadsCreated(t *testing.T) {
	for msg, want := range map[string]string{"Update notes/b": "Created", "Save notes/b": "Created", "Move a here": "Move a here"} {
		if got := VersionLabel(GitEntry{Msg: msg, Path: "notes/b.md", Created: true}, nil); got != want {
			t.Errorf("%q of a page it makes reads %q, want %q", msg, got, want)
		}
	}
	if got := VersionLabel(GitEntry{Msg: "Update notes/b", Path: "notes/b.md"}, nil); got != "Edited" {
		t.Errorf("a later edit reads %q", got)
	}
}
