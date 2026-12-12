package storage

import (
	"errors"
	"testing"
)

// A version is shown short only where it is a git commit's whole id
// (SHA-1 or SHA-256); any other as it is.
func TestShortVersionCutsOnlyACommitsWholeID(t *testing.T) {
	t.Parallel()
	sha1, sha256 := "0123456789abcdef0123456789abcdef01234567", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for v, want := range map[Version]string{
		Version(sha1): "0123456", Version(sha256): "0123456", "42": "42", "": "",
		"0123456789ABCDEF0123456789ABCDEF01234567": "0123456789ABCDEF0123456789ABCDEF01234567",
		Version(sha1[:39] + "g"):                   sha1[:39] + "g",
	} {
		if got := ShortVersion(v); got != want {
			t.Errorf("ShortVersion(%q) = %q, want %q", v, got, want)
		}
	}
}

// HistoryOf finds a History only where the store keeps one; ErrNoVersion
// is no "not there".
func TestHistoryOfFindsOnlyAHistory(t *testing.T) {
	t.Parallel()
	if _, ok := HistoryOf(struct{}{}); ok {
		t.Error("HistoryOf found a History in a struct without one")
	}
	var h History
	if _, ok := HistoryOf(h); ok {
		t.Error("HistoryOf found a History in nil")
	}
	if errors.Is(ErrNoVersion, ErrNotExist) {
		t.Error("ErrNoVersion reads as ErrNotExist")
	}
}

// A folded scope covers a rel in any ASCII case, its parts and what they
// leave out alike; the scope it was made from is unchanged.
func TestAFoldedScopeCoversInAnyCase(t *testing.T) {
	t.Parallel()
	s := Under("Notes").And(In("Top")).But("Notes/Old")
	f := s.Folded()
	for rel, want := range map[string]bool{"notes/a.md": true, "NOTES/a.md": true, "top/b.md": true, "notes/old/c.md": false, "NOTES/OLD/c.md": false, "other/a.md": false, "Notes/Ä.md": true} {
		if got := f.Covers(FoldRel(rel)); got != want {
			t.Errorf("Folded covers %q: %v, want %v", rel, got, want)
		}
	}
	if s.Covers("notes/a.md") || !s.Covers("Notes/a.md") || s.Covers("Notes/Old/c.md") {
		t.Error("Folded changed the scope it was made from")
	}
	if FoldRel("ÄB/c") != "Äb/c" {
		t.Errorf("FoldRel folds more than ASCII: %q", FoldRel("ÄB/c"))
	}
}
