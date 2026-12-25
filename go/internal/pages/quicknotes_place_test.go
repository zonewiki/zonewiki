package pages

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// A note is kept in its user's own folder, and only they have it: an
// asker with no private folder (Zonewiki itself, a visitor) makes none
// anywhere and lists none, not the top level's dated pages nor a user's.
func TestANoteIsOnlyEverInItsUsersFolder(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, false, map[string]string{"main/2026-01-01_10-00-00_old.md": "# Old\n"})
	ph := sharedtest.HoldPages(t, cn)
	dana := access.AsUser("dana")
	mine, err := cn.CreateQuicknote(ph, dana, "idea", nil, "")
	if err != nil || mine != layouttest.Own("dana", filepath.Base(mine)) {
		t.Fatalf("dana's note: %q %v", mine, err)
	}
	want := refusal.Refuse(access.MsgNoPrivate).Error()
	for _, nameless := range []access.Asker{{}, access.AsUser(store.Visitor)} {
		slug, err := cn.CreateQuicknote(ph, nameless, "stray", nil, "")
		if _, ok := refusal.RefusalOf(err); !ok || err.Error() != want || slug != "" {
			t.Errorf("%q: %q %v, want the refusal for no private folder", nameless.Name, slug, err)
		}
		if got := cn.ListQuicknote(&shared.Req{User: nameless}); len(got) != 0 {
			t.Errorf("%q lists notes: %v", nameless.Name, got)
		}
	}
	for _, dir := range []string{"", "main"} { // the wiki's top and the main space's
		entries, _ := os.ReadDir(filepath.Join(cn.Cfg.Data, dir))
		if len(entries) == 0 {
			t.Fatalf("the folder %q unread", dir)
		}
		for _, e := range entries {
			if e.Name() != "2026-01-01_10-00-00_old.md" && filepath.Ext(e.Name()) == ".md" && e.Name() != "diary.md" {
				t.Errorf("a note in %q: %s", dir, e.Name())
			}
		}
	}
	got := cn.ListQuicknote(&shared.Req{User: dana})
	if len(got) != 1 || got[0].Slug != mine {
		t.Errorf("dana's Notes: %v, want only %s", got, mine)
	}
}

func TestQuicknoteNotesInPrivateFolders(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	note := layouttest.Own("alice", "2026-10-27_12-00-00_idea")
	if cn.Access.IsQuicknote("main/2026-10-27_12-00-00_idea") {
		t.Error("not named yet: a top-level dated page is no note")
	}
	accesstest.Users(t, cn.Access, "alice")
	if !cn.Access.IsQuicknote(note) || cn.Access.IsQuicknote("main/2026-10-27_12-00-00_idea") || cn.Access.IsQuicknote(layouttest.Own("carol", "2026-10-27_12-00-00_idea")) ||
		cn.Access.IsQuicknote(layouttest.Own("alice", "x/2026-10-27_12-00-00_idea")) || cn.Access.IsQuicknote("main/notes/2026-10-27_12-00-00_idea") {
		t.Error("with users: at the top of a user's folder")
	}
	if cn.NoteDate(note) != "2026-10-27" || cn.Access.PrivateFolder(access.AsUser("alice")) != layouttest.Own("alice") || cn.Access.PrivateFolder(access.Asker{}) != "" {
		t.Error("NoteDate, PrivateFolder")
	}
}

// An append's section takes no anchor a heading has: a heading outside
// code counts, its own code too, by anchor; one inside a fence doesn't.
func TestHasSectionGoesByAnchorOutsideCode(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text, heading string
		want          bool
	}{
		{"# Beans\n", "Beans", true},
		{"## beans ##\n", "Beans", true},
		{"# `go` run\n", "`go` run", true},
		{"```\n# Beans\n```\n", "Beans", false},
		{"Beans\n", "Beans", false},
		{"# Beans\n", "Peas", false},
	} {
		if got := hasSection(c.text, c.heading); got != c.want {
			t.Errorf("hasSection(%q, %q) = %v", c.text, c.heading, got)
		}
	}
}
