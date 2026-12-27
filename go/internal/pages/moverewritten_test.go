package pages

// A move whose page's own text changes with it (its links re-pointed) is
// a move to the history of every store, so its row says so.

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// moveRewrittenSummary: a summary that names a page of main/secret/, which
// is not for sharing.
const moveRewrittenSummary = ": as main/secret/plan says"

// moveRewrittenPage: a page whose text its move changes: it links to
// itself, by its whole name.
func moveRewrittenPage(slug string) string {
	return "# A page\n\nSome text of it, long enough for git to find its move.\n\nMore of it.\n\n[[/" + slug + "]]\n"
}

// moveRewrittenMove: alice renames from to to, with the summary; the text
// did change.
func moveRewrittenMove(t *testing.T, cn *Pages, ph shared.PagesHeld, from, to string) {
	t.Helper()
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, from, to, moveRewrittenSummary, yesTo(cn, alice, from, to)); err != nil {
		t.Fatalf("%s to %s: %v", from, to, err)
	}
	if text := accesstest.Text(cn.Access, to+".md"); text == "" || text == moveRewrittenPage(from) {
		t.Fatalf("the move of %s left its text as it was: %q", from, text)
	}
}

// moveRewrittenRow: the newest row of slug's history as user reads it.
func moveRewrittenRow(t *testing.T, cn *Pages, user string, sharing bool, slug string) (history.GitEntry, string) {
	t.Helper()
	log := must(cn.PageLog(access.AsUser(user), sharing, filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")))
	if len(log) == 0 {
		return history.GitEntry{}, ""
	}
	return log[0], nosharePastSaid(log[0], log)
}

// A move within a space and one to another, sharing off and on: the
// rename is told, with its summary, in the words of
// one commit (a store that keeps both ends) or of a part of it; and the
// store itself says what moved, as Changes asks it.
func TestAMoveThatRewritesItsPageIsToldAsAMoveOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		cn := wiki(t, map[string]string{moveTopFrom + "/j": "# J\n", "main/one": moveRewrittenPage("main/one"), "main/open": moveRewrittenPage("main/open")})
		cn.Current.Store(noshareSwapTo(cn, []string{"main/secret/"}))
		ph := sharedtest.HoldPages(t, cn)
		for _, m := range [][2]string{{"main/one", "main/two"}, {"main/open", "dev/came"}} {
			moveRewrittenMove(t, cn, ph, m[0], m[1])
			whole := "Rename " + m[0] + " to " + m[1]
			want, summary := map[string]string{m[0]: whole, m[1]: whole}, moveRewrittenSummary
			if cn.storeOfFile(filepath.Join(cn.Cfg.Data, m[0]+".md")) != cn.storeOfFile(filepath.Join(cn.Cfg.Data, m[1]+".md")) {
				want = map[string]string{m[0]: "Moved to “" + m[1] + "”", m[1]: "Moved from “" + m[0] + "”"}
				summary = "" // a move across stores tells none
			} else {
				e, _ := moveRewrittenRow(t, cn, "alice", false, m[1])
				if got := cn.commitsRenames([]storage.VersionAt{e.Sha})[e.Sha]; got[m[0]+".md"] != m[1]+".md" {
					t.Errorf("the store says %s moved %v", whole, got)
				}
			}
			for slug, said := range want {
				for _, sharing := range []bool{false, true} {
					if e, _ := moveRewrittenRow(t, cn, "alice", sharing, slug); e.Msg != said+summary {
						t.Errorf("%s's history, sharing %v: %q, want %q", slug, sharing, e.Msg, said+summary)
					}
				}
			}
		}
		// Within its space the page's history goes on under its old name.
		if log := must(cn.PageLog(access.AsUser("alice"), false, filepath.Join(cn.Cfg.Data, "main", "two.md"))); len(log) != 2 {
			t.Errorf("main/two has %d versions, want the move and the page's making", len(log))
		}
	})
}

// The other end of such a move is named to no one who doesn't see it: one
// in a private space, or in a space its reader isn't in, at the end they
// see.
func TestAMoveThatRewritesItsPageNamesNoEndUnseenOnEveryStore(t *testing.T) {
	moveTopOnEveryStore(t, func(t *testing.T, wiki func(t *testing.T, pages map[string]string) *Pages) {
		froms := []string{"main/topriv", "~/alice/home/frompriv", "main/todev", "dev/fromdev"}
		pages := map[string]string{moveTopFrom + "/j": "# J\n"}
		for _, from := range froms {
			pages[from] = moveRewrittenPage(from)
		}
		cn := wiki(t, pages)
		ph := sharedtest.HoldPages(t, cn)
		for i, to := range []string{"~/alice/home/unseen2", "main/shown2", "dev/unseen3", "main/shown3"} {
			moveRewrittenMove(t, cn, ph, froms[i], to)
		}
		for _, c := range []struct {
			user, slug, never string
			sharing           bool
		}{
			{"bob", "main/topriv", "alice/home", false},
			{"bob", "main/topriv", "alice/home", true},
			{"bob", "main/shown2", "alice/home", false},
			{"bob", "main/shown2", "alice/home", true},
			{"bob", "main/todev", "dev/", false},
			{"bob", "main/todev", "dev/", true},
			{"bob", "main/shown3", "dev/", false},
			{"bob", "main/shown3", "dev/", true},
		} {
			_, said := moveRewrittenRow(t, cn, c.user, c.sharing, c.slug)
			if said == "" || strings.Contains(said, c.never) || strings.Contains(said, "unseen") {
				t.Errorf("%s reads %s's newest row, sharing %v: %q, naming %q", c.user, c.slug, c.sharing, said, c.never)
			}
		}
	})
}
