package access

// The reads access asks of the store (storage design, B4.2): a read that
// fails is never taken for "not there, go ahead".

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// accessUnlistable: below the folder rel of the wiki in dir a chain of
// folders whose path is longer than the system takes (ENAMETOOLONG: root
// can't list it either), made by names relative to each folder, with a
// page at its end; its slug.
func accessUnlistable(t *testing.T, dir, rel string) string {
	t.Helper()
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	cur, err := r.OpenRoot(rel)
	if err != nil {
		t.Fatal(err)
	}
	name, slug := strings.Repeat("d", 250), rel
	for range 20 { // 20 × 251 bytes: past PATH_MAX (4096)
		if err := cur.Mkdir(name, 0o755); err != nil {
			t.Fatal(err)
		}
		next, err := cur.OpenRoot(name)
		cur.Close()
		if err != nil {
			t.Fatal(err)
		}
		cur, slug = next, slug+"/"+name
	}
	if err := cur.WriteFile("deep.md", []byte("# Deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cur.Close()
	return slug + "/deep"
}

// A slug whose path the store can't judge (its links can't be followed)
// opens no file: never the path as asked, as if there were no link.
func TestSafePathOpensNothingItCantJudge(t *testing.T) {
	accessOnDiskOnly(t, "SafePath is a path on disk, and a path too long to judge only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n"})
	deep := accessUnlistable(t, ac.Cfg.Data, "main/notes")
	if p := ac.SafePath(deep); p != "" {
		t.Errorf("SafePath of a path it can't judge: %d bytes", len(p))
	}
	if ac.SafePath("main/notes/new") == "" {
		t.Error("a page not there yet has no file")
	}
}

// A place's folder whose pages can't all be listed doesn't move: where
// each would land can't be asked.
func TestFolderMoveRefusedWhereThePagesCantBeListed(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed (a path past PATH_MAX) only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"dev/notes/a": "# A\n"})
	withGroups(t, ac, nil, "alice:dev")
	if err := ac.FolderMoveRefused(AsUser("alice"), "dev/notes", "dev/later"); err != nil {
		t.Fatalf("a folder listed whole: %v", err)
	}
	accessUnlistable(t, ac.Cfg.Data, "dev/notes/z")
	if err := ac.FolderMoveRefused(AsUser("alice"), "dev/notes", "dev/later"); err == nil {
		t.Error("a folder listed in part moves")
	}
	if paths, holds, _ := ac.FolderHolds("dev/notes"); !holds {
		t.Errorf("a folder listed in part holds nothing: %q", paths)
	}
}

// unreadGuideFile: rel of the wiki in ac's folder written to hold text,
// its folders made, and the stores read again (storeReadsStores).
func unreadGuideFile(t *testing.T, ac *Access, rel, text string) {
	t.Helper()
	p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	storeReadsStores(t, ac)
}

// storeReadsStores: ac's stores read again, so a space's or a user's
// folder made by hand after they were read is a store, and what is put in
// it is judged as its store reads it.
func storeReadsStores(t *testing.T, ac *Access) {
	t.Helper()
	if _, err := ac.StartStores(ac.Settings()); err != nil {
		t.Fatal(err)
	}
}

// unreadGuideLoop: rel of the wiki in ac's folder a link to itself, a
// file the store can't read (its path can't be judged), which no listing
// trips over (a link is no page).
func unreadGuideLoop(t *testing.T, ac *Access, rel string) {
	t.Helper()
	p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(p), p); err != nil {
		t.Skipf("no links here: %v", err)
	}
}

// Where a file the wiki's guide pulls in can't be read, a page of the main
// space's folder it might pull in is written only by who writes the
// guide; who reads it doesn't change.
func TestAGuideThatCantBeReadGuardsWhatItMayPullIn(t *testing.T) {
	accessOnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	alice := AsUser("alice")
	unreadGuideFile(t, ac, "main/wiki-guide.md", "# Guide\n\n@notes/style.md\n")
	unreadGuideFile(t, ac, "main/notes/z.md", "# Z\n")
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "main/wiki-guide.md")})
	if ac.GuideRefused(alice, "main/notes/z") {
		t.Fatal("a page no guide pulls in is guarded")
	}
	unreadGuideLoop(t, ac, "main/notes/style.md")
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "main/wiki-guide.md")})
	if !ac.GuideRefused(alice, "main/notes/z") {
		t.Error("a page the guide may pull in is written while the guide can't be read")
	}
	if !ac.CanSee(alice, "main/notes/z") {
		t.Error("who reads the page changed")
	}
}

// A space's guide that can't be read guards the pages of its own place
// alone, from who doesn't write that guide: a member writes no page of
// it, its owner still does, and the member's pages elsewhere stay theirs.
func TestAGuideOfOnePlaceThatCantBeReadGuardsOnlyThatPlace(t *testing.T) {
	accessOnDiskOnly(t, "a guide's pull that can't be read (a link to itself) only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", "")+entriesUser("carol", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "garden", "members = alice:owns, carol:writes\n")
	alice, carol := AsUser("alice"), AsUser("carol")
	unreadGuideFile(t, ac, "main/notes/z.md", "# Z\n")
	unreadGuideFile(t, ac, "garden/AGENTS.md", "# G\n\n@style.md\n")
	unreadGuideLoop(t, ac, "garden/style.md")
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "garden/AGENTS.md")})
	if !ac.GuideRefused(carol, "garden/z") {
		t.Error("a member writes a page of the place whose guide can't be read")
	}
	if ac.GuideRefused(alice, "garden/z") {
		t.Error("who writes the guide no longer writes its place's pages")
	}
	if ac.GuideRefused(carol, "main/notes/z") {
		t.Error("a guide of one place that can't be read guards the main space's pages")
	}
}

// A pull that can't be a page's file (a folder, a name longer than a
// file's may be, a path through a file) pulls in nothing: no failed
// reading that would guard the pages of its place, or of every place.
func TestAGuidesPullThatCantBeAPagesFilePullsNothing(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("carol", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "garden", "members = alice:owns, carol:writes\n")
	alice, carol := AsUser("alice"), AsUser("carol")
	unreadGuideFile(t, ac, "main/notes/z.md", "# Z\n")
	for _, dir := range []string{"~/bob/home/", "garden/"} {
		unreadGuideFile(t, ac, dir+"x.md/y.md", "# Y\n")
		unreadGuideFile(t, ac, dir+"f.md", "# F\n")
	}
	for _, pull := range []string{"x.md", strings.Repeat("a", 300) + ".md", "f.md/y.md"} {
		for _, dir := range []string{"~/bob/home/", "garden/"} {
			unreadGuideFile(t, ac, dir+"AGENTS.md", "# G\n\n@"+pull+"\n")
			ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), dir+"AGENTS.md")})
		}
		if ac.GuideRefused(alice, "main/notes/z") {
			t.Errorf("a pull of %.20s in bob's guide guards alice's page", pull)
		}
		if ac.GuideRefused(carol, "garden/z") {
			t.Errorf("a pull of %.20s in the space's guide guards its pages", pull)
		}
	}
}

// A folder the guides' listing couldn't go into may hold a guide of the
// place it is in, or of a place below it: their pages are guarded, the
// others' aren't.
func TestAFolderTheGuidesCantListGuardsOnlyThePlacesThere(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed (a path past PATH_MAX) only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", "")+entriesUser("carol", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	writeSpace(t, ac, "garden", "members = alice:owns, carol:writes\n")
	writeSpace(t, ac, "shed", "members = alice:owns, carol:writes\n")
	carol := AsUser("carol")
	unreadGuideFile(t, ac, "shed/a.md", "# A\n")
	accessUnlistable(t, ac.Cfg.Data, "garden/deep")
	storeReadsStores(t, ac)
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "garden/AGENTS.md")})
	if !ac.GuideRefused(carol, "garden/z") {
		t.Error("a member writes a page of a place whose guides can't all be listed")
	}
	if ac.GuideRefused(carol, "shed/z") || ac.GuideRefused(carol, "main/notes/z") {
		t.Error("a folder of one place that can't be listed guards the others' pages")
	}
}

// unreadGuideRefusal: the refusal of a write a guide that couldn't be read
// may be about.
var unreadGuideRefusal = refusal.RefuseAs(refusal.RefusedReadOnly, msgGuideUnread).Error()

// A write of the wiki's guide, by one who doesn't write the main space,
// while what it pulls in can't be read is refused as unread: not taken
// for a guide that pulls in nothing new.
func TestAGuidesWriteIsRefusedWhileWhatItPullsCantBeRead(t *testing.T) {
	accessOnDiskOnly(t, "a pulled page that can't be read (a link to itself) only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("bob", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:reads, admins:owns\n")
	bob, text := AsUser("bob"), "# Guide\n\n@notes/style.md\n"
	unreadGuideFile(t, ac, "main/wiki-guide.md", text)
	unreadGuideFile(t, ac, "main/notes/style.md", "# S\n")
	over := map[string]*string{filepath.Join(ac.WikiRoot(), "main/wiki-guide.md"): &text}
	if err := ac.GuidePullsRefused(bob, over); err != nil {
		t.Fatalf("a guide written as it is: %v", err)
	}
	if err := os.Remove(filepath.Join(ac.Cfg.Data, "main", "notes", "style.md")); err != nil {
		t.Fatal(err)
	}
	unreadGuideLoop(t, ac, "main/notes/style.md")
	if err := ac.GuidePullsRefused(bob, over); err == nil || err.Error() != unreadGuideRefusal {
		t.Errorf("a guide written while what it pulls can't be read: %v", err)
	}
}

// A move of a page that can't be read (a folder in its file's place) is
// refused to who isn't let pull in anything: what it would pull in can't
// be asked.
func TestAMoveOfAPageThatCantBeReadIsRefused(t *testing.T) {
	accessOnDiskOnly(t, "a page whose file is a folder only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("bob", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:reads, admins:owns\n")
	bob := AsUser("bob")
	unreadGuideFile(t, ac, "main/notes/p.md", "# P\n")
	moved := map[string]string{"main/notes/p": "main/notes/q", "main/notes/r": "main/notes/s"}
	if err := ac.MovePullsRefused(bob, moved); err != nil {
		t.Fatalf("a page read: %v", err)
	}
	unreadGuideFile(t, ac, "main/notes/r.md/x.md", "# X\n")
	if err := ac.MovePullsRefused(bob, moved); err == nil || err.Error() != unreadGuideRefusal {
		t.Errorf("a move of a page that can't be read: %v", err)
	}
}

// A new page from a private page isn't offered at a name whose file the
// store can't tell is free (a folder in its place).
func TestSharedNewOfferNoneWhereTheStoreCantTell(t *testing.T) {
	accessOnDiskOnly(t, "a page whose file is a folder only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	alice := AsUser("alice")
	unreadGuideFile(t, ac, "~/alice/home/index.md", "# Mine\n") // alice's store, made with her first page
	if target, _ := ac.SharedNewOffer(alice, "main/ideas", "private"); target != "~/alice/home/ideas" {
		t.Fatalf("offered %q", target)
	}
	unreadGuideFile(t, ac, "~/alice/home/ideas.md/x.md", "# X\n")
	if target, _ := ac.SharedNewOffer(alice, "main/ideas", "private"); target != "" {
		t.Errorf("offered %q where the store can't tell", target)
	}
}

// A folder the store refuses to list (a name its rules refuse) holds
// something: never taken for empty, though nothing is on disk.
func TestFolderHoldsWhatTheStoreWontList(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"dev/a": "# A\n"})
	withGroups(t, ac, nil, "alice:dev")
	if _, holds, _ := ac.FolderHolds("main/ops"); holds {
		t.Fatal("a folder not there holds something")
	}
	if _, holds, _ := ac.FolderHolds("main/ops/.git"); !holds {
		t.Error("a folder the store won't list is taken for empty")
	}
}

// The folders a user sees aren't listed past one that can't be: its
// error, not a shorter list (the grep refuses).
func TestSeenFoldersRefusesPastAnUnlistedPlace(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed (a path past PATH_MAX) only a disk has")
	t.Parallel()
	for _, under := range []string{"main/zz", "~/alice/home/zz"} {
		ac := testAccess(t, map[string]string{"main/notes/a": "# A\n", "~/alice/home/a": "# A\n", "dev/a": "# A\n"})
		withGroups(t, ac, nil, "alice:dev")
		storeReadsStores(t, ac) // dev's and alice's folders, made with their pages before the stores
		if _, err := ac.SeenFolders(AsUser("alice")); err != nil {
			t.Fatalf("listed whole: %v", err)
		}
		accessUnlistable(t, ac.Cfg.Data, under)
		if got, err := ac.SeenFolders(AsUser("alice")); err == nil {
			t.Errorf("%s unlisted: %q", under, got)
		}
	}
}

// Under SpaceStores the folders a user sees are the store table's: while
// it refuses (a start's TakeFolder before its scan), its error, never no
// folders (the grep would answer no hits).
func TestSeenFoldersRefusedStoreTable(t *testing.T) {
	ac := listingsSpacedAccess(t)
	if got, err := ac.SeenFolders(AsUser("alice")); err != nil || len(got) == 0 {
		t.Fatalf("before the refusal: %q, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(ac.Cfg.Data, store.FormatFileName), []byte(strconv.Itoa(store.ReposFormat)+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := ac.TakeFolder(ac.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.Repositories(); err == nil {
		t.Fatal("the store table isn't refused")
	}
	if got, err := ac.SeenFolders(AsUser("alice")); err == nil {
		t.Errorf("with the table refused: %q, no error", got)
	}
}
