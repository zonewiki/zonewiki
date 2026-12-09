package wiki_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The history from before spaces/ (docs/spec/users.md, Private pages,
// History and commits): what git holds in private/<user>/ and
// groups/<group>/ is read by who is in the place it became, exactly as the
// same asker read it before the folders moved, and by no one else; what
// lies there now is no one's. The answers before are the old rule's, as
// Zonewiki gave them for this history at c4c07170 (the commit before
// spaces/), asked of every asker below and written here by hand.

// oldLayoutAskers: who asks, by name.
var oldLayoutAskers = []struct {
	name string
	a    asker.Asker
}{
	{"alice", access.AsUser("alice")}, {"bob", access.AsUser("bob")}, {"carol", access.AsUser("carol")}, {"vera", access.AsUser("vera")},
	{"visitor", access.AsUser(store.Visitor)},
	{"alice without her private place", asker.Asker{Name: "alice", NoPrivate: true}},
	{"alice given only artemis", asker.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"artemis", "main"}}},
	{"alice given only dev", asker.Asker{Name: "alice", OnlySpaces: true, Spaces: []string{"dev", "main"}}},
}

// oldLayoutPaths: the files of wikitest.OldLayout's history, as git named
// them before the folders moved, and where each is now ("" where it
// stayed).
var oldLayoutPaths = []struct{ was, now string }{
	{"private/alice/diary.md", "spaces/~/alice/diary.md"}, {"private/alice/old.md", ""}, {"private/bob/b.md", "spaces/~/bob/b.md"},
	{"groups/dev/plan.md", "spaces/dev/plan.md"}, {"groups/dev/gone.md", ""}, {"groups/apollo/a.md", ""}, {"private/ghost/g.md", ""},
	{"groups/nobody/n.md", ""}, {"Private/Alice/caps.md", ""}, {"private/alice.md", ""}, {"groups/x_y/z.md", ""},
	{"notes/shared.md", ""}, {"notes/moved.md", ""}, {"notes/out.md", ""},
}

// What each asker read before the folders moved, per asker: the files of
// oldLayoutPaths they saw (CanSeePath then), how many versions each page's
// history showed them (PageLog), the deleted pages they were shown, and
// the messages of the commits Changes listed for them (a move from a
// place they don't see in Zonewiki's words: moveSaid).
var oldLayoutBefore = map[string]struct {
	seen     string
	versions []int
	deleted  string
	changes  string
}{
	"alice": {"private/alice/diary.md private/alice/old.md groups/dev/plan.md groups/dev/gone.md Private/Alice/caps.md notes/shared.md notes/moved.md notes/out.md",
		[]int{2, 2, 0, 2, 2, 0, 0, 0, 1, 0, 0, 1, 2, 2}, "groups/dev/gone private/alice/old",
		"Rename groups/dev/out to notes/out | Create groups/dev/out | Rename private/alice/moved to notes/moved | Create private/alice/moved | Create notes/shared | Create Private/Alice/caps | Delete groups/dev/gone | Create groups/dev/gone | Update groups/dev/plan | Create groups/dev/plan | Delete private/alice/old | Create private/alice/old | Update private/alice/diary | Create private/alice/diary"},
	"bob": {"private/bob/b.md notes/shared.md notes/moved.md notes/out.md",
		[]int{0, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1}, "",
		"Moved in from another space | Moved in from another space | Create notes/shared | Create private/bob/b"},
	"carol": {"notes/shared.md notes/moved.md notes/out.md",
		[]int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1}, "",
		"Moved in from another space | Moved in from another space | Create notes/shared"},
	"vera": {"groups/dev/plan.md groups/dev/gone.md notes/shared.md notes/moved.md notes/out.md",
		[]int{0, 0, 0, 2, 2, 0, 0, 0, 0, 0, 0, 1, 1, 2}, "groups/dev/gone",
		"Rename groups/dev/out to notes/out | Create groups/dev/out | Moved in from another space | Create notes/shared | Delete groups/dev/gone | Create groups/dev/gone | Update groups/dev/plan | Create groups/dev/plan"},
	"visitor": {"notes/shared.md notes/moved.md notes/out.md",
		[]int{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 1, 1}, "",
		"Moved in from another space | Moved in from another space | Create notes/shared"},
	"alice without her private place": {"groups/dev/plan.md groups/dev/gone.md notes/shared.md notes/moved.md notes/out.md",
		[]int{0, 0, 0, 2, 2, 0, 0, 0, 0, 0, 0, 1, 1, 2}, "groups/dev/gone",
		"Rename groups/dev/out to notes/out | Create groups/dev/out | Moved in from another space | Create notes/shared | Delete groups/dev/gone | Create groups/dev/gone | Update groups/dev/plan | Create groups/dev/plan"},
	"alice given only artemis": {"private/alice/diary.md private/alice/old.md Private/Alice/caps.md notes/shared.md notes/moved.md notes/out.md",
		[]int{2, 2, 0, 0, 0, 0, 0, 0, 1, 0, 0, 1, 2, 1}, "private/alice/old",
		"Moved in from another space | Rename private/alice/moved to notes/moved | Create private/alice/moved | Create notes/shared | Create Private/Alice/caps | Delete private/alice/old | Create private/alice/old | Update private/alice/diary | Create private/alice/diary"},
	"alice given only dev": {"private/alice/diary.md private/alice/old.md groups/dev/plan.md groups/dev/gone.md Private/Alice/caps.md notes/shared.md notes/moved.md notes/out.md",
		[]int{2, 2, 0, 2, 2, 0, 0, 0, 1, 0, 0, 1, 2, 2}, "groups/dev/gone private/alice/old",
		"Rename groups/dev/out to notes/out | Create groups/dev/out | Rename private/alice/moved to notes/moved | Create private/alice/moved | Create notes/shared | Create Private/Alice/caps | Delete groups/dev/gone | Create groups/dev/gone | Update groups/dev/plan | Create groups/dev/plan | Delete private/alice/old | Create private/alice/old | Update private/alice/diary | Create private/alice/diary"},
}

// oldLayoutMoveSaid: what the commit that moved the folders into spaces/
// (wikitest.OldLayoutMove) says to each asker it moved something of: in
// Zonewiki's words of what they see, as none sees all of it (commitSaid).
var oldLayoutMoveSaid = map[string]string{
	"alice": "Move 2 pages", "alice given only dev": "Move 2 pages",
	"bob": "Rename private/bob/b to spaces/~/bob/b", "vera": "Rename groups/dev/plan to spaces/dev/plan",
	"alice without her private place": "Rename groups/dev/plan to spaces/dev/plan",
	"alice given only artemis":        "Rename private/alice/diary to spaces/~/alice/diary",
}

// oldLayoutMovedOut: the pages each asker finds in Deleted Pages beside
// the old rule's (oldLayoutBefore), as a page that left its place is
// deleted there (docs/spec/spaces.md, What the space it left keeps): the
// renames of groups/dev/out and private/alice/moved to the main space
// left dev and alice's own place, the places those folders became.
var oldLayoutMovedOut = map[string]string{
	"alice": "groups/dev/out private/alice/moved", "vera": "groups/dev/out",
	"alice without her private place": "groups/dev/out", "alice given only artemis": "private/alice/moved",
	"alice given only dev": "groups/dev/out private/alice/moved",
}

// Every asker reads of the history from before spaces/ what they read
// before the folders moved: the files, a page's versions (the moved page's
// from before the move too, and one deleted before it under its old
// name), the deleted pages (and those that left their place since:
// oldLayoutMovedOut) and Changes with each commit's message, the
// old paths named to who reads them and hidden from everyone else.
func TestTheHistoryBeforeSpacesIsReadAsBefore(t *testing.T) {
	t.Parallel()
	wk := wikitest.OldLayout(t)
	wk.Cfg.Public = store.PublicView
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	for _, a := range oldLayoutAskers {
		before := oldLayoutBefore[a.name]
		var seen []string
		for i, p := range oldLayoutPaths {
			if wk.CanSeeInHistory(a.a, p.was) {
				seen = append(seen, p.was)
			}
			// What lies at an old path now is no one's, whoever asks.
			if strings.Contains(strings.ToLower(p.was), "/") && !strings.HasPrefix(p.was, "notes/") && wk.CanSeePath(a.a, p.was) {
				t.Errorf("%s sees %s as it lies there now", a.name, p.was)
			}
			want, now := before.versions[i], p.was
			if strings.HasPrefix(p.was, "notes/") && want > 1 {
				// notes/moved and notes/out came from a private and a
				// group's folder: a page's history doesn't cross spaces
				// since, so it starts with that move, for everyone.
				want = 1
			}
			if p.now != "" {
				now = p.now
				if want > 0 {
					want++ // the move, under its new name
				}
			}
			if got := len(wikitest.Must(wk.PageLog(a.a, at(now)))); got != want {
				t.Errorf("%s: %d versions of %s, want %d", a.name, got, now, want)
			}
		}
		if got := strings.Join(seen, " "); got != before.seen {
			t.Errorf("%s reads\n %s\nwant\n %s", a.name, got, before.seen)
		}
		var deleted []string
		for _, d := range wk.ListDeletedPages() {
			if shown, _ := wk.SeesPast(&wiki.Req{User: a.a}, d.Slug); shown {
				deleted = append(deleted, d.Slug)
			}
		}
		slices.Sort(deleted)
		wantDeleted := strings.Fields(before.deleted + " " + oldLayoutMovedOut[a.name])
		slices.Sort(wantDeleted)
		if got, want := strings.Join(deleted, " "), strings.Join(wantDeleted, " "); got != want {
			t.Errorf("%s: deleted pages %q, want %q", a.name, got, want)
		}
		var msgs []string
		for _, e := range wikitest.Must(wk.WikiChanges(a.a, wiki.ChangesOf{}, 100)) {
			if e.Msg != "Initial import" {
				msgs = append(msgs, e.Msg)
			}
		}
		want := before.changes
		if said := oldLayoutMoveSaid[a.name]; said != "" { // something of theirs moved
			want = said + " | " + want
		}
		if got := strings.Join(msgs, " | "); got != want {
			t.Errorf("%s: Changes\n %s\nwant\n %s", a.name, got, want)
		}
	}
	// A removed user (ghost) added again reads their folder's past again, as
	// before.
	wk.Settings().Users["ghost"] = &wiki.User{Name: "ghost"}
	if !wk.CanSeeInHistory(access.AsUser("ghost"), "private/ghost/g.md") || len(wikitest.Must(wk.PageLog(access.AsUser("ghost"), at("private/ghost/g.md")))) != 1 {
		t.Error("ghost, added again, doesn't read their folder's past")
	}
}

// The moved page's history reads on across the move: a version from before
// it is its text there, a diff of it is what that save changed, and
// restoring it writes the page where it is now. A page deleted before the
// move is read under its old name, and stays in the history: restored to
// where it was, it would be a page no one sees, so restoring is refused,
// and so is undoing a change from before the move (it would write there).
func TestThePastBeforeSpacesIsReadNotWritten(t *testing.T) {
	t.Parallel()
	wk := wikitest.OldLayout(t)
	alice := access.AsUser("alice")
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	diary := wikitest.Must(wk.PageLog(alice, at("spaces/~/alice/diary.md")))
	if len(diary) != 3 || diary[2].Path != "private/alice/diary.md" {
		t.Fatalf("diary's versions: %+v", diary)
	}
	first := diary[2].Sha
	if text, ok := wk.GitShow(first, wk.VersionPath(at("spaces/~/alice/diary.md"), diary, first)); !ok || text != "# Diary\n\nfirst\n" {
		t.Errorf("the first version: %q %v", text, ok)
	}
	if diff, ok := wk.VersionDiff(at("spaces/~/alice/diary.md"), diary, diary[1].Sha); !ok || !strings.Contains(diff, "+second") {
		t.Errorf("the second version's diff: %q", diff)
	}
	if _, _, err := wk.RestorePageOp(alice, "spaces/~/alice/diary", first, ""); err != nil {
		t.Fatal(err)
	}
	if text := wikitest.FileText(t, at("spaces/~/alice/diary.md")); text != "# Diary\n\nfirst\n" {
		t.Errorf("restored: %q", text)
	}
	if wikitest.Must(wk.PageLog(access.AsUser("bob"), at("spaces/~/alice/diary.md"))) != nil {
		t.Error("bob reads alice's versions")
	}
	old := wikitest.Must(wk.PageLog(alice, at("private/alice/old.md")))
	if len(old) != 2 {
		t.Fatalf("the page deleted before the move: %+v", old)
	}
	if shown, past := wk.SeesPast(&wiki.Req{User: alice}, "private/alice/old"); !shown || !past {
		t.Errorf("alice reads her deleted page's past: %v, only its past: %v", shown, past)
	}
	if shown, past := wk.SeesPast(&wiki.Req{User: alice}, "spaces/~/alice/diary"); !shown || past {
		t.Errorf("alice reads her page as it is: %v, only its past: %v", shown, past)
	}
	if _, _, err := wk.RestorePageOp(alice, "private/alice/old", old[1].Sha, ""); err == nil || pagefiles.Exists(at("private/alice/old.md")) {
		t.Errorf("restored where no one sees it: %v", err)
	}
	if _, err := wk.UndoChangesOp(alice, []string{old[0].Sha}, "", nil); err == nil || pagefiles.Exists(at("private/alice/old.md")) {
		t.Errorf("a deletion from before the move undone: %v", err)
	}
	if _, err := wk.UndoChangesOp(alice, []string{diary[1].Sha}, "", nil); err == nil {
		t.Error("a change from before the move undone")
	}
}

// What lies in private/ or groups/ now is no one's through every door to
// what is on disk, though its history is its former place's: alice doesn't
// see her own old folder's file as a page, in a search, in the
// uncommitted list or in grep, and doesn't write it.
func TestWhatLiesInTheOldFoldersStaysNoOnes(t *testing.T) {
	t.Parallel()
	wk := wikitest.OldLayout(t)
	alice := access.AsUser("alice")
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "Private", "Alice", "caps.md"), []byte("# Caps\n\nsecretlivewords\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"Private/Alice/caps", "private/alice/old", "groups/apollo/a", "groups/dev/plan"} {
		if wk.CanSee(alice, slug) || wk.CanWrite(alice, slug) || slices.ContainsFunc(wk.VisiblePages(alice), func(p wiki.PageFile) bool { return p.Slug == slug }) {
			t.Errorf("alice sees or writes %s as it lies there now", slug)
		}
	}
	if err := wk.CreatePageOp(alice, "private/alice/new", "# New\n", ""); err == nil {
		t.Error("alice made a page in her old folder")
	}
	if hits, _ := wk.GrepPages(alice, "secretlivewords", false); len(hits) > 0 {
		t.Errorf("grep: %+v", hits)
	}
	for _, f := range wk.GitUncommittedFiles() {
		if wk.CanSeePath(alice, f.Filepath) && strings.Contains(strings.ToLower(f.Filepath), "private/") {
			t.Errorf("uncommitted: %s", f.Filepath)
		}
	}
	// Past only: nothing of the file lying there is read for her.
	if shown, past := wk.SeesPast(&wiki.Req{User: alice}, "Private/Alice/caps"); !shown || !past {
		t.Errorf("the caps page's past: %v %v", shown, past)
	}
}

// No name is handed a past it didn't make: a group has no folder, so a new
// group named like a folder whose history the history holds in groups/ (an
// ended group's, a group's renamed since) or in spaces/ is free, and its
// people read none of that history: what git holds there is read by who
// is in the made space of that name (HistoryPlaceOf), and making the group
// gives no space's list its name. A name a group goes by now is taken.
func TestAGroupsNameGivesItNoPast(t *testing.T) {
	t.Parallel()
	wk := wikitest.OldLayout(t)
	bob := access.AsUser("bob")
	for name, want := range map[string]bool{"nobody": false, "apollo": false, "dev": true, "artemis": true, "fresh": false} {
		if got := access.GroupNameTaken(wk.Settings(), name); got != want {
			t.Errorf("GroupNameTaken(%s) = %v", name, got)
		}
	}
	for _, g := range []string{"nobody", "apollo"} {
		if _, err := wk.MakeGroupOp(bob, g, ""); err != nil {
			t.Fatalf("bob makes %s: %v", g, err)
		}
	}
	wk.ReloadSettings()
	if !wk.Settings().MemberOf("bob", "apollo") {
		t.Fatal("bob isn't in the group he made")
	}
	for _, rel := range []string{"groups/nobody/n.md", "groups/apollo/a.md", "groups/dev/plan.md", "spaces/dev/plan.md"} {
		if wk.CanSeeInHistory(bob, rel) {
			t.Errorf("bob reads %s's past by a group's name", rel)
		}
	}
	if !wk.CanSeeInHistory(access.AsUser("alice"), "groups/dev/plan.md") {
		t.Error("alice, in the space dev by its list, no longer reads its past")
	}
}

// HistoryPlaceOf differs from PlaceOf only in private/<name>/ and
// groups/<name>/ at the wiki's top, as PlaceOf judged them before spaces/,
// so the doors that read the past ask the rule of the doors to what is on
// disk everywhere else; without users it is everyone's, as PlaceOf.
func TestTheHistorysPlaceIsTheLiveOneButInTheOldFolders(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	for rel, want := range map[string]wiki.Place{
		"private/alice/x": {Kind: place.OfUser, Name: "alice"}, "Private/Alice/x": {Kind: place.OfUser, Name: "alice"},
		"PRIVATE/alice/a/b.md": {Kind: place.OfUser, Name: "alice"}, "private/bob/../alice/x": {Kind: place.OfUser, Name: "alice"},
		"groups/dev/x": {Kind: place.OfSpace, Name: "dev"}, "Groups/DEV/x": {Kind: place.OfSpace, Name: "dev"},
		"groups/ghost/x":  {Kind: place.OfSpace, Name: "ghost"}, // a group nobody is in: its folder's past is read by nobody
		"private/carol/x": {}, "private/alice": {}, "private/alice.md": {}, "private": {}, "private/x.md": {},
		"private/~alice/x": {}, "groups/~alice/x": {}, "groups/x_y/z": {}, "groups/Not_A_Group/x": {},
		"private/../spaces/~/alice/x": {Kind: place.OfUser, Name: "alice"}, "notes/private/alice/x": place.Everyone(),
	} {
		if got := wk.HistoryPlaceOf(rel); got != want {
			t.Errorf("HistoryPlaceOf(%q) = %+v, want %+v", rel, got, want)
		}
	}
	// A task's files are read by place alike, but their past by who is in
	// the folder's space, whether they see the task or not (seesTaskFilesPast).
	if rel := "_tasks/files/abc/_assets/a.png"; wk.HistoryPlaceOf(rel) != wk.PlaceOf(rel) {
		t.Errorf("%s: the history's place isn't PlaceOf's", rel)
	}
	for _, rel := range []string{"index", "notes/x.md", "spaces/~/alice/x", "spaces/~/bob/x", "spaces/dev/x", "spaces/x_y/z", "spaces/~/ghost/x",
		"spaces", "Spaces/~/Alice/x", "_tasks/tasks.json", ".zone/config", "privately/alice/x", "groupsx/dev/x"} {
		if wk.HistoryPlaceOf(rel) != wk.PlaceOf(rel) {
			t.Errorf("%s: the history's place isn't PlaceOf's", rel)
		}
		for _, name := range []string{"alice", "bob", store.Visitor} {
			if wk.CanSeeInHistory(access.AsUser(name), rel) != wk.CanSeePath(access.AsUser(name), rel) {
				t.Errorf("%s, %s: the history's rule isn't CanSeePath's", name, rel)
			}
		}
	}
	plain := wikitest.New(t, nil)
	for _, rel := range []string{"private/alice/x", "groups/dev/x", "private"} {
		if !plain.HistoryPlaceOf(rel).Shared() || !plain.CanSeeInHistory(access.Asker{}, rel+".md") {
			t.Errorf("without users %s isn't everyone's", rel)
		}
	}
}

// What someone else's change rewrites on every page (links re-pointed for
// a rename, a folder's move, a note appended or a group renamed; a tag or
// a list renamed in embeds) leaves what lies in private/ or groups/ alone:
// not written, not committed, so its former place's people don't read it
// in the history, and the commit holds only what its writer sees (bob
// undoes his own tag's rename). Nor is a no one's page elsewhere (a link
// in spaces/~/ghost/, of a removed user) for a rename or a folder's move in
// the main space: links follow a move only where someone reads.
func TestOthersWritesLeaveTheOldFoldersAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		do   func(t *testing.T, wk *wiki.Wiki) (sha string)
	}{
		{"a rename", func(t *testing.T, wk *wiki.Wiki) string {
			if _, _, err := wk.RenamePageOp(access.AsUser("bob"), "notes/shared", "notes/shared2", "", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
		{"a folder's move", func(t *testing.T, wk *wiki.Wiki) string {
			if _, _, _, err := wk.MoveFolderOp(access.AsUser("bob"), "notes", "notes2", "", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
		{"a note appended", func(t *testing.T, wk *wiki.Wiki) string {
			note, err := wk.CreateQuicknote(access.AsUser("bob"), "Idea", nil, "")
			if err != nil {
				t.Fatal(err)
			}
			for _, rel := range []string{"Private/Alice/caps.md", "groups/apollo/a.md", "spaces/~/ghost/g.md"} {
				p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
				text := wikitest.FileText(t, p)
				if err := os.WriteFile(p, []byte(text+" [["+note+"]]\n"), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, _, err := wk.AppendQuicknote(access.AsUser("bob"), note, "notes/shared", "Idea", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
		{"a tag renamed", func(t *testing.T, wk *wiki.Wiki) string {
			if _, err := wk.RenameTagOp(access.AsUser("bob"), "foo", "bar", false, ""); err != nil {
				t.Fatal(err)
			}
			sha := wikitest.HeadSHA(t, wk)
			if _, err := wk.UndoChangesOp(access.AsUser("bob"), []string{sha}, "", nil); err != nil {
				t.Errorf("bob can't undo his tag's rename: %v", err)
			}
			return sha
		}},
		{"a list renamed", func(t *testing.T, wk *wiki.Wiki) string {
			if _, err := wk.RenameListOp(access.AsUser("bob"), "team", "crew", ""); err != nil {
				t.Fatal(err)
			}
			return wikitest.HeadSHA(t, wk)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			wk := wikitest.OldLayout(t)
			wikitest.TeamList(t, wk, "bob")
			at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
			embeds := " [[notes/shared]] [[tasks: tag=foo]] [[tasks: list=team]]\n"
			left := map[string]string{
				"Private/Alice/caps.md": "# Caps\n\nsecretlivewords" + embeds,
				"groups/apollo/a.md":    "# A\n\napollowords" + embeds,
			}
			for rel, text := range left {
				if err := os.WriteFile(at(rel), []byte(text), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			wikitest.WritePage(t, wk, "spaces/~/ghost/g.md")
			if err := os.WriteFile(at("spaces/~/ghost/g.md"), []byte("# G\n\n[[notes/shared]]\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at("notes/shared.md"), []byte("# Shared\n\n[[tasks: tag=foo]] [[tasks: list=team]]\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			if err := wk.GitCommit("bob", "Save", at("notes/shared.md"), at("spaces/~/ghost/g.md")); err != nil {
				t.Fatal(err)
			}
			setup := wikitest.HeadSHA(t, wk)
			before := len(wikitest.Must(wk.PageLog(access.AsUser("alice"), at("Private/Alice/caps.md"))))
			ghost := wikitest.FileText(t, at("spaces/~/ghost/g.md"))
			sha := c.do(t, wk)
			for rel, text := range left {
				if got := wikitest.FileText(t, at(rel)); !strings.HasPrefix(got, text) {
					t.Errorf("%s rewritten: %q", rel, got)
				}
			}
			for _, f := range wk.GitUncommittedFiles() {
				delete(left, f.Filepath)
			}
			if len(left) > 0 {
				t.Errorf("committed: %v", left)
			}
			if n := len(wikitest.Must(wk.PageLog(access.AsUser("alice"), at("Private/Alice/caps.md")))); n != before {
				t.Errorf("alice's old page gained %d versions", n-before)
			}
			for _, e := range wikitest.Must(wk.WikiChanges(access.AsUser("alice"), wiki.ChangesOf{}, 5)) {
				if e.Sha == setup {
					break
				}
				for _, f := range e.Files {
					if strings.HasPrefix(strings.ToLower(f), "private/") || strings.HasPrefix(f, "groups/") {
						t.Errorf("alice's Changes: %s in %s", f, e.Msg)
					}
				}
			}
			if out := wk.RunGit("show", "--name-only", "--format=", sha).Stdout; strings.Contains(strings.ToLower(out), "private/") || strings.Contains(out, "groups/") {
				t.Errorf("the commit holds %q", out)
			}
			if (c.name == "a rename" || c.name == "a folder's move") && wikitest.FileText(t, at("spaces/~/ghost/g.md")) != ghost {
				t.Error("a no one's page outside the main space was rewritten")
			}
		})
	}
}

// The history's place and the user's name check read a folder's spelling
// alike, closed: the top folder and the name in any ASCII case, as git's
// icase pathspec finds them (userNameHasHistory); a letter that only
// Unicode folds to one of theirs (the Kelvin sign, ſ) makes the path no
// one's in the history, so no name check misses a folder the history reads
// as a place's. A group's name has no check: groups/<name>/ is read as the
// made space of that name, whose list a new group of the name isn't in.
func TestTheHistorysSpellingsAreTheNameChecks(t *testing.T) {
	t.Parallel()
	const kelvin = "K" // the Kelvin sign, which Unicode folds to k
	wk := wikitest.OldLayout(t)
	s := wk.Settings()
	s.Users["kate"] = &wiki.User{Name: "kate"}
	for rel, want := range map[string]wiki.Place{
		"groups/" + kelvin + "it/x": {}, "groupſ/dev/x": {}, "private/" + kelvin + "ate/x": {}, "privatE/alice/x": {Kind: place.OfUser, Name: "alice"},
		"GROUPS/Dev/x": {Kind: place.OfSpace, Name: "dev"}, "Groups/KIT/x": {Kind: place.OfSpace, Name: "kit"}, "PRIVATE/Kate/x": {Kind: place.OfUser, Name: "kate"},
	} {
		if got := wk.HistoryPlaceOf(rel); got != want {
			t.Errorf("HistoryPlaceOf(%q) = %+v, want %+v", rel, got, want)
		}
	}
	p := filepath.Join(wk.Cfg.Data, "groups", kelvin+"it", "x.md")
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	_ = os.WriteFile(p, []byte("# X\n"), 0o666)
	if err := wk.GitCommit("", "Save", p); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Dir(p))
	if err := wk.GitCommit("", "Delete", p); err != nil {
		t.Fatal(err)
	}
	s.Users["kate"].Groups = []string{"kit"} // a new group kit: no name check keeps it
	s.JoinGroups()
	if wk.CanSeeInHistory(access.AsUser("kate"), "groups/"+kelvin+"it/x.md") || wk.CanSeeInHistory(access.AsUser("kate"), "Groups/KIT/x.md") {
		t.Error("a new group kit reads a past by its name")
	}
}

// In sharing mode, Changes asks a page in private/ or groups/ from before
// spaces/ by its folder alone (as Deleted Pages does, SeesPast): the tags
// of a file lying there now are not read.
func TestChangesReadNoTagOfAFileLyingInTheOldFolders(t *testing.T) {
	t.Parallel()
	wk := wikitest.OldLayout(t)
	wk.Settings().NoshareTags = map[string]bool{"noshare": true}
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "Private", "Alice", "caps.md"), []byte("---\ntags: [noshare]\n---\n# Caps\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range wikitest.Must(wk.WikiChanges(access.AsUser("alice"), wiki.ChangesOf{Sharing: true}, 100)) {
		found = found || e.Msg == "Create Private/Alice/caps"
	}
	if !found {
		t.Error("the commit is hidden by the tag of the file lying there now")
	}
}
