package pages

import (
	"context"
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// A failed read of the history is an error, never no deleted page, and keeps nothing:
// the next look reads what was new since the last good one, a deletion
// made while git failed too.
func TestDeletedPagesListNoneWhileTheHistoryFails(t *testing.T) {
	storeOnDiskOnly(t, "git failing")
	cn := lastCommitsWiki(t)
	deletedB6Gone(t, cn, "main/one.md", "# One\n")
	if got := deletedB6Slugs(cn); !reflect.DeepEqual(got, []string{"main/one"}) {
		t.Fatalf("first look: %q", got)
	}
	deletedB6Gone(t, cn, "main/two.md", "# Two\n")
	for _, fails := range []string{"--diff-filter=DR", "HEAD^{commit}"} {
		t.Run(fails, func(t *testing.T) {
			plaintest.FailingGit(t, fails)
			if got, err := cn.ListDeletedPages(must(cn.EveryPart()), nil); err == nil || len(got) != 0 {
				t.Errorf("listed while git fails: %v, no error", got)
			}
		})
	}
	if got := deletedB6Slugs(cn); !reflect.DeepEqual(got, []string{"main/two", "main/one"}) {
		t.Errorf("once git answers again: %q", got)
	}
}

// A deleted page's last version is refused where the history can't say
// whether the deleting commit took it away (a failed ls-tree is no
// "absent"), what that commit is, or which version was the page's last.
func TestADeletedVersionTheHistoryCantReadIsRefused(t *testing.T) {
	storeOnDiskOnly(t, "git log failing")
	cn := lastCommitsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	gone := deletedB6Gone(t, cn, "main/p.md", "# P\n\nlast\n")
	if _, text, ok := cn.DeletedVersion(alice, "main/p", gone); !ok || text != "# P\n\nlast\n" {
		t.Fatalf("before: %q %v", text, ok)
	}
	for _, fails := range []string{"ls-tree", "--no-walk", "--date-order"} {
		t.Run(fails, func(t *testing.T) {
			plaintest.FailingGit(t, fails)
			if version, text, ok := cn.DeletedVersion(alice, "main/p", gone); ok {
				t.Errorf("given %s: %q", version, text)
			}
			if _, err := cn.RestoreDeletedOp(ph, alice, "main/p", gone, ""); err == nil {
				t.Error("restored")
			}
		})
	}
	if _, _, _, ok := cn.LastDeletion(alice, "main/p"); !ok {
		t.Fatal("no last deletion")
	}
	t.Run("deleted walk", func(t *testing.T) {
		plaintest.FailingGit(t, "--diff-filter=DR")
		if sha, _, _, ok := cn.LastDeletion(alice, "main/p"); ok {
			t.Errorf("last deletion %s", sha)
		}
	})
}

// The deleted pages' last texts are read in the walk of the folders they
// lay directly in, the top one "" (owed 3: the store's RemovedTexts cut a
// folder's trailing "."; no page's folder has one); an upload's text is
// never read, and a failed read of the texts leaves each unread, never
// "none".
func TestDeletedPagesTextsAreThePagesAlone(t *testing.T) {
	deletedPagesTextsAreThePagesAlone(t, lastCommitsWiki(t), func(t *testing.T) { plaintest.FailingGit(t, "--batch") })
}

// TestDeletedPagesTextsAreThePagesAlone on SQLite.
func TestOnSQLiteDeletedPagesTextsAreThePagesAlone(t *testing.T) {
	cn, fail := x3FailingWiki(t, "", nil)
	deletedPagesTextsAreThePagesAlone(t, cn, func(t *testing.T) {
		*fail = "Deleted texts"
		t.Cleanup(func() { *fail = "" })
	})
}

// deletedPagesTextsAreThePagesAlone: cn's deleted texts read, and read
// again where textsFail makes the store fail to, for the test it is given.
func deletedPagesTextsAreThePagesAlone(t *testing.T, cn *Pages, textsFail func(*testing.T)) {
	deletedB6Gone(t, cn, "main/v1/p.md", "# Dotted\n")
	deletedB6Gone(t, cn, "main/top.md", "# Top\n")
	deletedB6Gone(t, cn, "main/v1/_assets/a.bin", "binary")
	h, _ := deletedB6History(cn, "main/top.md")
	read := func() map[string]string {
		_, rs, err := deletedRemovals(context.Background(), h, storage.Whole(), "")
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, rm := range rs {
			if got[rm.Rel] = rm.Text; rm.TextErr != nil {
				got[rm.Rel] = "unread: " + rm.TextErr.Error()
			}
		}
		return got
	}
	unread := "unread: " + errDeletedTextUnread.Error()
	want := map[string]string{"main/v1/p.md": "# Dotted\n", "main/top.md": "# Top\n", "main/v1/_assets/a.bin": unread}
	if got := read(); !reflect.DeepEqual(got, want) {
		t.Errorf("texts: %q", got)
	}
	t.Run("texts fail", func(t *testing.T) {
		textsFail(t)
		want := map[string]string{"main/v1/p.md": unread, "main/top.md": unread, "main/v1/_assets/a.bin": unread}
		if got := read(); !reflect.DeepEqual(got, want) {
			t.Errorf("texts: %q", got)
		}
	})
}

// A deleted page of a space carol isn't in: she finds it in no Deleted
// Pages and no last deletion of it, though she writes the name, and reads
// no version of it; bob, in the space, does all three (web's
// TestADeletedPageOfASpaceCarolIsntInShowsHerNoTitle, at the door).
func TestADeletedPageOfAnotherSpaceIsListedToItsPeopleAlone(t *testing.T) {
	cn := moveHistoryContent(t)
	rel, slug := layouttest.Space("ops", "p.md"), layouttest.Space("ops", "p")
	deletedB6Gone(t, cn, rel, "# Hushed\n")
	gone, _, _, _ := cn.LastDeletion(access.AsUser("alice"), slug)
	for name, sees := range map[string]bool{"carol": false, "bob": true} {
		who := access.AsUser(name)
		if got := must(cn.DeletedPagesFor(&shared.Req{User: who})); (len(got) != 0) != sees {
			t.Errorf("%s is listed %+v", name, got)
		}
		if sha, _, _, ok := cn.LastDeletion(who, slug); ok != sees {
			t.Errorf("%s is given its deletion %q, %v", name, sha, ok)
		}
		if _, text, ok := cn.DeletedVersion(who, slug, gone); ok != sees {
			t.Errorf("%s reads %q, %v", name, text, ok)
		}
	}
}
