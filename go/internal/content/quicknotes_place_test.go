package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// A note is kept in its user's own folder, and only they have it: an
// asker with no private folder (Zonewiki itself, a visitor) makes none
// anywhere and lists none, not the top level's dated pages nor a user's.
func TestANoteIsOnlyEverInItsUsersFolder(t *testing.T) {
	t.Parallel()
	cn := pullsWiki(t, false, map[string]string{"2026-01-01_10-00-00_old.md": "# Old\n"})
	dana := access.AsUser("dana")
	mine, err := cn.CreateQuicknote(dana, "idea", nil, "")
	if err != nil || mine != "spaces/~/dana/"+filepath.Base(mine) {
		t.Fatalf("dana's note: %q %v", mine, err)
	}
	want := refusal.Refuse(access.MsgNoPrivate).Error()
	for _, nameless := range []access.Asker{{}, access.AsUser(store.Visitor)} {
		slug, err := cn.CreateQuicknote(nameless, "stray", nil, "")
		if _, ok := refusal.RefusalOf(err); !ok || err.Error() != want || slug != "" {
			t.Errorf("%q: %q %v, want the refusal for no private folder", nameless.Name, slug, err)
		}
		if got := cn.ListQuicknote(&shared.Req{User: nameless}); len(got) != 0 {
			t.Errorf("%q lists notes: %v", nameless.Name, got)
		}
	}
	if entries, _ := os.ReadDir(cn.Cfg.Data); len(entries) == 0 {
		t.Fatal("the wiki's folder unread")
	} else {
		for _, e := range entries {
			if e.Name() != "2026-01-01_10-00-00_old.md" && filepath.Ext(e.Name()) == ".md" && e.Name() != "diary.md" {
				t.Errorf("a note at the top level: %s", e.Name())
			}
		}
	}
	got := cn.ListQuicknote(&shared.Req{User: dana})
	if len(got) != 1 || got[0].Slug != mine {
		t.Errorf("dana's Notes: %v, want only %s", got, mine)
	}
}
