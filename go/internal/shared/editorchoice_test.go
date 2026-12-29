package shared

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// A watch file holding only the editor chosen, or only pins, is kept, not
// deleted as empty; a copy of the watches keeps the choice.
func TestTheEditorChoiceAloneKeepsTheWatchFile(t *testing.T) {
	t.Parallel()
	if (Watched{Editor: people.EditorVisual}).Empty() {
		t.Error("a file with only the editor reads as empty")
	}
	if (Watched{Pins: []string{"dev"}}).Empty() {
		t.Error("a file with only pins reads as empty")
	}
	if got := (Watched{Editor: people.EditorVisual}).clone(); got.Editor != people.EditorVisual {
		t.Errorf("clone: %+v", got)
	}
	cn, _ := watchFileContent(t)
	if !cn.ChangeWatches("alice", func(w *Watched) bool { w.Editor = people.EditorVisual; return true }) {
		t.Fatal("not changed")
	}
	if raw, err := os.ReadFile(cn.WatchPath("alice")); err != nil || !strings.Contains(string(raw), `"editor": "visual"`) {
		t.Errorf("file: %s, %v", raw, err)
	}
}

// EditorOf: the user's own choice, else the wiki's default, else
// markdown; a value that is no editor is none; a visitor, or no one, gets
// the default whatever a file of their name says, and no pins (PinsOf).
func TestEditorOfTakesTheOwnChoiceThenTheDefault(t *testing.T) {
	t.Parallel()
	cn, _ := watchFileContent(t)
	choose := func(user, editor string) {
		t.Helper()
		if !cn.ChangeWatches(user, func(w *Watched) bool { w.Editor = editor; return true }) {
			t.Fatal("not changed")
		}
	}
	plain, visual := &people.Settings{}, &people.Settings{Editor: people.EditorVisual}
	alice := access.AsUser("alice")
	for _, c := range []struct {
		own  string
		s    *people.Settings
		want string
	}{
		{"", plain, people.EditorMarkdown}, {"", visual, people.EditorVisual},
		{people.EditorMarkdown, visual, people.EditorMarkdown}, {people.EditorVisual, plain, people.EditorVisual},
		{"wysiwyg", visual, people.EditorVisual}, {"wysiwyg", plain, people.EditorMarkdown},
	} {
		choose("alice", c.own)
		if got := cn.EditorOf(alice, c.s); got != c.want {
			t.Errorf("own %q, default %q: %q, want %q", c.own, c.s.Editor, got, c.want)
		}
	}
	choose(store.Visitor, people.EditorVisual)
	for _, user := range []string{"alice", store.Visitor} {
		if !cn.ChangeWatches(user, func(w *Watched) bool { w.Pins = []string{"dev"}; return true }) {
			t.Fatal("not changed")
		}
	}
	if got := cn.PinsOf(alice); len(got) != 1 || got[0] != "dev" {
		t.Errorf("alice's pins: %q, want dev", got)
	}
	for _, who := range []access.Asker{access.AsUser(store.Visitor), {}} {
		if got := cn.EditorOf(who, plain); got != people.EditorMarkdown {
			t.Errorf("%q: %q, want the default", who.Name, got)
		}
		if got := cn.PinsOf(who); len(got) != 0 {
			t.Errorf("%q has the pins %q, want none", who.Name, got)
		}
	}
}
