package history

import "testing"

// A commit is a user's own only with the name and address Zonewiki writes
// for them, exactly; an author not read is no one's.
func TestWrittenForTakesOnlyZonewikisAuthor(t *testing.T) {
	for _, c := range []struct {
		user, name, email string
		want              bool
	}{
		{"alice", "alice", "alice@zone", true},
		{"alice", "alice", AuthorEmail("alice"), true},
		{"alice", "alice", "other@x", false},
		{"alice", "alice", "alice@leaf", false},
		{"alice", "alice", "alice@zone ", false},
		{"alice", "alice", "Alice@zone", false},
		{"alice", "alice", "", false},
		{"alice", "", "alice@zone", false},
		{"alice", "", "", false},
		{"", "", "@zone", false},
		{"", "", "", false},
		{"al", "al", "alice@zone", false},
		{"alice", "al", "al@zone", false},
		{"al", "alice", "alice@zone", false},
		{"alice", "alice2", "alice2@zone", false},
		{"bob", "alice", "alice@zone", false},
	} {
		if got := WrittenFor(c.user, c.name, c.email); got != c.want {
			t.Errorf("WrittenFor(%q, %q, %q) = %v", c.user, c.name, c.email, got)
		}
	}
}
