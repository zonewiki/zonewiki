package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
)

// An undo in a space's store names what it undoes in its commit message
// by the hash alone, as a person is shown it: never the store (a commit
// names no other repository), one change or several.
func TestVersionsPrintedUndoMessageNamesNoStore(t *testing.T) {
	a, b := storage.Version(strings.Repeat("3f2a9c1d", 5)), storage.Version(strings.Repeat("ab", 32))
	one := &UndoPlan{Commits: []undoCommit{{Sha: storage.VersionAt{Store: "dev", ID: a}, subject: "Edit b"}}}
	if got, want := one.Message(), commitwords.ChangeUndone.Say(string(a[:7]), "Edit b"); got != want {
		t.Errorf("one change: %q; want %q", got, want)
	}
	two := &UndoPlan{Commits: []undoCommit{{Sha: storage.VersionAt{Store: "~/alice/home", ID: a}}, {Sha: storage.VersionAt{Store: "~/alice/home", ID: b}}}}
	if got, want := two.Message(), commitwords.ChangesUndone.Say("2", string(a[:7])+" "+string(b[:7])); got != want {
		t.Errorf("two changes: %q; want %q", got, want)
	}
	for _, m := range []string{one.Message(), two.Message()} {
		if strings.Contains(m, "@") || strings.Contains(m, "dev") || strings.Contains(m, "alice") {
			t.Errorf("an undo's message names a store: %q", m)
		}
	}
	// Across stores, each part names the changes of its store; a part
	// with none (task files alone) names them all.
	both := &UndoPlan{Commits: []undoCommit{{Sha: storage.VersionAt{Store: "dev", ID: a}, subject: "Edit b"}, {Sha: storage.VersionAt{Store: "main", ID: b}, subject: "Edit a"}}}
	for key, want := range map[storage.StoreKey]string{"dev": commitwords.ChangeUndone.Say(string(a[:7]), "Edit b"),
		"main": commitwords.ChangeUndone.Say(string(b[:7]), "Edit a"), "ops": both.Message()} {
		if got := both.MessageIn(key); got != want {
			t.Errorf("the part in %s: %q; want %q", key, got, want)
		}
	}
}
