package access

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
)

// oldSlugTable: the redirect table as the format writes it, for dev and
// alice's two spaces.
const oldSlugTable = "\tmain\nspaces/dev\tdev\nspaces/~/alice\t~/alice/home\nspaces/~/alice/diary\t~/alice/diary\nspaces\t\n"

// oldSlugAccess: a wiki the format moved: alice in dev, with a home and a
// private space; bob and dana, an admin, in the main space alone.
func oldSlugAccess(t *testing.T) *Access {
	t.Helper()
	ac := testAccess(t, map[string]string{"main/garden/beds": "# Beds\n"})
	configAccessTake(t, ac, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("dana", "role = admin\n"))
	putTestFile(t, ac, "dev/plan.md", "# Plan\n")
	putTestFile(t, ac, "dev/sub/deep/x.md", "# X\n")
	putTestFile(t, ac, "~/alice/home/a.md", "# A\n")
	putTestFile(t, ac, "~/alice/diary/day.md", "# Day\n")
	writeSpace(t, ac, "~alice/diary", "title = Diary\n")
	writeSpace(t, ac, "dev", "members = alice:writes\n")
	oldSlugTake(t, ac)
	return ac
}

// oldSlugTake: the folder of ac taken again with oldSlugTable in it.
func oldSlugTake(t *testing.T, ac *Access) {
	t.Helper()
	err := os.WriteFile(ac.StatePath("redirects"), []byte(oldSlugTable), 0o600)
	s := ac.Settings()
	err = errors.Join(err, ac.TakeFolder(ac.Cfg))
	if _, scan := ac.StartStores(s); err != nil || scan != nil {
		t.Fatal(err, scan)
	}
}

// oldSlugShown: a hidden that hides nothing.
func oldSlugShown(string) bool { return false }

// An old address of each kind leads to the page, and a folder's to the
// folder, for who sees the place and only where one is there.
func TestOldSlugLeadsToAPageSeenAndThere(t *testing.T) {
	ac, alice := oldSlugAccess(t), AsUser("alice")
	for old, want := range map[string]string{
		"garden/beds": "main/garden/beds", "spaces/dev/plan": "dev/plan", "spaces/Dev/plan": "dev/plan",
		"spaces/~/alice/a": "~/alice/home/a", "spaces/~/alice/diary/day": "~/alice/diary/day",
		"garden/none": "", "garden": "", "spaces/dev/none": "", "spaces/dev/sub": "", "spaces/dev": "", "spaces/gone/plan": "",
		"spaces/dev/_tasks/x": "", "spaces/dev/../../plan": "", "": "", "/garden/beds": "",
	} {
		if to, ok := ac.OldSlug(alice, old, oldSlugShown); to != want || ok != (want != "") {
			t.Errorf("the page %q leads to %q (%v), not %q", old, to, ok, want)
		}
	}
	for old, want := range map[string]string{
		"garden": "main/garden", "spaces/dev": "dev", "spaces/dev/sub": "dev/sub", "spaces/~/alice": "~/alice/home",
		"spaces/~/alice/diary": "~/alice/diary",
		"none":                 "", "spaces/dev/plan": "", "spaces/dev/Sub": "", "spaces": "", "spaces/~": "", "spaces/gone": "", "": "",
	} {
		if to, ok := ac.OldFolder(alice, old, oldSlugShown); to != want || ok != (want != "") {
			t.Errorf("the folder %q leads to %q (%v), not %q", old, to, ok, want)
		}
	}
}

// Who doesn't see the place is told nothing, an admin and a visitor too,
// nor a connection not given it; a page the request hides is no page, nor
// a folder of such alone; and a space closed is no one's.
func TestOldSlugLeadsNoOneToWhatTheyDontSee(t *testing.T) {
	ac := oldSlugAccess(t)
	noPrivate, mainAlone := AsUser("alice"), AsUser("alice").WithSpaces([]string{"main"})
	noPrivate.NoPrivate, mainAlone.NoPrivate = true, true
	no := func(who string, user Asker, hidden func(string) bool, page, folder string) {
		t.Helper()
		if to, ok := ac.OldSlug(user, page, hidden); ok || to != "" {
			t.Errorf("%s: %s leads to %q", who, page, to)
		}
		if to, ok := ac.OldFolder(user, folder, hidden); ok || to != "" {
			t.Errorf("%s: the folder %s leads to %q", who, folder, to)
		}
	}
	for who, user := range map[string]Asker{"bob": AsUser("bob"), "an admin": AsUser("dana"), "a visitor": AsUser("visitor"),
		"given main alone": mainAlone} {
		no(who, user, oldSlugShown, "spaces/dev/plan", "spaces/dev")
		no(who, user, oldSlugShown, "spaces/~/alice/a", "spaces/~/alice")
		no(who, user, oldSlugShown, "spaces/~/alice/diary/day", "spaces/~/alice/diary")
	}
	no("not given what is private", noPrivate, oldSlugShown, "spaces/~/alice/a", "spaces/~/alice")
	no("hidden", AsUser("alice"), func(slug string) bool { return strings.HasPrefix(slug, "dev/") }, "spaces/dev/plan", "spaces/dev")
	writeSpace(t, ac, "dev", "members = alice:writes\nended = yes\n")
	no("closed", AsUser("alice"), oldSlugShown, "spaces/dev/plan", "spaces/dev")
}

// A place that can't be read leads nowhere, and the log says so where the
// asker sees it; for who doesn't, nothing is asked and nothing said.
func TestOldSlugLeadsNowhereWhereThePlaceCantBeRead(t *testing.T) {
	accessOnDiskOnly(t, "a folder's mode")
	ac := oldSlugAccess(t)
	modetest.Unreadable(t, filepath.Join(ac.Cfg.Data, "dev", "sub"))
	for user, logged := range map[string]bool{"alice": true, "bob": false} {
		said := stderrOf(t, func() {
			if to, ok := ac.OldSlug(AsUser(user), "spaces/dev/sub/x", oldSlugShown); ok {
				t.Errorf("%s: the page leads to %q", user, to)
			}
			if to, ok := ac.OldFolder(AsUser(user), "spaces/dev/sub/deep", oldSlugShown); ok {
				t.Errorf("%s: the folder leads to %q", user, to)
			}
		})
		if n := strings.Count(said, "leads nowhere"); n != map[bool]int{true: 2}[logged] {
			t.Errorf("%s: the log says %q", user, said)
		}
	}
}
