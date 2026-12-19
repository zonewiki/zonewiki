package mcp

import (
	"testing"
	"zonewiki/internal/wiki"
)

// A history line names who wrote a version: its author and co-writers
// ("by alice and bob"), the assistant after the author, the source last;
// co-writers of Zonewiki's own commit alone.
func TestByAuthorNamesTheCoWriters(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		author string
		m      wiki.CommitMark
		want   string
	}{
		{"alice", wiki.CommitMark{}, " (by alice)"},
		{"alice", wiki.CommitMark{With: []string{"bob"}}, " (by alice and bob)"},
		{"alice", wiki.CommitMark{With: []string{"bob", "carol"}}, " (by alice, bob and carol)"},
		{"alice", wiki.CommitMark{Assistant: "Claude", With: []string{"bob"}}, " (by alice through Claude and bob)"},
		{"alice", wiki.CommitMark{Assistant: "Claude", With: []string{"alice", "bob"}}, " (by alice through Claude and bob)"},
		{"", wiki.CommitMark{With: []string{"bob"}}, " (by bob)"},
		{"", wiki.CommitMark{}, ""},
		{"", wiki.CommitMark{Assistant: "Claude"}, " (through Claude)"},
	} {
		if got := byAuthor(c.author, c.m); got != c.want {
			t.Errorf("byAuthor(%q, %+v) = %q, want %q", c.author, c.m, got, c.want)
		}
	}
}
