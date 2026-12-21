package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// A page in a listed store not made yet has no draft (the zero
// Unversioned, no error: nothing of it is written), so the editor's
// open and a first write ask it as of any new page (check F6, T02); a
// page in a store no list names keeps "who wrote it can't be told", as
// does one under a registry that can't judge.
func TestUnmadeDoorsDraft(t *testing.T) {
	st := firstWriteStore(t, true)
	for _, rel := range []string{"plans/p.md", "~/carol/home/index.md", "~/alice/journal/x.md"} {
		if d, err := st.Draft(rel); err != nil || len(d.Writers) != 0 || !d.Since.IsZero() {
			t.Errorf("Draft(%s): %+v, %v; want none", rel, d, err)
		}
		if w, err := st.Writer(rel); err != nil || w != "" {
			t.Errorf("Writer(%s): %q, %v", rel, w, err)
		}
	}
	for _, rel := range []string{"ops/p.md", "~/bob/home/x.md"} {
		if _, err := st.Draft(rel); err == nil {
			t.Errorf("Draft(%s), on no list: no error", rel)
		}
	}
	st.Current.Store(&Settings{Users: map[string]*User{"alice": {Name: "alice"}}}) // no spaces' files read
	if _, err := st.Draft("plans/p.md"); err == nil {
		t.Error("Draft(plans/p.md), the spaces' files not read: no error")
	}
}

// unmadePath's refusals not reached by part 1's tests (review 1, L3): a
// user's spaces' files that can't be listed, the wiki's folder that
// can't be resolved, a part of the way that can't be looked at: each an
// error, never ErrNotExist, never a folder, nothing made.
func TestUnmadeDoorsPathRefusals(t *testing.T) {
	st := firstWriteStore(t, true)
	unread := func(key string) {
		t.Helper()
		if got, err := st.unmadePath(storage.StoreKey(key)); err == nil || errors.Is(err, storage.ErrNotExist) || got != "" {
			t.Errorf("unmadePath(%s): %q, %v; want an error", key, got, err)
		}
	}
	alice := filepath.Join(st.StatePath(people.SpaceFilesDir), "~alice")
	if err := os.Chmod(alice, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(alice, 0o777) })
	if _, err := os.ReadDir(alice); err == nil {
		t.Skip("a folder without permissions is read here (root with CAP_DAC_OVERRIDE)")
	}
	good := st.Settings()
	st.Current.Store(good.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), good.Spaces())))
	unread("~/alice/somename")
	if err := os.Chmod(alice, 0o777); err != nil {
		t.Fatal(err)
	}
	st.Current.Store(good)

	tilde := filepath.Join(st.Cfg.Data, "~")
	if err := os.Mkdir(tilde, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(tilde, 0o777) })
	unread("~/carol/home")
	if err := os.Chmod(tilde, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(tilde); err != nil {
		t.Fatal(err)
	}

	data := st.Cfg.Data
	st.repos.Lock()
	st.Cfg.Data = filepath.Join(data, "gone", "data")
	st.repos.Unlock()
	unread("plans")
	st.repos.Lock()
	st.Cfg.Data = data
	st.repos.Unlock()
	for _, key := range []string{"plans", "~/carol/home", "~/alice/somename"} {
		unmadePathNothingMade(t, st, key)
	}
}
