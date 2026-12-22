//go:build unix

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatLastChangeCommit changes rel in dir and commits it by author
// (name and address), msg its message.
func formatLastChangeCommit(t *testing.T, dir, rel, author, msg string) {
	t.Helper()
	formatFrameWrite(t, dir, rel, "# P\n\n"+msg+"\n")
	formatFrameGit(t, dir, "add", "--", rel)
	formatFrameGit(t, dir, "commit", "-q", "--author", author, "-m", msg, "--", rel)
}

// formatLastChangeOld: rel's last commit in the old history as git log
// says it, read as the pages read a commit (LastCommitOf).
func formatLastChangeOld(t *testing.T, dir, rel string) history.LastChange {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%H%x00%an%x00%ae%x00%ct%x00%B", "--", rel).Output()
	if err != nil {
		t.Fatalf("git log %s: %v", rel, err)
	}
	f := strings.SplitN(string(out), "\x00", 5)
	at, _ := strconv.ParseInt(f[3], 10, 64)
	c := storage.Change{ID: storage.Version(f[0]), Author: f[1], Email: f[2], At: time.Unix(at, 0), Message: f[4]}
	return history.LastChangeOf(history.LastCommitOf(c, map[string]string{}))
}

// The stage's last-change table holds, of each page by its space's key
// and its rel there, its last commit in the old history: author, address,
// time, assistant and co-writers as they were; a staged file keeps its
// time, so that its first commit, holding it as it is, names that change.
func TestFormatLastChangeEqualsBefore(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatLastChangeCommit(t, dir, "a.md", "alice <alice@example.com>", "Update a (MCP)"+history.CommitTrailers("Claude", ""))
	formatLastChangeCommit(t, dir, "spaces/dev/b.md", "bob <bob@example.com>", "Update b\n\n"+storage.CoWriterTrailer("carol"))
	formatLastChangeCommit(t, dir, "spaces/~/alice/c.md", "alice <alice@example.com>", "Update c")
	want := map[string]map[string]history.LastChange{
		"main":         {"a.md": formatLastChangeOld(t, dir, "a.md")},
		"dev":          {"b.md": formatLastChangeOld(t, dir, "spaces/dev/b.md")},
		"~/alice/home": {"c.md": formatLastChangeOld(t, dir, "spaces/~/alice/c.md")},
	}
	if want["main"]["a.md"].Assistant == "" || len(want["dev"]["b.md"].With) == 0 || want["dev"]["b.md"].Email != "bob@example.com" {
		t.Fatalf("the old commits say no assistant, co-writer or address: %+v", want)
	}
	old, err := os.Stat(filepath.Join(dir, "a.md"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]map[string]history.LastChange{}
	var staged os.FileInfo
	code, _, errs := formatStageRun(t, getenv, func(step string) error {
		if step != "verified" {
			return nil
		}
		staged, err = os.Stat(filepath.Join(dir, ".zone", store.FormatStageDirName, "new", "main", "a.md"))
		for key := range want {
			b, err := os.ReadFile(filepath.Join(dir, ".zone", store.FormatStageDirName, "state", history.LastChangeDir, filepath.FromSlash(key)+".json"))
			if err != nil {
				t.Errorf("%s: %v", key, err)
				continue
			}
			if st, err := os.Stat(filepath.Join(dir, ".zone", store.FormatStageDirName, "state", history.LastChangeDir, filepath.FromSlash(key)+".json")); err != nil || st.Mode().Perm()&0o077 != 0 {
				t.Errorf("%s: %v %v: names and addresses for Zonewiki's user alone", key, st, err)
			}
			var table history.LastChangeTable
			if err := json.Unmarshal(b, &table); err != nil {
				t.Errorf("%s: %v", key, err)
			}
			got[key] = table.Pages
			// Bound to the first commit the stage gave the space's repository.
			repo := filepath.Join(dir, ".zone", store.FormatStageDirName, "new", filepath.FromSlash(key))
			if out, err := exec.Command("git", "-C", repo, "rev-list", "--max-parents=0", "HEAD").Output(); err != nil || table.Root == "" || strings.TrimSpace(string(out)) != table.Root {
				t.Errorf("%s: the table's first commit %q, its repository's %q (%v)", key, table.Root, out, err)
			}
		}
		return nil
	}, "--dry-run")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tables\n%+v\nwant\n%+v", got, want)
	}
	if err != nil || !staged.ModTime().Equal(old.ModTime()) {
		t.Errorf("the staged a.md's time %v (%v), the old one's %v", staged, err, old.ModTime())
	}
}

// An export carries the last-change table (O2 a), each file at its place
// under the archive's .zone/, for its owner alone.
func TestExportCarriesLastChange(t *testing.T) {
	dir := transferR6Wiki(t).Store.Cfg.Data                                                                                       // main and dev, each its repository
	transferSpacesWrite(t, dir, map[string]string{".zone/config": "[user alice]\npassword = " + people.HashPassword("p") + "\n"}) // without users no space comes along
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	tables := map[string]string{"dev.json": `{"root":"r","pages":{"b.md":{"author":"bob","email":"bob@example.com","at":1,"sha":"x"}}}` + "\n", "~/alice/home.json": "{}\n"}
	for name, text := range tables {
		formatFrameWrite(t, dir, ".zone/last-change/"+name, text)
	}
	out := filepath.Join(t.TempDir(), "w.tar.gz")
	var stderr bytes.Buffer
	if code := exportMain(wiki.NewWiki(), []string{"--output", out}, getenv, io.Discard, &stderr); code != 0 {
		t.Fatalf("export: %d %s", code, stderr.String())
	}
	f, err := os.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	tr := tar.NewReader(zr)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if name, ok := strings.CutPrefix(h.Name, "wiki/.zone/last-change/"); ok && h.Typeflag == tar.TypeReg {
			b, _ := io.ReadAll(tr)
			found[name] = string(b)
			if h.Mode&0o077 != 0 {
				t.Errorf("%s: mode %o", name, h.Mode)
			}
		}
	}
	if !reflect.DeepEqual(found, tables) {
		t.Errorf("the archive's tables %q, want %q", found, tables)
	}
}
