package spaces

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// endUnkeptWiki: the space solo, alice's alone, holding the page a.md
// and the file rel, which git keeps as it is (kept) or doesn't, or with
// git off (git false); shed, alice's too, for an end that moves the pages.
func endUnkeptWiki(t *testing.T, git, kept bool, rel string) *spacesTestWiki {
	t.Helper()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "solo", "title = Solo\nmembers = alice:owns\n")
	spacesWriteSpace(t, wk, "shed", "members = alice:owns\n")
	spacesWriteTestPage(t, wk, layouttest.Space("solo", "a.md"))
	if kept {
		spacesPutFile(t, wk, layouttest.Space("solo", rel), []byte("kept\n"))
	}
	if git {
		storetest.GitOn(t, wk.Store)
		if kept && store.OpenerInUse() == nil { // the SQLite store has it since spacesPutFile; solo's repository, made with the space, commits the file
			spacesGitIn(t, wk, "solo", "add", "--", rel)
			spacesGitIn(t, wk, "solo", "commit", "-q", "-m", "Kept", "--", rel)
		}
	}
	if !kept {
		spacesPutFile(t, wk, layouttest.Space("solo", rel), []byte("not in git\n"))
	}
	wk.TakeSpacesNow()
	return wk
}

// endUnkeptOps: Make private of solo, and its End by Move into shed, each
// said yes to; the folder each moves its pages into.
var endUnkeptOps = []struct {
	name, to string
	do       func(t *testing.T, wk *spacesTestWiki) error
}{
	{"make private", layouttest.Private("alice", "solo"), func(t *testing.T, wk *spacesTestWiki) error {
		return makePrivateNow(t, wk, access.AsUser("alice"), "solo")
	}},
	{"end by move", layouttest.Space("shed", "old"), func(t *testing.T, wk *spacesTestWiki) error {
		_, err := spacesEndIt(t, wk, access.AsUser("alice"), "solo", SpacePagesMove, "shed", "old")
		return err
	}},
}

// Make private and End by Move, where the space's folder holds a file
// that is no page and git doesn't keep as it is (not committed, or git
// off), are refused before anything moves, in the words that say what to
// do: the page is where it was, the file kept, the space not ended. Kept
// by git as it is, the file goes with the space's folder and each ends
// it (endUnkeptRefused). An admin is told to move the files on the
// server, anyone else to ask an admin.
func TestAnEndThatMovesRefusesUpFrontWhatItWouldLose(t *testing.T) {
	spacesOnDiskOnly(t, "a file the space's folder holds that the history doesn't keep as it is (not committed, git off): the SQLite store keeps every file it holds in its history")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, admin := range []bool{false, true} {
		want := msgSpaceEndUnkept.With(layouttest.Space("solo")).String()
		if admin {
			want = msgSpaceEndUnkeptAdmin.With(layouttest.Space("solo")).String()
		}
		endUnkeptUpFront(t, admin, want)
	}
}

// endUnkeptUpFront: TestAnEndThatMovesRefusesUpFrontWhatItWouldLose's
// cases, alice an admin or not, told want.
func endUnkeptUpFront(t *testing.T, admin bool, want string) {
	t.Helper()
	for _, op := range endUnkeptOps {
		for _, c := range []struct {
			rel       string
			git, kept bool
		}{
			{"notes.txt", true, false}, {"_notes/x.md", true, false}, {"notes.txt", false, false}, {"notes.txt", true, true},
		} {
			wk := endUnkeptWiki(t, c.git, c.kept, c.rel)
			if admin {
				wk.Settings().Users["alice"].Role = people.RoleAdmin
			}
			err := op.do(t, wk)
			wk.TakeSpacesNow()
			sp, _ := wk.Space("solo")
			_, file := os.Lstat(filepath.Join(wk.Cfg.Data, "solo", filepath.FromSlash(c.rel)))
			_, page := os.Lstat(filepath.Join(wk.Cfg.Data, "solo", "a.md"))
			_, moved := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(op.to), "a.md"))
			switch {
			case c.kept && (err != nil || !sp.Ended || moved != nil || file == nil):
				t.Errorf("%s, %s kept by git: %v, ended %v, moved %v, file left %v", op.name, c.rel, err, sp.Ended, moved, file)
			case !c.kept && (err == nil || err.Error() != want):
				t.Errorf("%s, %s (git %v, admin %v): told %v, not %q", op.name, c.rel, c.git, admin, err, want)
			case !c.kept && (file != nil || page != nil || moved == nil || sp.Ended):
				t.Errorf("%s, %s (git %v): file %v, page %v, moved %v, ended %v", op.name, c.rel, c.git, file, page, moved, sp.Ended)
			}
		}
	}
}

// Make private is refused before anything moves where an upload of the
// space (_assets/) isn't kept by git as it is (not committed, or git
// off), in End's words: the page and the upload stay, the space isn't
// ended. One kept by git goes along with the folder and its history. End by Delete or Move keeps the uploads closed with
// the space, so the same upload doesn't stop it.
func TestMakePrivateRefusesAnUploadGitDoesntKeep(t *testing.T) {
	spacesOnDiskOnly(t, "a file the space's folder holds that the history doesn't keep as it is (not committed, git off): the SQLite store keeps every file it holds in its history")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	want := msgSpaceEndUnkept.With(layouttest.Space("solo")).String()
	upload := filepath.FromSlash(layouttest.Uploads(layouttest.Space("solo"), "a.png"))
	along := filepath.FromSlash(layouttest.Uploads(layouttest.Private("alice", "solo"), "a.png"))
	for _, c := range []struct{ git, kept bool }{{true, false}, {false, false}, {true, true}} {
		wk := endUnkeptWiki(t, c.git, c.kept, "_assets/a.png")
		err := makePrivateNow(t, wk, access.AsUser("alice"), "solo")
		wk.TakeSpacesNow()
		sp, _ := wk.Space("solo")
		_, file := os.Lstat(filepath.Join(wk.Cfg.Data, upload))
		_, moved := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(layouttest.Private("alice", "solo", "a.md"))))
		switch {
		case !c.kept && (err == nil || err.Error() != want):
			t.Errorf("git %v, not kept: told %v, not %q", c.git, err, want)
		case !c.kept && (file != nil || moved == nil || sp.Ended):
			t.Errorf("git %v, not kept: upload %v, moved %v, ended %v", c.git, file, moved, sp.Ended)
		case c.kept && (err != nil || !sp.Ended || moved != nil || file == nil):
			t.Errorf("kept: %v, ended %v, moved %v, upload left %v", err, sp.Ended, moved, file)
		case c.kept:
			if text, err := os.ReadFile(filepath.Join(wk.Cfg.Data, along)); err != nil || string(text) != "kept\n" {
				t.Errorf("the upload in Private: %q, %v", text, err)
			}
			if log := spacesGitIn(t, wk, "~/alice/solo", "log", "--format=%s", "--", "_assets/a.png"); log != "Kept" {
				t.Errorf("the upload's history: %q", log)
			}
		}
	}
	for _, pages := range []string{SpacePagesDelete, SpacePagesMove} {
		wk := endUnkeptWiki(t, true, false, "_assets/a.png")
		if _, err := spacesEndIt(t, wk, access.AsUser("alice"), "solo", pages, "shed", "old"); err != nil {
			t.Errorf("end by %s: %v", pages, err)
		}
		wk.TakeSpacesNow()
		sp, _ := wk.Space("solo")
		if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, upload)); err != nil || !sp.Ended {
			t.Errorf("end by %s: upload %v, ended %v", pages, err, sp.Ended)
		}
	}
}

// Make private again's end (solo without pages, her private space solo
// there) checks solo's uploads again under the space file's lock: one put
// there after the question stops the end, nothing deleted, the space
// live; the answer is a conflict saying the pages are in Private and that
// Make private again finishes it, never that nothing was changed. (Make
// private of a space with its pages renames the folder whole, and
// deletes nothing: TestMakePrivateTakesAnUploadPutThereAfterItsQuestion.)
func TestMakePrivatesEndRechecksItsUploads(t *testing.T) {
	spacesOnDiskOnly(t, "a file the space's folder holds that the history doesn't keep as it is (not committed, git off): the SQLite store keeps every file it holds in its history")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, admin := range []bool{false, true} {
		wk := endUnkeptWiki(t, true, true, "_assets/a.png")
		spacesWriteSpace(t, wk, "~alice/solo", "title = Solo\n")
		spacesPutFile(t, wk, layouttest.Private("alice", "solo", "a.md"), []byte("# P\n"))
		spacesGoneByHand(t, wk, layouttest.Space("solo", "a.md"))
		endFilesCommitted(t, wk)
		alice := access.AsUser("alice")
		want := msgMakePrivateUnkept.With(layouttest.Private("alice", "solo"), layouttest.Space("solo")).String()
		if admin {
			wk.Settings().Users["alice"].Role = people.RoleAdmin
			want = msgMakePrivateUnkeptAdmin.With(layouttest.Private("alice", "solo"), layouttest.Space("solo")).String()
		}
		var mk makePrivate
		var err error
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			mk, err = wk.planMakePrivate(alice, "solo", true)
			if err != nil || !mk.again || !mk.there {
				t.Fatalf("not Make private again: %+v, %v", mk, err)
			}
			spacesPutFile(t, wk, layouttest.Uploads(layouttest.Space("solo"), "b.png"), []byte("not in git\n"))
			err = wk.moveIntoPrivate(ph, alice, mk)
		})
		wk.TakeSpacesNow()
		re, ok := refusal.RefusalOf(err)
		switch {
		case !ok || re.Kind != refusal.RefusedConflict:
			t.Errorf("admin %v: %v is no conflict", admin, err)
		case re.Text() != want || strings.Count(want, "Make private again finishes it") != 1 || strings.Contains(want, "Nothing was changed"):
			t.Errorf("admin %v: told %q, not %q", admin, re.Text(), want)
		}
		sp, _ := wk.Space("solo")
		_, kept := os.Lstat(filepath.Join(wk.Cfg.Data, "solo", "_assets", "a.png"))
		_, file := os.Lstat(filepath.Join(wk.Cfg.Data, "solo", "_assets", "b.png"))
		if kept != nil || file != nil || sp.Ended {
			t.Errorf("admin %v: uploads %v, %v, ended %v", admin, kept, file, sp.Ended)
		}
	}
}

// An upload put into the space after Make private's question was checked
// goes along with the folder, as every file in it: nothing is deleted.
func TestMakePrivateTakesAnUploadPutThereAfterItsQuestion(t *testing.T) {
	spacesOnDiskOnly(t, "a space's folder renamed with its repository")
	wk := endUnkeptWiki(t, true, true, "_assets/a.png")
	alice := access.AsUser("alice")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		mk, err := wk.planMakePrivate(alice, "solo", true)
		if err != nil {
			t.Fatal(err)
		}
		spacesPutFile(t, wk, layouttest.Uploads(layouttest.Space("solo"), "b.png"), []byte("not in git\n"))
		if err := wk.makePrivateStore(ph, alice, mk); err != nil {
			t.Fatal(err)
		}
	})
	for name, want := range map[string]string{"a.png": "kept\n", "b.png": "not in git\n"} {
		if got := spacesTextOf(t, wk, layouttest.Uploads(layouttest.Private("alice", "solo"), name)); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// A refusal of Make private's end after the pages moved (here: who asks
// no longer manages the space, so it is no space of theirs) is a
// conflict saying the pages moved and why it stopped, not a bare Not
// Found.
func TestMakePrivatesEndSaysAnInnerRefusalAfterTheMove(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := endUnkeptWiki(t, true, true, "notes.txt")
	ph := sharedtest.HoldPages(t, wk)
	mk, err := wk.planMakePrivate(access.AsUser("alice"), "solo", true)
	if err != nil {
		t.Fatal(err)
	}
	path, unlock, err := wk.LockSpaceFile("solo")
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	err = wk.endMadePrivate(ph, access.AsUser("bob"), mk, path, nil, false)
	want := msgStoppedWhy.With(msgMakePrivateEmptyNotEnded.With(mk.to, mk.space.Title), refusal.ErrNotFound.Error()).String()
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || re.Text() != want {
		t.Errorf("told %v, not a conflict %q", err, want)
	}
}

// With git off, an upload in the space keeps Make private from being
// done, so End's question to one alone in it doesn't offer it: it says
// the files stay, not "choose Make private".
func TestEndOffersNoMakePrivateWhereAnUploadIsntKept(t *testing.T) {
	spacesOnDiskOnly(t, "a file the space's folder holds that the history doesn't keep as it is (not committed, git off): the SQLite store keeps every file it holds in its history")
	t.Parallel()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\n")
	spacesPutTestFile(t, wk, layouttest.Uploads(layouttest.Space("shed"), "a.pdf"), "pdf")
	want := msgSpaceEndAloneFiles.With(msgSpaceEndFilesAsk.With("The shed")).String()
	if got := endFilesWordsAsked(t, wk, "", false); got != want {
		t.Errorf("asked\n%q\nwant\n%q", got, want)
	}
}

// A git that can't say what it keeps refuses, the files taken for unkept,
// and its error goes to the log, never into the answer; the files are
// logged once a refusal, not each time End's question asks whether Make
// private would be done (MakePrivateYes).
func TestTheUnkeptFilesAndGitsErrorAreLoggedOnceARefusal(t *testing.T) {
	spacesOnDiskOnly(t, "files git doesn't keep, and git's own error (its .git gone)")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := endUnkeptWiki(t, false, false, "_assets/a.png")
	var err error
	if log := spacesStderrOf(t, func() { wk.MakePrivateYes(access.AsUser("alice"), "solo") }); strings.Contains(log, "a.png") {
		t.Errorf("the offer logged %q", log)
	}
	log := spacesStderrOf(t, func() { err = makePrivateNow(t, wk, access.AsUser("alice"), "solo") })
	if strings.Count(log, layouttest.Uploads(layouttest.Space("solo"), "a.png")) != 1 || err == nil {
		t.Errorf("refused %v, logged %q", err, log)
	}

	wk = endUnkeptWiki(t, true, true, "notes.txt")
	if err := os.Rename(filepath.Join(wk.Cfg.Data, "solo", ".git"), filepath.Join(wk.Cfg.Data, "solo", ".git-gone")); err != nil {
		t.Fatal(err)
	}
	log = spacesStderrOf(t, func() { err = makePrivateNow(t, wk, access.AsUser("alice"), "solo") })
	if err == nil || err.Error() != msgSpaceEndUnkept.With(layouttest.Space("solo")).String() || strings.Contains(err.Error(), wk.Cfg.Data) {
		t.Errorf("told %v", err)
	}
	if !strings.Contains(log, "the history can't say which files of solo/ it keeps: ") {
		t.Errorf("git's error not logged: %q", log)
	}
}

// The recheck's refusal after the pages moved says why the lists' moves
// stopped, as the other answers then do: a refusal's words with it, a
// failure (the private space's file not written, a move not committed)
// after it, still saying the pages moved.
func TestMakePrivatesUnkeptRecheckSaysWhyTheListsStopped(t *testing.T) {
	spacesOnDiskOnly(t, "a file the space's folder holds that the history doesn't keep as it is (not committed, git off): the SQLite store keeps every file it holds in its history")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	failed := errors.New("the file can't be written")
	for _, stop := range []error{refusal.Refuse(msgSpaceEndHow), failed} {
		wk := endUnkeptWiki(t, true, true, "notes.txt")
		var mk makePrivate
		var err error
		var path string
		var unlock func()
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			mk, err = wk.planMakePrivate(access.AsUser("alice"), "solo", true)
			if err != nil {
				t.Fatal(err)
			}
			spacesPutFile(t, wk, layouttest.Space("solo", "b.txt"), []byte("not in git\n"))
			path, unlock, err = wk.LockSpaceFile("solo")
			if err != nil {
				t.Fatal(err)
			}
			err = wk.endMadePrivate(ph, access.AsUser("alice"), mk, path, stop, stop == failed)
			unlock()
		})
		said := msgMakePrivateUnkept.With(mk.to, mk.from)
		re, ok := refusal.RefusalOf(err)
		switch {
		case stop != failed && (!ok || re.Kind != refusal.RefusedConflict || re.Text() != msgStoppedWhy.With(said, msgSpaceEndHow.With().String()).String()):
			t.Errorf("stopped by a refusal: told %v", err)
		case stop == failed && (ok || !errors.Is(err, failed) || !strings.HasPrefix(err.Error(), said.String())):
			t.Errorf("stopped by a failure: told %v", err)
		}
	}
}
