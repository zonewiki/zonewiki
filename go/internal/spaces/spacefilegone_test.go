package spaces

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// spaceGoneOps: each change of the space name that is there and open, by
// who may make it: dana an admin outside it, alice its owner.
func spaceGoneOps(wk *spacesTestWiki, name string) map[string]func(yes string) error {
	alice, dana := access.AsUser("alice"), access.AsUser("dana")
	list := []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "bob", Role: people.SpaceOwns}}
	ops := map[string]func(yes string) error{
		"title":            func(string) error { return wk.SpaceTitleOp(dana, name, "Mine") },
		"members":          func(yes string) error { return wk.formSaved(dana, name, list, yes) },
		"leave":            func(string) error { return wk.LeaveSpaceOp(alice, name) },
		"title, the host":  func(string) error { return wk.SpaceTitleOnHost(name, "Mine") },
		"members, on host": func(string) error { return wk.SpaceMembersOnHost(name, list, nil) },
	}
	if name != "main" { // never archived, listed or closed
		ops["archive"] = func(string) error { return wk.SpaceArchiveOp(dana, name, true) }
		ops["listed"] = func(string) error { return wk.SpaceListedOp(alice, name, true) }
		ops["close"] = func(yes string) (err error) {
			wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.EndSpaceOp(ph, dana, name, yes) })
			return err
		}
	}
	return ops
}

// spaceGoneDo: op done, its question answered with yes.
func spaceGoneDo(op func(yes string) error) error {
	err := op("")
	if yes := spaceGoneYes(err); yes != "" {
		return op(yes)
	}
	return err
}

// spaceGoneYes: the yes to the question err is, "" where it is none.
func spaceGoneYes(err error) string {
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// spaceGoneWiki: a wiki whose space name is alice's and bob's, in effect.
func spaceGoneWiki(t *testing.T, name string) (wk *spacesTestWiki, path string) {
	t.Helper()
	wk, _ = spacesConfig(t, "listed-spaces = yes\n"+userSection("alice", "")+userSection("bob", "")+userSection("dana", "role = admin\n"))
	spacesWriteSpace(t, wk, name, "members = alice:owns, bob:owns\n")
	return wk, wk.StatePath(people.SpaceFilesDir, name)
}

// A space whose file was taken away and not looked at since is changed by
// nobody, the main space neither: it isn't there, and no file is made for
// it, which would hold the change alone and no members.
func TestAChangeOfASpaceWhoseFileIsGoneMakesNoFile(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"recipes", "main"} {
		for what := range spaceGoneOps(nil, name) {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				wk, path := spaceGoneWiki(t, name)
				op, yes := spaceGoneOps(wk, name)[what], ""
				if what == "close" { // its yes is from before: a question takes up that the file is gone
					yes = spaceGoneYes(op(""))
				}
				mustDo(t, os.Remove(path))
				if err := op(yes); err != refusal.ErrNotFound {
					t.Errorf("answered %v", err)
				}
				if b, err := os.ReadFile(path); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("a file is made: %q, %v", b, err)
				}
			})
		}
	}
}

// One closed meanwhile is changed by nobody either, the host's title
// neither, and its file stays as it is.
func TestAChangeOfASpaceClosedMeanwhileChangesNothing(t *testing.T) {
	t.Parallel()
	const closed = "members = alice:owns, bob:owns\nended = yes\n"
	for what := range spaceGoneOps(nil, "recipes") {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			wk, path := spaceGoneWiki(t, "recipes")
			mustDo(t, os.WriteFile(path, []byte(closed), 0o600))
			if err := spaceGoneDo(spaceGoneOps(wk, "recipes")[what]); err != refusal.ErrNotFound {
				t.Errorf("answered %v", err)
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != closed {
				t.Errorf("the file is %q, %v", b, err)
			}
		})
	}
}

// An emptied file is there: an admin, or the host, gives its space, whose
// folder is there, the main one too, a list again.
func TestAnEmptiedSpaceFileIsGivenAListAgain(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"recipes", "main"} {
		for _, what := range []string{"members", "members, on host"} {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				wk, _ := spaceGoneWiki(t, name)
				if name != "main" {
					spacesWriteTestPage(t, wk, name+"/plan.md") // SQLite keeps no empty folder
				}
				spacesWriteSpace(t, wk, name, "")
				if err := spaceGoneDo(spaceGoneOps(wk, name)[what]); err != nil {
					t.Fatal(err)
				}
				if got := spacesMembersOf(t, wk, name); got != "alice:owns, bob:owns" {
					t.Errorf("its list is %q", got)
				}
			})
		}
	}
}

// Who is lowered while the space they make waits for its file's lock is
// told that, not that the name is taken; a file there by then that can't be
// read takes the name.
func TestANewSpacesRefusalUnderItsLockIsSaidAsItIs(t *testing.T) {
	t.Parallel()
	settings := func(bob string) string { return userSection("alice", "role = admin\n") + userSection("bob", bob) }
	for what, c := range map[string]struct {
		meanwhile func(t *testing.T, wk *spacesTestWiki, path string)
		want      string // "": why bob makes no space now
	}{
		"lowered": {func(t *testing.T, wk *spacesTestWiki, path string) {
			writeSettings(t, wk, path, settings("role = viewer\n"))
		}, ""},
		"a file that can't be read": {func(t *testing.T, wk *spacesTestWiki, _ string) {
			mustDo(t, os.WriteFile(wk.StatePath(people.SpaceFilesDir, "attic"), []byte("[section]\nx = y\n"), 0o600))
		}, msgSpaceNameTaken.With("attic").String()},
		"an emptied file": {func(t *testing.T, wk *spacesTestWiki, _ string) {
			mustDo(t, os.WriteFile(wk.StatePath(people.SpaceFilesDir, "attic"), nil, 0o600))
		}, msgSpaceNameTaken.With("attic").String()},
	} {
		wk, path := spacesConfig(t, settings(""))
		whileItWaits(wk, func() { c.meanwhile(t, wk, path) })
		if _, err := wk.MakeSpaceOp(access.AsUser("bob"), "attic", "", nil); err == nil || err.Error() != cmp.Or(c.want, wk.WriteRefused(access.AsUser("bob"), place.Place{}).String()) {
			t.Errorf("%s: answered %v", what, err)
		}
	}
}

// A closed space whose file is gone meanwhile, or emptied, isn't reopened:
// the answer isn't done, as nobody sees it again, and no file is made.
func TestAReopenOfASpaceWhoseFileSaysNothingIsRefused(t *testing.T) {
	t.Parallel()
	for what, change := range map[string]func(path string) error{
		"gone":    os.Remove,
		"emptied": func(path string) error { return os.WriteFile(path, nil, 0o600) },
	} {
		for _, who := range []string{"alice", "dana"} {
			wk, path := spaceGoneWiki(t, "recipes")
			spacesWriteSpace(t, wk, "recipes", "members = alice:owns, bob:owns\nended = yes\n")
			mustDo(t, change(path))
			if err := restoreLocked(wk, access.AsUser(who), "recipes", ""); err != refusal.ErrNotFound {
				t.Errorf("%s, %s: answered %v", what, who, err)
			}
			if b, err := os.ReadFile(path); len(b) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s, %s: the file is %q, %v", what, who, b, err)
			}
		}
	}
}

// An admin who owned the space until its file was emptied doesn't list it:
// the answer says why the file can't be read. The start says to set its list,
// as that mends the file, not to wait until it can be read.
func TestAnEmptiedSpaceIsListedByNoAdmin(t *testing.T) {
	t.Parallel()
	wk, path := spaceGoneWiki(t, "recipes")
	spacesWriteSpace(t, wk, "recipes", "members = dana:owns\n")
	mustDo(t, os.WriteFile(path, nil, 0o600))
	if err := wk.SpaceListedOp(access.AsUser("dana"), "recipes", true); err == nil || err.Error() != refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName("recipes"), people.MsgSpaceFileEmpty).Error() {
		t.Errorf("answered %v", err)
	}
	if b, err := os.ReadFile(path); err != nil || len(b) > 0 {
		t.Errorf("the file is %q, %v", b, err)
	}
	wk.TakeSpacesNow()
	if lines := strings.Join(wk.SpacesStartLines(), "\n"); !strings.Contains(lines, "recipes: its space's member list takes in no one") {
		t.Errorf("the start says %q", lines)
	}
}

// A made space's file and the main space's that are links: an admin sees the
// space, its file unread and its pages uncounted, and the start says of both
// that they can't be read, never to write them anew. Nor does it where the
// spaces' folder can't be listed.
func TestASpaceWhoseFileIsALinkIsSaidUnread(t *testing.T) {
	t.Parallel()
	wk, path := spaceGoneWiki(t, "recipes")
	dir := filepath.Dir(path)
	mustDo(t, errors.Join(os.MkdirAll(filepath.Join(wk.Cfg.Data, "recipes"), 0o777),
		os.Rename(path, path+".away"), os.Symlink(path+".away", path),
		os.RemoveAll(filepath.Join(dir, "main")), os.Symlink(path+".away", filepath.Join(dir, "main"))))
	wk.TakeSpacesNow()
	shown := wk.EverySpace(&shared.Req{User: access.AsUser("dana")})
	if i := slices.IndexFunc(shown, func(v SpaceShown) bool { return v.Name == "recipes" }); i < 0 || shown[i].Broken == "" || !shown[i].Uncounted {
		t.Errorf("an admin is shown %+v", shown)
	}
	lines := strings.Join(wk.SpacesStartLines(), "\n")
	if !strings.Contains(lines, "recipes: its space's file can't be read") || !strings.Contains(lines, "main can't be read") || strings.Contains(lines, "everyone:writes") {
		t.Errorf("the start says %q", lines)
	}
	mustDo(t, errors.Join(os.Rename(dir, dir+".away"), os.Symlink("nowhere", dir)))
	wk.TakeSpacesNow()
	if lines := strings.Join(wk.SpacesStartLines(), "\n"); !strings.Contains(lines, "main can't be read") || strings.Contains(lines, "everyone:writes") {
		t.Errorf("the folder not listed, the start says %q", lines)
	}
}

// A space's file emptied, by a write cut off, may have said that the space
// was deleted for good: a title, archive,
// close, an entry taken out or, as the space has no folder, a list set writes
// no file that holds the change alone, which would read as whole and show
// them. The answer says the file can't be read. The main space is never
// deleted: a list set mends its file, its folder there or not.
func TestAChangeOfAnEmptiedSpaceKeepsWhatItMayHaveSaid(t *testing.T) {
	t.Parallel()
	dana := access.AsUser("dana")
	ops := func(wk *spacesTestWiki, name string) map[string]func(yes string) error {
		all := spaceGoneOps(wk, name)
		if name == "main" {
			delete(all, "members")
			delete(all, "members, on host")
		}
		delete(all, "leave")
		delete(all, "listed")
		all["taken out, on host"] = func(string) error { return wk.SpaceMembersOnHost(name, nil, []string{"bob"}) }
		return all
	}
	for _, name := range []string{"recipes", "main"} {
		for what := range ops(nil, name) {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				wk, _ := spaceGoneWiki(t, "main")
				path := wk.StatePath(people.SpaceFilesDir, name)
				if name != "main" {
					mustDo(t, os.WriteFile(path, []byte("ended = erased\n"), 0o600))
					wk.TakeSpacesNow()
				}
				mustDo(t, os.WriteFile(path, nil, 0o600))
				wk.TakeSpacesNow()
				want := refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(name), people.MsgSpaceFileEmpty)
				if err := spaceGoneDo(ops(wk, name)[what]); err == nil || err.Error() != want.Error() {
					t.Errorf("answered %v", err)
				}
				if b, err := os.ReadFile(path); err != nil || len(b) > 0 {
					t.Errorf("the file is %q, %v", b, err)
				}
				if name != "main" {
					return
				}
				list := []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}
				if err := spaceGoneDo(func(yes string) error { return wk.formSaved(dana, name, list, yes) }); err != nil {
					t.Errorf("a list set: %v", err)
				}
			})
		}
	}
}

// A folder there that holds no page, a space's made just now or one the
// host made by hand for it, is its folder: a list set mends its emptied
// file. A link or a file at its name, or its folder in another case, is none.
func TestAnEmptiedSpacesFolderCountsWithoutAPage(t *testing.T) {
	t.Parallel()
	if storetest.KeptWhole() {
		t.Skip("a database keeps the folders, none that is empty")
	}
	for name, c := range map[string]struct {
		lay   func(t *testing.T, wk *spacesTestWiki, dir string)
		mends bool
	}{
		"made just now": {func(t *testing.T, wk *spacesTestWiki, _ string) {
			spacesWriteSpace(t, wk, "attic", "members = alice:owns\n")
		}, true},
		"by hand": {func(t *testing.T, _ *spacesTestWiki, dir string) { mustDo(t, os.Mkdir(dir, 0o755)) }, true},
		"a link":  {func(t *testing.T, _ *spacesTestWiki, dir string) { mustDo(t, os.Symlink(t.TempDir(), dir)) }, false},
		"a file":  {func(t *testing.T, _ *spacesTestWiki, dir string) { mustDo(t, os.WriteFile(dir, nil, 0o600)) }, false},
		"in another case": {func(t *testing.T, _ *spacesTestWiki, dir string) {
			mustDo(t, os.Mkdir(filepath.Join(filepath.Dir(dir), "Attic"), 0o755))
		}, false},
	} {
		for _, what := range []string{"members", "members, on host"} {
			t.Run(name+", "+what, func(t *testing.T) {
				t.Parallel()
				wk, path := spaceGoneWiki(t, "main")
				c.lay(t, wk, filepath.Join(wk.Cfg.Data, "attic"))
				mustDo(t, os.WriteFile(filepath.Join(filepath.Dir(path), "attic"), nil, 0o600))
				wk.TakeSpacesNow()
				err := spaceGoneDo(spaceGoneOps(wk, "attic")[what])
				want := refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName("attic"), people.MsgSpaceFileEmpty)
				if c.mends && err != nil || !c.mends && (err == nil || err.Error() != want.Error()) {
					t.Errorf("answered %v", err)
				}
			})
		}
	}
}

// Who isn't in the space is told of a list set on its emptied file what
// they are told of a space that never was.
func TestAnEmptiedSpaceWithoutFolderIsNoneToAStranger(t *testing.T) {
	t.Parallel()
	wk, path := spaceGoneWiki(t, "main")
	attic := wk.StatePath(people.SpaceFilesDir, "attic")
	mustDo(t, os.MkdirAll(filepath.Dir(path), 0o700))
	mustDo(t, os.WriteFile(attic, nil, 0o600))
	wk.TakeSpacesNow()
	for _, name := range []string{"attic", "neverwas"} {
		for _, op := range []string{"members", "leave"} {
			ops := map[string]func() error{
				"members": func() error {
					return wk.formSaved(access.AsUser("bob"), name, []people.SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}, "")
				},
				"leave": func() error { return wk.LeaveSpaceOp(access.AsUser("bob"), name) },
			}
			if err := ops[op](); err != refusal.ErrNotFound {
				t.Errorf("%s, %s: answered %v", name, op, err)
			}
		}
	}
}

// Where it can't be told whether the space of an emptied file has a folder,
// it isn't taken to have none, nor to have one: the answer says that the
// folder can't be read, and nothing is written.
func TestAnEmptiedSpaceWhoseFolderCantBeToldIsLeft(t *testing.T) {
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("a folder's mode doesn't hold here")
	}
	for _, what := range []string{"members", "members, on host"} {
		wk, path := spaceGoneWiki(t, "recipes")
		if storetest.KeptWhole() {
			t.Skip("a database keeps the folders")
		}
		spacesWriteSpace(t, wk, "recipes", "")
		mustDo(t, os.Chmod(wk.Cfg.Data, 0o300)) // not listed; what is in it opens
		err := spaceGoneDo(spaceGoneOps(wk, "recipes")[what])
		mustDo(t, os.Chmod(wk.Cfg.Data, 0o755))
		want := refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName("recipes"), msgSpaceEmptiedFolderUnread.With("recipes"))
		if err == nil || err.Error() != want.Error() {
			t.Errorf("%s: answered %v", what, err)
		}
		if b, err := os.ReadFile(path); err != nil || len(b) > 0 {
			t.Errorf("%s: the file is %q, %v", what, b, err)
		}
	}
}
