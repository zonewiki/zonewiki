package access

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store/storetest"
)

// guideBeforeAccess: a wiki whose main space is alice's alone, with bob
// outside it; the wiki's guide pulls in notes/loop, which can't be read (a
// link to itself), and what that pulled in can't be told. Main's page
// notes/style is there, and dev's x.
func guideBeforeAccess(t *testing.T) *Access {
	t.Helper()
	accessOnDiskOnly(t, "a pulled page that can't be read (a link to itself) only a disk has")
	ac, _ := configAccess(t, storetest.EntriesUser("alice", "")+storetest.EntriesUser("bob", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = alice:owns\n")
	writeSpace(t, ac, "dev", "members = bob:owns\n")
	unreadGuideFile(t, ac, "main/wiki-guide.md", "# Guide\n\n@notes/loop.md\n")
	unreadGuideFile(t, ac, "main/notes/style.md", "# Style\n")
	unreadGuideFile(t, ac, "dev/x.md", "# X\n")
	unreadGuideLoop(t, ac, "main/notes/loop.md")
	if !ac.wikiGuideReading(nil).unreadAny() {
		t.Fatal("the guide's page could be read")
	}
	return ac
}

// guideBeforeOver: the file of rel (from the wiki) in ac's wiki to hold text.
func guideBeforeOver(ac *Access, rel, text string) map[string]*string {
	return map[string]*string{filepath.Join(ac.WikiRoot(), filepath.FromSlash(rel)): &text}
}

// While a page the guide pulls in can't be read, any page of the main
// space's folder may be one it pulled in: a write or a move there, by who
// doesn't write the main space, is refused as unread, naming no page. What
// can't be the guide's (another space's page, a file no guide pulls in)
// and who writes the main space are not.
func TestAWriteOfWhatAnUnreadGuideMayPullInIsRefused(t *testing.T) {
	t.Parallel()
	ac := guideBeforeAccess(t)
	alice, bob, line := AsUser("alice"), AsUser("bob"), "# S\n\n@secret.md\n"
	for _, rel := range []string{"main/notes/style.md", "main/notes/new.md"} {
		if err := ac.GuidePullsRefused(bob, guideBeforeOver(ac, rel, line)); err == nil || err.Error() != unreadGuideRefusal {
			t.Errorf("bob writes %s: %v; want it refused as unread", rel, err)
		}
		if err := ac.GuidePullsRefused(alice, guideBeforeOver(ac, rel, line)); err != nil {
			t.Errorf("alice, who writes main, writes %s: %v", rel, err)
		}
	}
	for _, rel := range []string{"dev/x.md", "main/_tasks/x.md"} {
		if err := ac.GuidePullsRefused(bob, guideBeforeOver(ac, rel, line)); err != nil {
			t.Errorf("bob writes %s, which no guide of the wiki's can pull in: %v", rel, err)
		}
	}
	if err := ac.MovePullsRefused(bob, map[string]string{"dev/x": "main/notes/y"}); err == nil || err.Error() != unreadGuideRefusal {
		t.Errorf("bob moves a page into main: %v; want it refused as unread", err)
	}
	if err := ac.MovePullsRefused(bob, map[string]string{"dev/x": "dev/y"}); err != nil {
		t.Errorf("bob moves a page within dev: %v", err)
	}
}

// A write of the unreadable page itself makes the guide whole again, so it
// is judged by what it pulls in: one that pulls in nothing bob may not see
// passes, and one that does is refused by the page's name, so he knows
// which line to leave out, never as unread, which no wait would clear.
func TestAWriteThatMendsAnUnreadGuideIsJudgedByItsLines(t *testing.T) {
	t.Parallel()
	ac := guideBeforeAccess(t)
	bob, loop := AsUser("bob"), "main/notes/loop.md"
	if err := ac.GuidePullsRefused(bob, guideBeforeOver(ac, loop, "# Mended\n")); err != nil {
		t.Errorf("bob mends the page with no line that pulls in: %v", err)
	}
	want := refusal.RefuseAs(refusal.RefusedNotFound, MsgNoPage, "main/notes/style").Error()
	if err := ac.GuidePullsRefused(bob, guideBeforeOver(ac, loop, "# Mended\n\n@style.md\n")); err == nil || err.Error() != want {
		t.Errorf("bob mends the page with a line for main's: %v; want %s", err, want)
	}
}

// A line for a page that can't be read is refused as one for a page that
// isn't there, so the refusal doesn't tell bob which of the two it is.
func TestALineForAnUnreadablePageIsRefusedAsForNoPage(t *testing.T) {
	t.Parallel()
	ac := guideBeforeAccess(t)
	unreadGuideFile(t, ac, "main/wiki-guide.md", "# Guide\n")
	for _, name := range []string{"loop", "gone"} {
		want := refusal.RefuseAs(refusal.RefusedNotFound, MsgNoPage, "main/notes/"+name).Error()
		err := ac.GuidePullsRefused(AsUser("bob"), guideBeforeOver(ac, "main/wiki-guide.md", "# Guide\n\n@notes/"+name+".md\n"))
		if err == nil || err.Error() != want {
			t.Errorf("bob pulls in notes/%s: %v; want %s", name, err, want)
		}
	}
}

// The page a refusal names is the one the write's own line names, never
// one named only in a page the writer doesn't see.
func TestAGuidesRefusalNamesOnlyTheLineWritten(t *testing.T) {
	t.Parallel()
	ac := guideSpacedAccess(t)
	writeSpace(t, ac, place.MainSpaceFile, "members = alice:owns\n")
	unreadGuideFile(t, ac, "main/notes/other.md", "# Other\n\n@a-secret.md\n")
	want := refusal.RefuseAs(refusal.RefusedNotFound, MsgNoPage, "main/notes/other").Error()
	if err := ac.GuidePullsRefused(AsUser("dana"), guideBeforeOver(ac, "main/wiki-guide.md", "# Guide\n\n@notes/other.md\n")); err == nil || err.Error() != want {
		t.Errorf("dana pulls in notes/other: %v; want %s", err, want)
	}
}
