package store

import (
	"os"
	"path/filepath"
	"testing"
)

// AdoptSwitchKey (adoptSwitchKeyIn) names the key only of a journal in its switch (check
// F2); no journal and one in its stage name none; a journal that can't be
// read, lacks its key or says a step of no adopt's is an error, never
// "none" (an unreadable one fails closed).
func TestAdoptSwitchKeyFailsClosed(t *testing.T) {
	cases := []struct {
		name, text string
		dir        bool
		key        string
		fails      bool
	}{
		{name: "none"},
		{name: "stage", text: `{"key":"barn","step":"stage"}`},
		{name: "switch", text: `{"key":"~/alice/home","step":"switch","n":2}`, key: "~/alice/home"},
		{name: "cut", text: `{"key":`, fails: true},
		{name: "no key", text: `{"step":"switch"}`, fails: true},
		{name: "another step", text: `{"key":"barn","step":"done"}`, fails: true},
		{name: "a folder", dir: true, fails: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := t.TempDir()
			p := filepath.Join(StateDirIn(data), AdoptJournalName)
			if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
				t.Fatal(err)
			}
			var err error
			switch {
			case c.dir:
				err = os.Mkdir(p, 0o700)
			case c.text != "":
				err = os.WriteFile(p, []byte(c.text), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			key, err := adoptSwitchKeyIn(data)
			if key != c.key || (err != nil) != c.fails {
				t.Errorf("%q %v, want %q, fails %v", key, err, c.key, c.fails)
			}
		})
	}
}

// RepoListed: a key on the list is listed, one not on it isn't, and a
// list that can't be read is an error, never "not listed".
func TestRepoListedFailsClosed(t *testing.T) {
	data := t.TempDir()
	st := &Store{Cfg: &Config{Data: data}}
	if err := os.MkdirAll(StateDirIn(data), 0o700); err != nil {
		t.Fatal(err)
	}
	if listed, err := st.RepoListed("barn"); listed || err != nil {
		t.Fatalf("no list: %v %v", listed, err)
	}
	if err := ListRepos(data, false, RepoMade{Key: "barn", How: RepoByAdopt}); err != nil {
		t.Fatal(err)
	}
	if listed, err := st.RepoListed("barn"); !listed || err != nil {
		t.Errorf("barn: %v %v", listed, err)
	}
	if listed, err := st.RepoListed("loft"); listed || err != nil {
		t.Errorf("loft: %v %v", listed, err)
	}
	if err := os.WriteFile(reposListPath(data), []byte("barn\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RepoListed("loft"); err == nil {
		t.Error("a list that can't be read: no error")
	}
}
