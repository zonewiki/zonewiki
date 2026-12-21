package history

import "testing"

// A commit is told in Zonewiki's words where its files aren't known,
// whatever else is, and where one is hidden, but to who reads it as written.
func TestToldUnlessSeenWholeOrAsWritten(t *testing.T) {
	seen, hidden := []FileChange{{Path: "main/a.md", Kind: 'A'}}, []FileChange{{Path: "main/.gitignore", Kind: 'A'}}
	for _, c := range []struct {
		split CommitSplit
		want  bool
	}{
		{CommitSplit{}, false},
		{CommitSplit{Seen: seen}, false},
		{CommitSplit{Seen: seen, Hidden: hidden}, true},
		{CommitSplit{Seen: seen, Hidden: hidden, AsWritten: true}, false},
		{CommitSplit{Seen: seen, AsWritten: true}, false},
		{CommitSplit{Unknown: true}, true},
		{CommitSplit{Unknown: true, AsWritten: true}, true},
		{CommitSplit{Seen: seen, Hidden: hidden, Unknown: true, AsWritten: true}, true},
	} {
		if got := c.split.Told(); got != c.want {
			t.Errorf("%+v told: %v, want %v", c.split, got, c.want)
		}
		if got := c.split.AsksRenames(); got != (c.want && c.split.Seen != nil) {
			t.Errorf("%+v asks renames: %v", c.split, got)
		}
	}
}
