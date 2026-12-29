package main

// Closed spaces, and those deleted for good, through an export and an
// import (Who is in each space in docs/spec/deployment.md).

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// transferClosedWiki: transferSpacesWiki's with dev closed, alice's
// private space shed closed, and a space deleted for good, gone, of which
// the file alone is left.
func transferClosedWiki(t *testing.T) string {
	t.Helper()
	data := transferSpacesWiki(t, nil)
	dir := filepath.Join(data, "~", "alice", "shed")
	transferSpacesWrite(t, dir, map[string]string{"s.md": "# Shed\n"})
	transferSpacesGit(t, dir, "init", "-q", "-b", "main")
	transferSpacesGit(t, dir, "add", "-A")
	transferSpacesGit(t, dir, "commit", "-q", "-m", "first")
	transferReposListed(t, data, "~/alice/shed")
	transferSpacesWrite(t, data, map[string]string{
		people.SpaceFileName("dev"):         "title = Dev\nmembers = alice:owns\nended = yes\n",
		people.SpaceFileName("gone"):        "ended = erased\nlists = attic, cellar\n",
		people.SpaceFileName("~alice/shed"): "title = Shed\nended = yes\n",
	})
	return data
}

// transferClosedExport: an export of the wiki in data; what it said and
// its error, and that a refused one left no archive.
func transferClosedExport(t *testing.T, data string) (said string, err error) {
	t.Helper()
	to := t.TempDir()
	var out bytes.Buffer
	r, _ := exportOptions([]string{"--output", filepath.Join(to, "w.tar.gz")}, &out, io.Discard)
	err = exportWiki(wiki.NewWiki(), r, transferSpacesEnv(data))
	if left := folderNames(t, to); err != nil && len(left) != 0 {
		t.Errorf("the refused export left %q", left)
	}
	return out.String(), err
}

// Closed spaces of both kinds come along with their repositories and are
// closed where the wiki moves to; a space deleted for good comes as its
// name alone, taken there too. The export says how many are closed.
func TestClosedSpacesMoveClosed(t *testing.T) {
	data := transferClosedWiki(t)
	if said, err := transferClosedExport(t, data); err != nil || !strings.Contains(said, "(2 closed spaces, still closed)") {
		t.Errorf("the export: %q, %v", said, err)
	}
	to := filepath.Join(t.TempDir(), "w")
	if err := transferSpacesImport(t, transferSpacesExport(t, data), to); err != nil {
		t.Fatalf("import: %v", err)
	}
	for name, want := range map[string]string{"dev": "title = Dev\nmembers = alice:owns\nended = yes\n",
		"gone": "ended = erased\n", "~alice/shed": "title = Shed\nended = yes\n"} {
		if b, err := os.ReadFile(filepath.Join(to, filepath.FromSlash(people.SpaceFileName(name)))); err != nil || string(b) != want {
			t.Errorf("%s: %q, %v; want %q", name, b, err, want)
		}
	}
	for _, page := range []string{"dev/b.md", "~/alice/shed/s.md"} {
		if _, err := os.Stat(filepath.Join(to, filepath.FromSlash(page))); err != nil {
			t.Errorf("%s: %v", page, err)
		}
	}
	s, err := store.SettingsIn(to)
	if err != nil {
		t.Fatal(err)
	}
	if b := s.Spaces(); b.PrivateSpace("alice", "shed") || b.PrivateKept("alice", "shed") == nil || !b.Space("dev").Ended || !b.Space("gone").Erased {
		t.Errorf("not closed there: shed open %v, dev %+v, gone %+v", b.PrivateSpace("alice", "shed"), b.Space("dev"), b.Space("gone"))
	}
	if _, err := transferClosedExport(t, to); err != nil { // its stores are the wiki's
		t.Errorf("exported again: %v", err)
	}
}

// Where a space's file can't be read, or says a space with a repository
// was deleted for good, the export refuses, naming it: no import would
// take the archive, or it would open what may be closed. So does the
// import of such an archive (TestImportRefusesRepositoryOfAUserNotListed).
func TestExportRefusesWhereClosedCantBeTold(t *testing.T) {
	for name, tc := range map[string]struct{ file, text, want string }{
		"a private file's word":        {"~alice/shed", "title = Shed\nended = maybe\n", ".zone/spaces/~alice/shed of the archive can't be read"},
		"a private file's key":         {"~alice/shed", "title = Shed\nopen = yes\n", "~/alice/shed is of a private space whose file"},
		"a made file's word":           {"dev", "members = alice:owns\nended = private\n", ".zone/spaces/dev of the archive can't be read (.zone/spaces/dev line 2 "},
		"one's without a folder":       {"was", "ended = private\n", ".zone/spaces/was of the archive can't be read"},
		"a deleted one's, broken":      {"gone", "ended = erased\nopen = yes\n[x]\n", ".zone/spaces/gone of the archive can't be read"},
		"a repository and a tombstone": {"dev", "ended = erased\n", "dev is of the space dev, whose file says it was deleted for good"},
	} {
		t.Run(name, func(t *testing.T) {
			data := transferClosedWiki(t)
			transferSpacesWrite(t, data, map[string]string{people.SpaceFileName(tc.file): tc.text})
			if _, err := transferClosedExport(t, data); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("the export: %v; want refused, saying %q", err, tc.want)
			}
		})
	}
	data := transferClosedWiki(t) // a log that is a link to nowhere: an import would take a lost main file for one never written
	log := filepath.Join(data, people.StateDirName, people.SpacesLogName)
	if err := os.Remove(log); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(log+".away", log); err != nil {
		t.Fatal(err)
	}
	if _, err := transferClosedExport(t, data); err == nil || !strings.Contains(err.Error(), "spaces.log is a link that leads nowhere") {
		t.Errorf("a log that is a link to nowhere: %v, want refused", err)
	}
}

// An import refuses an archive whose private space's file may say closed
// and can't be read, before anything is fetched, and leaves nothing.
func TestImportRefusesWhereClosedCantBeTold(t *testing.T) {
	src, config := t.TempDir(), "[user alice]\npassword = "+people.HashPassword("p")+"\n"
	transferSpacesWrite(t, src, map[string]string{
		people.SpaceFileName("~alice/shed"): "ended = maybe\n", people.SpaceFileName("~alice/odd"): "open = yes\n",
		people.SpaceFileName("~carol/shed"): "ended = maybe\n", people.SpaceFileName("gone"): "ended = erased\nopen = yes\n[x\n",
		people.SpaceFileName("odd"): "open = yes\n"})
	f := readSpaceFiles(src, config)
	if len(f.refused) != 2 || !strings.Contains(f.refused[0]+f.refused[1], "~alice/shed") || !strings.Contains(f.refused[0]+f.refused[1], "spaces/gone") {
		t.Errorf("refused: %q", f.refused)
	}
	for text, left := range map[string]bool{"": false, "ended = maybe\n": false, "ended = maybe\nQuillwort\n": true} { // a home's is no reason to refuse, and written only with a title
		transferSpacesWrite(t, src, map[string]string{people.SpaceFileName("~alice/home"): text})
		f := readSpaceFiles(src, config)
		_, written := f.private["~alice/home"]
		if said := strings.Join(f.left, "\n"); written || len(f.refused) != 2 || strings.Contains(said, "~alice/home (") != left || strings.Contains(said, "Quillwort") {
			t.Errorf("a home's file %q: written %v, refused %q, left out %q", text, written, f.refused, f.left)
		}
	}
	transferSpacesWrite(t, src, map[string]string{people.SpaceFileName("~alice/home"): "title = Quillwort\n", people.SpaceFileName("~alice/shed"): "title = Shed\n"})
	if f := readSpaceFiles(src, config); len(f.private) != 2 || f.privateSpaces() != 1 {
		t.Errorf("a home's title is no private space more: %d counted of %v", f.privateSpaces(), f.private)
	}
	transferSpacesWrite(t, src, map[string]string{people.SpaceFileName("gone"): "ended = erased\n"})
	if f := readSpaceFiles(src, ""); len(f.files) != 1 || f.files["gone"] != "ended = erased\n" || len(f.private) != 0 || len(f.refused) != 0 {
		t.Errorf("without users: %+v, want the name of the space deleted for good alone", f)
	}
	if len(f.left) != 3 { // of f, read before the home's
		t.Errorf("left out: %q, want odd, ~alice/odd and ~carol/shed", f.left)
	}
}

// An archive's folder of spaces' files that can't be listed (a file in its
// place, a link that leads nowhere, and where modes hold a folder without
// permission, a user's in it too) is refused by its name: read as empty,
// every space was no one's and the name of one deleted for good free. None
// there refuses nothing.
func TestReadSpaceFilesRefusesAFolderItCantList(t *testing.T) {
	config := "[user alice]\npassword = " + people.HashPassword("p") + "\n"
	lock := func(dir string) error {
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		return os.Chmod(dir, 0)
	}
	for name, tc := range map[string]struct {
		named string // "": not refused
		modes bool
		plant func(dir string) error
	}{
		"none":          {"", false, func(string) error { return nil }},
		"a file":        {".zone/spaces", false, func(dir string) error { return os.WriteFile(dir, nil, 0o600) }},
		"a dead link":   {".zone/spaces", false, func(dir string) error { return os.Symlink(filepath.Join(t.TempDir(), "gone"), dir) }},
		"no permission": {".zone/spaces", true, func(dir string) error { return errors.Join(os.MkdirAll(dir, 0o700), lock(dir)) }},
		"a user's, the same": {".zone/spaces/~alice", true, func(dir string) error {
			u := filepath.Join(dir, "~alice")
			return errors.Join(os.MkdirAll(u, 0o700), lock(u))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.modes && !modetest.FolderModeHolds(t) {
				t.Skip("this process reads a folder past its mode")
			}
			src := t.TempDir()
			if err := errors.Join(os.Mkdir(filepath.Join(src, ".zone"), 0o700), tc.plant(filepath.Join(src, ".zone", "spaces"))); err != nil {
				t.Fatal(err)
			}
			err := readSpaceFiles(src, config).reposKnown(nil, []string{"alice"})
			if tc.named == "" && err != nil || tc.named != "" && (err == nil || !strings.Contains(err.Error(), "the folder "+tc.named+" of the archive can't be listed")) {
				t.Errorf("%v; want %q named", err, tc.named)
			}
		})
	}
}

// An archive's log of the spaces' changes that can't be read (a folder in
// its place) refuses the archive: left out without a word, who was in which
// space when was gone. One that isn't there refuses nothing.
func TestReadSpaceFilesRefusesALogItCantRead(t *testing.T) {
	src, config := t.TempDir(), "[user alice]\npassword = "+people.HashPassword("p")+"\n"
	if err := readSpaceFiles(src, config).reposKnown(nil, []string{"alice"}); err != nil {
		t.Errorf("no log: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(src, ".zone", "spaces.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := readSpaceFiles(src, config).reposKnown(nil, []string{"alice"}); err == nil || !strings.Contains(err.Error(), ".zone/spaces.log") {
		t.Errorf("%v; want .zone/spaces.log named", err)
	}
}

// An import says that the log of the spaces' changes isn't in the archive
// where the archive has a space whose changes it would hold; not where the
// log is there, nor where only a space deleted for good, a private one or
// none came along, as from a wiki not named yet. The lists come either way.
func TestImportSaysTheSpacesLogIsMissing(t *testing.T) {
	const line = `{"at":"2026-01-02T03:04:05Z","by":"alice","space":"dev","added":["alice:owns"]}` + "\n"
	for name, tc := range map[string]struct {
		files map[string]string // beside the settings, in the archive's .zone/
		said  bool
	}{
		"a space, no log":     {map[string]string{"spaces/dev": "members = alice:owns\n"}, true},
		"the main space's":    {map[string]string{"spaces/main": "members = everyone:writes\n"}, true},
		"a space and its log": {map[string]string{"spaces/dev": "members = alice:owns\n", "spaces.log": line}, false},
		"an empty log":        {map[string]string{"spaces/dev": "members = alice:owns\n", "spaces.log": "\n"}, true},
		"a file with a fault": {map[string]string{"spaces/dev": "open = yes\n"}, true},
		"deleted for good":    {map[string]string{"spaces/gone": "ended = erased\n"}, false},
		"a private space":     {map[string]string{"spaces/~alice/diary": "title = Diary\n"}, false},
		"no space's file":     {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			src := t.TempDir()
			transferSpacesWrite(t, filepath.Join(src, ".zone"), tc.files)
			f := readSpaceFiles(src, "[user alice]\npassword = "+people.HashPassword("p")+"\n")
			if err := f.reposKnown(nil, []string{"alice"}); err != nil {
				t.Errorf("refused: %v", err)
			}
			if f.logMissing != tc.said {
				t.Errorf("the log said missing: %v, want %v", f.logMissing, tc.said)
			}
		})
	}

	for _, log := range []string{"", line} {
		data, to := transferSpacesWiki(t, nil), filepath.Join(t.TempDir(), "w")
		if log != "" {
			transferSpacesWrite(t, data, map[string]string{".zone/spaces.log": log})
		}
		var out, errs bytes.Buffer
		if code := importMain(wiki.NewWiki(), []string{transferSpacesExport(t, data)}, transferSpacesEnv(to), strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("the import: %d %s", code, errs.String())
		}
		if said := strings.Contains(out.String(), "The archive holds no log of the changes to its spaces (.zone/spaces.log)"); said != (log == "") {
			t.Errorf("log %q: said missing: %v: %s", log, said, out.String())
		}
	}
}

// An export refuses while a space is being deleted for good, at every
// stage, and where the intents can't be read, one of an older version's
// direction too. Asked
// again once the copy is made: a running Zonewiki may have begun one.
// The intents are written as the store's file says them (spaceIntentFile,
// whose SpaceUnderway package store tests).
func TestExportRefusesWhileASpaceIsUnderway(t *testing.T) {
	const words = "A space is being deleted for good. Start Zonewiki once to finish it, then export again."
	erase := `{"format": 2, "id": "00000000000000aa", "kind": "space", "user": "alice", "at": "", "key": "ops", "direction": "erase", "erase": {}, "stage": "clean"}`
	older := `{"format": 1, "id": "00000000000000aa", "kind": "space", "user": "alice", "at": "", "rename": ["~/alice/plans", "plans"], "direction": "share", "file": {}, "stage": "own"}`
	intent := func(data, text string) {
		transferSpacesWrite(t, data, map[string]string{".zone/sequences/00000000000000aa/intent.json": text})
	}
	data := transferSpacesWiki(t, nil)
	if _, err := transferClosedExport(t, data); err != nil {
		t.Fatalf("none open: %v", err)
	}
	const untold = "whether a space is being deleted for good can't be told"
	for text, want := range map[string]string{older: untold, erase: words, "{": untold} {
		intent(data, text)
		if _, err := transferClosedExport(t, data); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
	if err := os.RemoveAll(filepath.Join(data, ".zone", "sequences")); err != nil {
		t.Fatal(err)
	}
	wk := wiki.NewWiki()
	r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
	if err := r.openWiki(wk, transferSpacesEnv(data)); err != nil {
		t.Fatal(err)
	}
	intent(data, erase)
	if err := r.archiveWiki(wk); err == nil || err.Error() != words {
		t.Errorf("begun while the copy is made: %v", err)
	}
}

// Of a removed user's folders the export's refusal says who can delete
// them; of others it doesn't.
func TestExportSaysWhoDeletesARemovedUsersSpaces(t *testing.T) {
	const words = "An admin can delete a removed user's spaces for good under Closed"
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{".zone/config": "[user carol]\npassword = " + people.HashPassword("p") + "\n"})
	if _, err := transferClosedExport(t, data); err == nil || !strings.Contains(err.Error(), "~/alice/home") || !strings.Contains(err.Error(), words) {
		t.Errorf("a removed user's: %v", err)
	}
	data = transferSpacesWiki(t, nil)
	if err := os.Remove(filepath.Join(data, filepath.FromSlash(people.SpaceFileName("dev")))); err != nil {
		t.Fatal(err)
	}
	if _, err := transferClosedExport(t, data); err == nil || strings.Contains(err.Error(), words) {
		t.Errorf("a space without its file: %v", err)
	}
}

// transferRunning: a Zonewiki running on the wiki in data, what has no
// repository there not made yet.
func transferRunning(t *testing.T, data string) *wiki.Wiki {
	t.Helper()
	wk := wiki.NewWiki()
	c, err := wk.Store.LoadWiki(transferSpacesEnv(data))
	if err != nil {
		t.Fatal(err)
	}
	if err := wk.Store.TakeFolder(c); err != nil {
		t.Fatal(err)
	}
	wk.Store.Cfg.Caps.History = true
	s, err := store.SettingsIn(data)
	if err != nil {
		t.Fatal(err)
	}
	storetest.StartUnmade(t, wk.Store, s)
	t.Cleanup(wk.Settle)
	return wk
}

// transferChanges: what a running Zonewiki does to the spaces of the
// wiki transferChangesWiki makes while an export is made of it.
var transferChanges = map[string]func(t *testing.T, wk *wiki.Wiki) error{
	"a space's repository": func(t *testing.T, wk *wiki.Wiki) error {
		storetest.StartStores(t, wk.Store, wk.Store.Settings())
		wk.Access.PageStore()
		text := "# First\n"
		wikitest.LandTexts(t, wk, "alice", "First", map[string]*string{"empty/first.md": &text})
		return nil
	},
	"a new private space": func(t *testing.T, wk *wiki.Wiki) (err error) {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err = wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "Journal")
		})
		return err
	},
}

// A space that came, or got its repository and a page, while the copy is made
// makes the export refuse, though its operation is finished and has left
// nothing open: the archive would hold its
// file without its pages. The operations are a running Zonewiki's own, between
// the export's repositories and its spaces' files.
func TestExportRefusesSpacesChangedMeanwhile(t *testing.T) {
	for name, change := range transferChanges {
		t.Run(name, func(t *testing.T) {
			data := transferSpacesWiki(t, nil)
			transferSpacesWrite(t, data, map[string]string{
				people.SpaceFileName("dev"): "title = Dev\nmembers = alice:owns\n", people.SpaceFileName("empty"): "title = E\nmembers = alice:owns\n"})
			running, wk := transferRunning(t, data), wiki.NewWiki()
			r, _ := exportOptions([]string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, io.Discard, io.Discard)
			for _, step := range []func() error{
				func() error { return r.openWiki(wk, transferSpacesEnv(data)) }, func() error { return r.destination(wk) },
				func() error { return r.makeTmp(wk) }, func() error { return r.cloneWiki(wk) },
				func() error { return change(t, running) },
			} {
				if err := step(); err != nil {
					t.Fatal(err)
				}
			}
			if open, err := running.Store.SpaceUnderway(); open || err != nil {
				t.Fatalf("not finished: %v, %v", open, err)
			}
			if err := r.addUserFiles(wk); err == nil || !strings.HasPrefix(err.Error(), "The spaces changed while the copy was made") {
				t.Errorf("the export goes on: %v", err)
			}
			if _, err := transferClosedExport(t, data); err != nil {
				t.Errorf("exported again: %v", err)
			}
		})
	}
}

// A space Zonewiki made a repository for (.zone/repos) whose folder is
// away is never exported as its file alone, closed or open: refused and
// named. One never written in and one deleted for good miss nothing.
func TestExportRefusesASpaceWhoseFolderIsAway(t *testing.T) {
	for _, folder := range []string{"dev", "~/alice/shed", "~/alice/home"} {
		data := transferClosedWiki(t)
		if err := os.Rename(filepath.Join(data, filepath.FromSlash(folder)), filepath.Join(t.TempDir(), "away")); err != nil {
			t.Fatal(err)
		}
		if _, err := transferClosedExport(t, data); err == nil || !strings.HasPrefix(err.Error(), folder+": ") {
			t.Errorf("%s away: %v", folder, err)
		} else if !strings.Contains(err.Error(), "take the space's line out of that file") {
			t.Errorf("%s away: no way out for who removed it: %v", folder, err)
		}
		// Done as said: a space never written in, in the wiki imported too.
		list := filepath.Join(data, ".zone", store.ReposListName)
		b, err := os.ReadFile(list)
		if err != nil {
			t.Fatal(err)
		}
		lines := slices.DeleteFunc(strings.SplitAfter(string(b), "\n"), func(l string) bool { return strings.HasPrefix(l, folder+"\t") })
		if err := os.WriteFile(list, []byte(strings.Join(lines, "")), 0o600); err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(t.TempDir(), "w")
		if err := transferSpacesImport(t, transferSpacesExport(t, data), to); err != nil {
			t.Fatalf("%s, its line taken out: %v", folder, err)
		}
		if _, err := os.Stat(filepath.Join(to, filepath.FromSlash(folder))); err == nil {
			t.Errorf("%s, its line taken out: there again", folder)
		}
		if _, err := transferClosedExport(t, to); err != nil {
			t.Errorf("%s, its line taken out: the wiki imported: %v", folder, err)
		}
	}
	data := transferClosedWiki(t)
	transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("empty"): "title = E\n"})
	transferReposListed(t, data, "gone")
	if _, err := transferClosedExport(t, data); err != nil {
		t.Errorf("a space never written in, one deleted: %v", err)
	}
}

// A space whose repository is made between the export's reading of the stores and
// its look at the spaces' list isn't left out: the export refuses.
func TestExportRefusesASpaceMadeAsItBegins(t *testing.T) {
	data := transferSpacesWiki(t, nil)
	transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("empty"): "title = E\nmembers = alice:owns\n"})
	running := transferRunning(t, data)
	repos, err := exportRepos(running)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := listedRepos(running, repos); err != nil {
		t.Errorf("before: %v", err)
	}
	if err := transferChanges["a space's repository"](t, running); err != nil {
		t.Fatal(err)
	}
	if _, err := listedRepos(running, repos); err == nil || !strings.HasPrefix(err.Error(), "The spaces changed as the export began (empty ") {
		t.Errorf("after: %v", err)
	}
}

// A tombstone too big for an archive refuses the export, as one that can't
// be read does, one that can't be told from a tombstone too: left out, its
// space's name would be free. Another space's
// file that big is left out with a word.
func TestExportRefusesATombstoneTooBig(t *testing.T) {
	data := transferClosedWiki(t)
	big := strings.Repeat("# "+strings.Repeat("x", 1022)+"\n", 1025)
	for text, refused := range map[string]bool{"ended = erased\nlists = attic\n": true, "ended = erased\nli\n": true, "ended = erased\nlists = a,,b\n": true, // a tombstone all the same
		"lists = a,,b\n": false, strings.Repeat(" ", len(big)): true, "title = Gone\n": false} {
		if strings.TrimSpace(text) != "" {
			text += big
		}
		transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("gone"): text})
		_, err := transferClosedExport(t, data)
		if refused != (err != nil) || refused && !strings.Contains(err.Error(), ".zone/spaces/gone can't be read") {
			t.Errorf("%q: %v", text[:20], err)
		}
	}
}

// Without a settings file, or without users in it, the export refuses the
// repository of a space, as the import would; with main's alone it says
// which spaces' files an import leaves out, and one deleted for good still
// has its name taken there.
func TestExportWithoutUsersSaysWhatStaysBehind(t *testing.T) {
	for name, config := range map[string]string{"no settings file": "", "no users": "locale = de\n"} {
		t.Run(name, func(t *testing.T) {
			data := transferSpacesWiki(t, nil)
			if err := os.RemoveAll(filepath.Join(data, "~")); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(data, ".zone", "config")); err != nil {
				t.Fatal(err)
			}
			transferSpacesWrite(t, data, map[string]string{people.SpaceFileName("gone"): "ended = erased\n", people.SpaceFileName("empty"): "ended = yes\n"})
			if config != "" {
				transferSpacesWrite(t, data, map[string]string{".zone/config": config})
			}
			if _, err := transferClosedExport(t, data); err == nil || !strings.Contains(err.Error(), "the archive's repository dev is of the space dev") {
				t.Errorf("the export: %v", err)
			}
			for _, path := range []string{filepath.Join(data, "dev"), filepath.Join(data, filepath.FromSlash(people.SpaceFileName("dev")))} {
				if err := os.RemoveAll(path); err != nil {
					t.Fatal(err)
				}
			}
			file, to := filepath.Join(t.TempDir(), "w.tar.gz"), filepath.Join(t.TempDir(), "w")
			var said, warned bytes.Buffer
			r, _ := exportOptions([]string{"--output", file}, &said, &warned)
			if err := exportWiki(wiki.NewWiki(), r, transferSpacesEnv(data)); err != nil {
				t.Fatal(err)
			}
			if got := warned.String(); !strings.Contains(got, "the file of the space empty") || strings.Contains(got, "gone") {
				t.Errorf("said to stay behind: %q", got)
			}
			if got := said.String(); strings.Contains(got, "who is in each space") || strings.Contains(got, "closed") {
				t.Errorf("said to come along: %q", got)
			}
			if err := transferSpacesImport(t, file, to); err != nil {
				t.Fatalf("import: %v", err)
			}
			if names := folderNames(t, filepath.Join(to, ".zone", "spaces")); len(names) != 1 || names[0] != "gone" {
				t.Errorf("spaces' files there: %q", names)
			}
		})
	}
}
