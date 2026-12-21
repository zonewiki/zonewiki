package store

import (
	"testing"
)

// A wiki this start makes (--init on a folder of files, or a new wiki's
// start on an empty one) with users in its settings is named in the same
// start (NameNow), as one in format 0 was before the format file came
// first: its main space's first list is written. A wiki in format 4
// with users that the start didn't make is named already (Named), and
// so is the same wiki at its next start.
func TestMadeWikiWithUsersIsNamedNow(t *testing.T) {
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
		again := testStore(t, nil)
		again.Cfg = st.Cfg
		withUsers(t, again, "alice")
		if err := again.TakeFolder(again.Cfg); err != nil {
			t.Fatal(err)
		}
		if err := again.StartFolder(again.Settings()); err != nil {
			t.Fatal(err)
		}
		if kind, err := again.StartKind(); kind != Named || err != nil {
			t.Errorf("%v: the next start's StartKind %v, %v; want Named", files, kind, err)
		}
	}
}
