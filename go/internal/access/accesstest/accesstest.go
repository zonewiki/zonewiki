// Package accesstest is the one copy of the helpers the tests of the wiki's
// layers (shared, pages, tasks, content) set their wiki up with: pages
// landed or put there by hand, users and groups, spaces' files, settings.
// Each takes the *access.Access the layer's own type embeds (cn.Access), so
// it serves every layer above access; none makes a wiki, and one that can't
// do what it says fails the test.
//
// Only tests import it, and only those layers' (layers, go/layers_guard_test.go):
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
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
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

// HeadSHA: the commit the main space's repository is at
// (storetest.HeadSHA); another space's is storetest.HeadSHA's with its key.
func HeadSHA(t testing.TB, ac *access.Access) string {
	t.Helper()
	return storetest.HeadSHA(t, ac.Store, place.MainSpaceName)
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

// PutFile writes data at rel in the wiki, its folders made (by hand in
// the store too, where it isn't git: Mirror).
func PutFile(t testing.TB, ac *access.Access, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o666); err != nil {
		t.Fatal(err)
	}
	Mirror(t, ac, rel) // and in the store, where it isn't git
}

// WritePage puts a page "# P" at rel, as PutFile does.
func WritePage(t testing.TB, ac *access.Access, rel string) {
	t.Helper()
	PutFile(t, ac, rel, []byte("# P\n"))
}

// Groups: users as "name" or "name:group,group", and the groups made of
// groups (group → what it includes), as a settings file would give them;
// each group's folder its people's, as a space's file of @<group>:writes
// makes it (WriteGroupSpaces).
func Groups(t testing.TB, ac *access.Access, includes map[string][]string, users ...string) {
	t.Helper()
	s := ac.Settings()
	s.Users, s.Includes = map[string]*people.User{}, includes
	for _, u := range users {
		name, groups, _ := strings.Cut(u, ":")
		s.Users[name] = &people.User{Name: name}
		if groups != "" {
			s.Users[name].Groups = strings.Split(groups, ",")
		}
	}
	s.JoinGroups()
	if err := ac.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	storetest.StartStores(t, ac.Store, ac.Settings()) // a user's own space, which no space's file makes
}

// Users: the wiki's users are names, in no group, each one's own space a
// store.
func Users(t testing.TB, ac *access.Access, names ...string) {
	t.Helper()
	ac.Settings().Users = map[string]*people.User{}
	for _, n := range names {
		ac.Settings().Users[n] = &people.User{Name: n}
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
	if err := ac.WriteGroupSpaces(s); err != nil {
		t.Fatal(err)
	}
	storetest.StartStores(t, ac.Store, s) // puts s in effect, and its stores read by it
	return path
}
