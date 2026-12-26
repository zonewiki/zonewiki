package store

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// unfinishedImportTree: every entry under dir, a file with what it holds.
func unfinishedImportTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		text := "a folder"
		if !d.IsDir() {
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			text = "file: " + string(b)
		}
		tree[path] = text
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

// A folder an import didn't finish in is refused in those words before
// any other check speaks of what the import left there, whatever that is:
// by TakeFolder (a start, the commands) and by --init, which moves
// nothing; nothing in the folder is changed. The import that starts over
// takes it (Importing).
func TestAnUnfinishedImportIsToldFirst(t *testing.T) {
	t.Parallel()
	stage := ImportDirName + "/archive/x"
	for name, files := range map[string]map[string]string{
		"the stage alone":            {stage: "x"},
		"main without a history":     {stage: "x", "main/index.md": "# Home\n"},
		"main with a history":        {stage: "x", "main/index.md": "# Home\n", "main/.git/HEAD": "x"},
		"the format file there":      {stage: "x", "main/index.md": "# Home\n", FormatFileName: "4\n"},
		"not named yet":              {stage: "x", FormatFileName: "4 unnamed\n"},
		"an older format":            {stage: "x", OldFormatFileName: "3\n", "a.md": "x"},
		"a history at the top":       {stage: "x", "a.md": "x", ".git/HEAD": "x"},
		"the other store's wiki":     {stage: "x", DBName: "x", "a.md": "x"},
		"a users' folder, no format": {stage: "x", "~/alice/home/a.md": "x"},
	} {
		t.Run(name, func(t *testing.T) {
			// A raw store: a folder before its start, which an import didn't finish in.
			st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { settleStore(st) })
			dir := t.TempDir()
			for rel, text := range files {
				path := filepath.Join(dir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(text), 0o666); err != nil {
					t.Fatal(err)
				}
			}
			before := unfinishedImportTree(t, dir)
			c := *st.Cfg
			c.Data, c.Init = dir, true
			told := func(way string, err error) {
				t.Helper()
				if err == nil || !strings.HasPrefix(err.Error(), "an import didn't finish in "+dir) || !strings.Contains(err.Error(), "Run zonewiki import again") {
					t.Errorf("%s: %v, want the unfinished import told", way, err)
				}
			}
			told("TakeFolder", st.TakeFolder(&c))
			if openStore == nil { // a store that keeps a wiki whole has no --init of its own
				told("--init", st.InitFolder(func(string) (bool, bool) { t.Error("asked to move files"); return true, true }))
			}
			if after := unfinishedImportTree(t, dir); !maps.Equal(before, after) {
				t.Errorf("the folder changed: %v, was %v", after, before)
			}
		})
	}
}

// Only a folder without .zone-import/ holds no unfinished import: where
// it can't be looked for (here the wiki's folder is a file), the folder
// is refused with the reason, never taken as whole.
func TestAnUnfinishedImportThatCantBeLookedForRefuses(t *testing.T) {
	t.Parallel()
	// A raw store: a folder before its start, which an import didn't finish in.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	c := *st.Cfg
	c.Data = filepath.Join(t.TempDir(), "wiki")
	c.Init = true
	st.Cfg = &c
	if err := st.UnfinishedImport(); err != nil {
		t.Errorf("no folder yet: %v", err)
	}
	if err := os.WriteFile(c.Data, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	ways := map[string]error{"UnfinishedImport": st.UnfinishedImport(), "TakeFolder": st.TakeFolder(&c)}
	if openStore == nil {
		ways["--init"] = st.InitFolder(func(string) (bool, bool) { t.Error("asked to move files"); return true, true })
	}
	for way, err := range ways {
		if err == nil || !strings.Contains(err.Error(), ImportDirName+" can't be looked for in "+c.Data) || !strings.Contains(err.Error(), "not a directory") {
			t.Errorf("%s: %v, want refused with the reason", way, err)
		}
	}
}
