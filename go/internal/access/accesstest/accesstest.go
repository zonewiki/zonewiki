// Package accesstest is the one copy of the helpers the tests of the wiki's
// layers (shared, pages, tasks, content; of the layers above them
// WriteGroupSpaces alone) set their wiki up with: pages
// landed or put there by hand, users and groups, spaces' files, settings;
// and read it back with (readback.go).
// Each takes the *access.Access the layer's own type embeds (cn.Access), so
// it serves every layer above access; none makes a wiki, and one that can't
// do what it says fails the test.
//
// Only tests import it, and only those layers' (layers, go/guards/layers_guard_test.go):
// it writes past every check of who may.
package accesstest

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// Land: texts (rel to text; a nil *string removes) landed as user's
// version with message through the wiki's store, whichever keeps it: a
// test's setup of pages as Zonewiki writes them (wikitest.LandTexts), in
// place of files written on disk and committed by path. Returns the
// version's id.
func Land[S string | *string](t testing.TB, ac *access.Access, user, message string, texts map[string]S) string {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		w := storage.Write{Rel: rel}
		switch v := any(texts[rel]).(type) {
		case string:
			w.Text = &v
		case *string:
			w.Text = v
		}
		writes = append(writes, w)
	}
	ac.PageStore() // opens the pages, which a Landing of Writes lands in
	id, err := ac.Land(store.Landing{User: user, Message: commitwords.Subject(message), Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// LandEdit: rel's text landed by user ("Edit <rel>"), as a draft or as a
// version.
func LandEdit(t testing.TB, ac *access.Access, user, rel, text string, draft bool) {
	t.Helper()
	l := store.Landing{User: user, Message: commitwords.Subject("Edit " + rel), Draft: draft, Writes: []storage.Write{{Rel: rel, Text: &text}}}
	if _, err := ac.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// LandDraft: user's draft of rel with text, landed through the wiki's
// store ("Save <rel>": a write that places its text and commits it later).
func LandDraft(t testing.TB, ac *access.Access, user, rel, text string) {
	t.Helper()
	ac.PageStore()
	if _, err := ac.Land(store.Landing{User: user, Message: commitwords.Subject("Save " + rel), Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// ByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written in (or removed from) the wiki's folder on
// git, or landed in the SQLite store's database by hand.
func ByHand(t testing.TB, ac *access.Access, rel string, text *string) {
	t.Helper()
	if storetest.KeptWhole() {
		LandByHand(t, ac, "", "", []storage.Write{{Rel: rel, Text: text}})
		return
	}
	p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if text == nil {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(*text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// ByHandAt: text put at path (absolute) as a hand does it.
func ByHandAt(t testing.TB, ac *access.Access, path, text string) {
	t.Helper()
	ByHand(t, ac, Rel(ac, path), &text)
}

// EditOnNextCommit: the file at path (absolute) put with text by hand once,
// when the next commit is made (inside an operation, after its reads), its
// folder made where it isn't there.
func EditOnNextCommit(t testing.TB, ac *access.Access, path, text string) {
	t.Helper()
	was, done := ac.Committed, false
	ac.Committed = func(c store.Commit) {
		was(c)
		if !done {
			done = true
			ByHandAt(t, ac, path, text)
		}
	}
}

// LandByHand: writes landed in the SQLite store's database through a
// handle of its own, no hook told (wikitest.ByHand's way), as user's
// version with message ("": "By hand"; any name, an upload too, a move by
// From); the version's id ("" for no writes).
func LandByHand(t testing.TB, ac *access.Access, user, message string, writes []storage.Write) string {
	t.Helper()
	return LandByHandAs(t, ac, user, "", message, writes)
}

// LandByHandAs: LandByHand with the author's address email, as a hand
// committing as "user <email>" gives it.
func LandByHandAs(t testing.TB, ac *access.Access, user, email, message string, writes []storage.Write) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := storetest.OpenerInUse().Open(filepath.Join(ac.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if len(writes) == 0 {
		return ""
	}
	if message == "" {
		message = "By hand"
	}
	l, err := s.Land(context.Background(), storage.Landing{User: user, Email: email, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return string(l.Version)
}

// Mirror: the files at rels (paths from the wiki's folder) as the test
// wrote them on disk, taken into the wiki's store as a hand does it:
// nothing more on git, which reads the disk; on the SQLite store each
// landed by hand, the file there now or gone. A hidden one (.zone, .git)
// stays on disk alone.
func Mirror(t testing.TB, ac *access.Access, rels ...string) {
	t.Helper()
	if !storetest.KeptWhole() {
		return
	}
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		if strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			continue // Zonewiki's and git's own (.zone, .git), on disk on every store
		}
		w := storage.Write{Rel: rel}
		if b, err := os.ReadFile(filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))); err == nil {
			text := string(b)
			w.Text = &text
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		writes = append(writes, w)
	}
	LandByHand(t, ac, "", "", writes)
}

// WriteOnDisk: the file rel holds text on disk, its folders made; its path.
// The store has it on git alone (PutFile: on every store).
func WriteOnDisk(t testing.TB, ac *access.Access, rel, text string) string {
	t.Helper()
	path := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

// PutFile writes data at rel in the wiki, its folders made (by hand in
// the store too, where it isn't git: Mirror).
func PutFile(t testing.TB, ac *access.Access, rel string, data []byte) {
	t.Helper()
	WriteOnDisk(t, ac, rel, string(data))
	Mirror(t, ac, rel)
}

// WritePage puts a page "# P" at rel, as PutFile does.
func WritePage(t testing.TB, ac *access.Access, rel string) {
	t.Helper()
	PutFile(t, ac, rel, []byte("# P\n"))
}

// WritePages: pages "# P" at these slugs.
func WritePages(t testing.TB, ac *access.Access, slugs ...string) {
	t.Helper()
	for _, s := range slugs {
		WritePage(t, ac, s+".md")
	}
}

// WritePageSaying writes a page that says what (each change another), on
// disk alone; its path.
func WritePageSaying(t testing.TB, ac *access.Access, rel, what string) string {
	t.Helper()
	return WriteOnDisk(t, ac, rel, "# P\n\n"+what+"\n")
}

// WriteFiles writes each path's text (path, text, path, text …) into the
// wiki, and commits them when message is given.
func WriteFiles(t testing.TB, ac *access.Access, message string, files ...string) {
	t.Helper()
	var paths []string
	for i := 0; i+1 < len(files); i += 2 {
		paths = append(paths, WriteOnDisk(t, ac, files[i], files[i+1]))
	}
	if message == "" {
		return
	}
	if err := Commit(t, ac, "", message, paths...); err != nil {
		t.Fatal(err)
	}
	for _, p := range paths {
		if storetest.KeptWhole() { // in the store now: none left on disk, which it takes for a hand's files
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Commit: Land of the files at paths (absolute; a folder: every file in it
// but hidden ones and the store's database) as the test wrote them on
// disk: on git that commit; on the SQLite store, which can't land files
// written on disk, their texts landed through it as user's version with
// message (Land's way), one whose file is gone removed; the files that
// aren't pages by hand (Mirror).
func Commit(t testing.TB, ac *access.Access, user, message string, paths ...string) error {
	if !storetest.KeptWhole() {
		_, err := ac.Land(store.Landing{User: user, Message: commitwords.Subject(message), Paths: paths})
		return err
	}
	var writes []storage.Write
	var files []string
	for _, p := range paths {
		err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			rel := Rel(ac, path)
			switch {
			case errors.Is(err, fs.ErrNotExist) && path == p:
				writes = append(writes, storage.Write{Rel: rel})
				return nil
			case err != nil:
				return err
			case path != ac.Cfg.Data && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), store.DBName)):
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			case d.IsDir():
				return nil
			}
			if strings.Contains("/"+rel, "/_assets/") {
				files = append(files, rel) // an upload: landed by hand, as Zonewiki's Writes take no upload
				return nil
			}
			b, err := os.ReadFile(path)
			writes = append(writes, storage.Write{Rel: rel, Text: plaintest.TextPtr(string(b))})
			return err
		})
		if err != nil {
			return err
		}
	}
	Mirror(t, ac, files...)
	if len(writes) == 0 {
		return nil
	}
	ac.PageStore()
	_, err := ac.Land(store.Landing{User: user, Message: commitwords.Subject(message), Writes: writes})
	return err
}

// CommitPage changes a page to say msg and commits it as user's; its path.
func CommitPage(t testing.TB, ac *access.Access, rel, user, msg string) string {
	t.Helper()
	if storetest.KeptWhole() {
		Land(t, ac, user, msg, map[string]string{rel: "# P\n\n" + msg + "\n"})
		return filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	}
	path := WritePageSaying(t, ac, rel, msg)
	if err := Commit(t, ac, user, msg, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// CommitInMain: main's file, a page of its name, committed by Zonewiki for
// user ("": for itself).
func CommitInMain(t testing.TB, ac *access.Access, user, msg, file string) {
	t.Helper()
	storetest.Commit(t, ac.Store, user, msg, WriteOnDisk(t, ac, "main/"+file, "# "+file+"\n"))
}

// GitCommitInMain: the files (named inside main), each a page of its name,
// added and committed there with git, as a hand does; author "": the
// repository's own, Zonewiki's.
func GitCommitInMain(t testing.TB, ac *access.Access, author, msg string, files ...string) {
	t.Helper()
	for _, f := range files {
		WriteOnDisk(t, ac, "main/"+f, "# "+f+"\n")
	}
	args := []string{"commit", "-q", "-m", msg}
	if author != "" {
		args = append(args, "--author", author)
	}
	for _, a := range [][]string{append([]string{"add", "-f", "--"}, files...), args} {
		if r := storetest.GitIn(t, ac.Store, "main", a...); r.Code != 0 {
			t.Fatalf("git %v: %s", a, r.Stderr)
		}
	}
}

// GitRefuses: on git's store, the wiki's git refuses a landing's commit
// when refuse says so, as a commit hook did before Zonewiki's git ran no
// hook: stopped at the commit step (Store.Steps), its files placed and left
// uncommitted. Nothing on another store.
func GitRefuses(t testing.TB, ac *access.Access, refuse func(store.Landing) bool) {
	t.Helper()
	if storetest.KeptWhole() {
		return
	}
	ac.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && refuse(l) {
			return errors.New("refused by the commit step")
		}
		return nil
	}
	t.Cleanup(func() { ac.Steps = nil })
}

// SequenceNoteLost: the next change across stores ends after its part that
// writes rel, in place: that can't be noted in its record, which can't be
// read back either (a folder of its name in its place), or is gone
// (skipped where the folder's mode doesn't stop the test).
func SequenceNoteLost(t testing.TB, ac *access.Access, rel string, gone bool) {
	t.Helper()
	if gone && !modetest.FolderModeHolds(t) {
		t.Skip("this process writes past a folder's mode")
	}
	ac.Steps = func(step store.Step, l store.Landing) error {
		records, err := filepath.Glob(filepath.Join(ac.StatePath("sequences"), "*", "intent.json"))
		if step != store.StepCommit || len(records) == 0 || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == rel }) {
			return err
		}
		ac.Steps = nil
		for _, r := range records {
			err = errors.Join(err, os.Remove(r))
			if !gone {
				err = errors.Join(err, os.MkdirAll(filepath.Join(r, "x"), 0o700))
				continue
			}
			dir := filepath.Dir(r) // not to be written into: the note would make the record again
			err = errors.Join(err, os.Chmod(dir, 0o500))
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		}
		return err
	}
}

// MakeOld: rel's file in the wiki made older than a start an hour ago, as
// a write a kill cut off before that start left it.
func MakeOld(t testing.TB, ac *access.Access, rel string) {
	t.Helper()
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel)), old, old); err != nil {
		t.Fatal(err)
	}
}

// LockFolder: dir (a rel) set to mode for the test (0: EACCES on a look
// into it; 0o555: on a write into it), given back after it. Skips where
// the mode doesn't stop the test (root without the cap drop).
func LockFolder(t testing.TB, ac *access.Access, dir string, mode os.FileMode) {
	t.Helper()
	path := filepath.Join(ac.Cfg.Data, filepath.FromSlash(dir))
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o777) })
	switch mode {
	case 0:
		if _, err := os.ReadDir(path); err == nil {
			t.Skip("the folder can still be read (root without the cap drop)")
		}
	case 0o555:
		if f, err := os.CreateTemp(path, ".probe-"); err == nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
			t.Skip("the folder can still be written (root without the cap drop)")
		}
	}
}

// Groups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them,
// each user an editor, as it gives one with no role;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces).
func Groups(t testing.TB, ac *access.Access, includes map[string][]string, users ...string) {
	t.Helper()
	s := ac.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name, Role: people.RoleEditor}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	WriteGroupSpaces(t, ac, s)
	storetest.StartStores(t, ac.Store, ac.Settings()) // a user's own space, which no space's file makes
}

// WriteGroupSpaces: a space's file for each group the settings s name that has
// none: @<group>:writes and the group's owners as its owners, so each group's
// folder is its people's, as when a group was its folder's one member; each
// with its line in .zone/spaces.log, by Zonewiki. A group whose name is no
// space's (main, admins) gets none; an owner called everyone or admins, which
// a member list reads as the word, or who is no user of s, is left out.
func WriteGroupSpaces(t testing.TB, ac *access.Access, s *people.Settings) {
	t.Helper()
	for _, g := range access.KnownGroups(s) {
		if !place.SpaceName(g) {
			continue
		}
		if _, err := os.Stat(ac.StatePath(people.SpaceFilesDir, g)); !errors.Is(err, os.ErrNotExist) {
			continue
		}
		entries := []people.SpaceEntry{{Who: "@" + g, Role: people.SpaceWrites}}
		for _, o := range s.Owners[g] {
			e, ok := people.ParseSpaceEntry(o + ":owns")
			if ok && !people.UserNameKept(o) && s.Users[o] != nil && !slices.Contains(entries, e) {
				entries = append(entries, e)
			}
		}
		if err := ac.SetSpaceMembers("", g, entries); err != nil {
			t.Fatal(err)
		}
	}
}

// Users: the wiki's users are names, in no group, each an editor, as a
// settings file gives a user with no role, and each one's own space a
// store.
func Users(t testing.TB, ac *access.Access, names ...string) {
	t.Helper()
	ac.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		ac.Settings().Users[n] = &people.User{Name: n, Role: people.RoleEditor}
	}
	storetest.StartStores(t, ac.Store, ac.Settings())
}

// WriteSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up.
func WriteSpace(t testing.TB, ac *access.Access, name, text string) {
	t.Helper()
	p := ac.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	ac.TakeSpacesNow()
}

// TakeConfig: the settings file text written into the wiki ("": the one
// there) and taken as a start takes it, with a space's file for each group
// it names (WriteGroupSpaces); the settings file's path.
func TakeConfig(t testing.TB, ac *access.Access, text string) string {
	t.Helper()
	path := ac.ConfigPath()
	if text != "" {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	WriteGroupSpaces(t, ac, s)
	storetest.StartStores(t, ac.Store, s) // puts s in effect, and its stores read by it
	return path
}
