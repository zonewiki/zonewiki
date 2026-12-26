package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A wiki this start makes (--init on a folder of files, or a new wiki's
// start on an empty one) with users in its settings is named in the same
// start (NameNow), as one in format 0 was before the format file came
// first: its main space's first list is written. So does its
// next start, as long as no naming ended (the format file says so);
// once one did (NoteFormat), it is Named.
func TestMadeWikiWithUsersIsNamedNow(t *testing.T) {
	t.Parallel()
	for _, files := range [][]string{{"notes.md"}, {"main/plans.md"}, nil} {
		st := initFolderStore(t, files...)
		withUsers(t, st, "alice")
		if err := st.InitFolder(func(string) (bool, bool) { return true, true }); err != nil {
			t.Fatal(err)
		}
		if err := st.TakeFolder(st.Cfg); err != nil {
			t.Fatal(err)
		}
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatal(err)
		}
		if kind, err := st.StartKind(); kind != NameNow || err != nil {
			t.Errorf("%v: StartKind %v, %v; want NameNow", files, kind, err)
		}
		// Never started: the next start's store, on the folder before that start.
		again, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { settleStore(again) })
		again.Cfg = st.Cfg
		withUsers(t, again, "alice")
		if err := again.TakeFolder(again.Cfg); err != nil {
			t.Fatal(err)
		}
		if err := again.StartFolder(again.Settings()); err != nil {
			t.Fatal(err)
		}
		if kind, err := again.StartKind(); kind != NameNow || err != nil {
			t.Errorf("%v: the next start's StartKind %v, %v; want NameNow", files, kind, err)
		}
		if err := again.NoteFormat(); err != nil {
			t.Fatal(err)
		}
		if kind, err := again.StartKind(); kind != Named || err != nil {
			t.Errorf("%v: StartKind once named %v, %v; want Named", files, kind, err)
		}
	}
}

// A wiki --init made earlier that lost its format file and its guard,
// started again with --init (ZONE_INIT=1 left in .env), is not made by
// this start (with the guard alone there, --init refuses it):
// --init writes the file back and the start reads the wiki as named
// (Named). Neither refused for a user's commit in
// main nor named again where main has none (its first list written
// over a main that had none would open it to everyone).
func TestMadeWikiNotForAFormatFileLost(t *testing.T) {
	t.Parallel()
	for _, userCommit := range []bool{true, false} {
		st := initFolderStore(t, "notes.md")
		if err := st.InitFolder(func(string) (bool, bool) { return true, true }); err != nil {
			t.Fatal(err)
		}
		if err := st.TakeFolder(st.Cfg); err != nil {
			t.Fatal(err)
		}
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatal(err)
		}
		if userCommit {
			main := st.repoOf(mainStore)
			if err := os.WriteFile(filepath.Join(main.dir(), "idea.md"), []byte("# Idea\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"add", "idea.md"}, {"commit", "-q", "-m", "Idea", "--author=alice <alice@zone>"}} {
				if r := main.RunGit(args...); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			}
		}
		if err := os.Remove(st.FormatPath()); err != nil {
			t.Fatal(err)
		}
		if err := st.InitFolder(func(string) (bool, bool) { return true, true }); err == nil || !strings.Contains(err.Error(), "write 4 into") {
			t.Errorf("--init beside the guard: %v, want refused", err) // whether it was named went with the file
		}
		if err := os.Remove(filepath.Join(st.Cfg.Data, OldFormatFileName)); err != nil {
			t.Fatal(err)
		}
		// Never started: the next start's store, on the folder before that start.
		again, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { settleStore(again) })
		again.Cfg = st.Cfg
		withUsers(t, again, "alice")
		if err := again.InitFolder(func(string) (bool, bool) { return true, true }); err != nil {
			t.Fatal(err)
		}
		if err := again.TakeFolder(again.Cfg); err != nil {
			t.Fatal(err)
		}
		if err := again.StartFolder(again.Settings()); err != nil {
			t.Fatal(err)
		}
		if kind, err := again.StartKind(); kind != Named || err != nil {
			t.Errorf("a user's commit %v: StartKind %v, %v; want Named", userCommit, kind, err)
		}
	}
}
