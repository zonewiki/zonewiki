package store

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// adoptedHeadSpace: the key dev with its first commit and one for each of
// pages, on the disk, and its commits, the first first.
func adoptedHeadSpace(t *testing.T, pages ...string) (*Store, []string) {
	t.Helper()
	st := scannedStore(t, true)
	for _, p := range pages {
		if _, err := madeLand(t, st, "dev/"+p+".md", p+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	shas := strings.Fields(makeRepoGit(t, st.repoOf("dev").dir(), "rev-list", "--reverse", "HEAD"))
	if len(shas) != len(pages)+1 {
		t.Fatalf("%d commits, want %d", len(shas), len(pages)+1)
	}
	return st, shas
}

// TestAdoptedHeadOnlyTheAdoptsOwn: the source's commit is told only where
// the list's commit is the last at the key's place and lies on one: with one
// more on top, none below, no commit on the list, or no such commit there,
// it is an error, so a second run finishes nothing. A graft or a forged
// commit-graph in the repository names no other.
func TestAdoptedHeadOnlyTheAdoptsOwn(t *testing.T) {
	t.Parallel()
	st, shas := adoptedHeadSpace(t, "a", "b")
	one, alone := adoptedHeadSpace(t, "a")
	makeRepoGit(t, one.repoOf("dev").dir(), "update-ref", "HEAD", alone[0])
	grafted, ids := adoptedHeadSpace(t, "a", "b")
	info := filepath.Join(grafted.repoOf("dev").dir(), ".git", "info")
	if err := errors.Join(os.MkdirAll(info, 0o700), os.WriteFile(filepath.Join(info, "grafts"), []byte(ids[2]+" "+ids[0]+"\n"), 0o600)); err != nil {
		t.Fatal(err)
	}
	forged, fids := adoptedHeadSpace(t, "a", "b")
	adoptedHeadForgeGraph(t, forged.repoOf("dev").dir(), fids)
	for name, c := range map[string]struct {
		st        *Store
		sha, want string
		says      string
	}{
		"its commit last":  {st, shas[2], shas[1], ""},
		"grafted":          {grafted, ids[2], ids[1], ""},
		"graph forged":     {forged, fids[2], fids[1], ""},
		"one more on top":  {st, shas[1], "", "it was written in since"},
		"none below":       {one, alone[0], "", "lies on no single commit"},
		"no commit listed": {st, "", "", "its folder"},
		"another's commit": {st, strings.Repeat("ab", 20), "", "its folder"},
	} {
		got, err := c.st.AdoptedHead(RepoMade{Key: "dev", How: RepoByAdopt, Sha: c.sha})
		if got != c.want || (err != nil) != (c.says != "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %q, %v; want %q, %q", name, got, err, c.want, c.says)
		}
	}
	if _, err := st.AdoptedHead(RepoMade{Key: "loft", How: RepoByAdopt, Sha: shas[2]}); err == nil {
		t.Error("nothing at the place: no error")
	}
}

// adoptedHeadForgeGraph: a commit-graph in the repository at whose entry of
// the last of its three commits ids names the first as its parent, not the
// second; it fails where a plain git isn't fooled by it.
func adoptedHeadForgeGraph(t *testing.T, at string, ids []string) {
	t.Helper()
	makeRepoGit(t, at, "commit-graph", "write", "--reachable")
	file := filepath.Join(at, ".git", "objects", "info", "commit-graph")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	// After 8 bytes of header the chunks' table, 12 bytes each: a name, an
	// offset. CDAT holds 36 bytes a commit, by ID: its tree's ID (20), then
	// its first parent's place among the IDs.
	chunk := bytes.Index(b[:8+12*int(b[6])], []byte("CDAT"))
	if chunk < 0 {
		t.Fatal("the commit-graph has no commits")
	}
	byID := slices.Sorted(slices.Values(ids))
	entry := int(binary.BigEndian.Uint64(b[chunk+4:])) + 36*slices.Index(byID, ids[2])
	binary.BigEndian.PutUint32(b[entry+20:], uint32(slices.Index(byID, ids[0])))
	if err := errors.Join(os.Remove(file), os.WriteFile(file, b, 0o600)); err != nil {
		t.Fatal(err)
	}
	if got := makeRepoGit(t, at, "rev-list", "--parents", "--max-count=1", "HEAD"); got != ids[2]+" "+ids[0] {
		t.Fatalf("a plain git reads %s, want the forged parent %s", got, ids[0])
	}
}

// TestAdoptedHeadAsksTheFiles: a file more in the adopted folder, an ignored
// one, a link, one changed (also where git's index says to pass over it) or
// missing, and a last commit whose tree is gone or replaced are errors that
// name it; a folder as it was checked out passes, whatever a .gitattributes
// and the config there say of filters, ident and line endings, and so do an
// empty folder and a file's mode.
func TestAdoptedHeadAsksTheFiles(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		change func(at string) error
		says   []string
	}{
		"untouched": {func(string) error { return nil }, nil},
		"an empty folder, a mode": {func(at string) error {
			return errors.Join(os.Mkdir(filepath.Join(at, "empty"), 0o700), os.Chmod(filepath.Join(at, "a.md"), 0o700))
		}, nil},
		"one more":    {func(at string) error { return os.WriteFile(filepath.Join(at, "x.md"), nil, 0o600) }, []string{"x.md", "move them out"}},
		"six more":    {func(at string) error { return adoptedHeadSix(at) }, []string{"x1.md, x2.md, x3.md, x4.md, x5.md and 1 more"}},
		"one ignored": {func(at string) error { return os.WriteFile(filepath.Join(at, "x.log"), nil, 0o600) }, []string{"x.log"}},
		"a link":      {func(at string) error { return os.Symlink("a.md", filepath.Join(at, "l.md")) }, []string{"l.md"}},
		"one changed": {func(at string) error { return os.WriteFile(filepath.Join(at, "a.md"), []byte("A\n"), 0o600) }, []string{"a.md changed", "move its folder"}},
		"one missing": {func(at string) error { return os.Remove(filepath.Join(at, "a.md")) }, []string{"a.md missing", "move its folder"}},
		"one a link": {func(at string) error {
			p := filepath.Join(at, "a.md")
			return errors.Join(os.Rename(p, at+"-a"), os.Symlink(at+"-a", p))
		}, []string{"a.md changed"}},
		"changed, hid": {func(at string) error {
			makeRepoGit(t, at, "update-index", "--assume-unchanged", "a.md")
			return os.WriteFile(filepath.Join(at, "a.md"), []byte("A\n"), 0o600)
		}, []string{"a.md changed"}},
		"its tree gone": {func(at string) error {
			id := strings.TrimSpace(makeRepoGit(t, at, "rev-parse", "HEAD^{tree}"))
			return os.Rename(filepath.Join(at, ".git", "objects", id[:2], id[2:]), at+"-tree")
		}, []string{"last commit can't be read whole"}},
		"its tree replaced": {func(at string) error {
			makeRepoGit(t, at, "replace", "HEAD^{tree}", "HEAD^^{tree}")
			return os.Remove(filepath.Join(at, "crlf.md"))
		}, []string{"crlf.md missing"}},
	} {
		t.Run(name, func(t *testing.T) {
			st, _ := adoptedHeadSpace(t, "a")
			at := st.repoOf("dev").dir()
			for rel, text := range map[string]string{".gitattributes": "* filter=x ident text eol=crlf\n", ".gitignore": "*.log\n", "crlf.md": "one\r\n$Id$\ntwo\n"} {
				if err := os.WriteFile(filepath.Join(at, rel), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "x"}, {"config", "filter.x.clean", "tr a-z A-Z"}, {"config", "filter.x.smudge", "false"}, {"config", "core.autocrlf", "true"}} {
				makeRepoGit(t, at, args...)
			}
			sha := strings.TrimSpace(makeRepoGit(t, at, "rev-parse", "HEAD"))
			if err := c.change(at); err != nil {
				t.Fatal(err)
			}
			_, err := st.AdoptedHead(RepoMade{Key: "dev", How: RepoByAdopt, Sha: sha})
			if (err != nil) != (c.says != nil) {
				t.Fatalf("%v, want an error: %v", err, c.says != nil)
			}
			for _, w := range c.says {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("%v, want %q in it", err, w)
				}
			}
		})
	}
}

// adoptedHeadSix: six files more in the folder at.
func adoptedHeadSix(at string) error {
	var err error
	for i := range 6 {
		err = errors.Join(err, os.WriteFile(filepath.Join(at, fmt.Sprintf("x%d.md", i+1)), nil, 0o600))
	}
	return err
}

// TestFinishTempsSaysAnAdoptWasCutOff: a start that finishes the temp
// folder of an adopt cut off after its line logs that the same command goes
// on; one of the maker says nothing of an adopt, nor one of an adopt
// that wasn't listed.
func TestFinishTempsSaysAnAdoptWasCutOff(t *testing.T) {
	for _, listed := range []bool{true, false} {
		st := finishTempsStore(t, true)
		finishAdoptsStage(t, st, "dev", listed)
		next, log := finishTempsNext(t, st)
		_, there := reposListOf(t, next)["dev"]
		if said := strings.Contains(log, "an adopt of dev was cut off: run the same command again"); said != listed || there != listed {
			t.Errorf("listed %v: said %v, on the list %v: %s", listed, said, there, log)
		}
	}
	st := finishTempsStore(t, true)
	finishTempsCut(t, st, "plans", stepListStore)
	if next, log := finishTempsNext(t, st); strings.Contains(log, "an adopt of") || !slices.Contains(takeFolderKeys(next), "plans") {
		t.Errorf("the maker's: %s", log)
	}
}
