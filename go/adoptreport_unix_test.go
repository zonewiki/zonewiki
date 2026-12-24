//go:build unix

package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/adopt"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptReportCommit commits everything in dev as who ("Name mail").
func adoptReportCommit(t *testing.T, dev, who string) {
	t.Helper()
	name, mail, _ := strings.Cut(who, " ")
	formatFrameGit(t, dev, "add", "-A")
	formatFrameGit(t, dev, "-c", "user.name="+name, "-c", "user.email="+mail, "commit", "-q", "-m", "x")
}

// adoptReportDry: a dry run of dev with args after it, --json: its
// summary; the test fails where it doesn't pass.
func adoptReportDry(t *testing.T, getenv func(string) string, args ...string) adoptSummary {
	t.Helper()
	code, out, errs := adoptFrameRun(getenv, append([]string{"SRC", "dev", "+alice:owns", "--dry-run", "--json"}, args...)...)
	if code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	s := adoptStageSummary(t, out)
	if s.AdoptReport == nil {
		t.Fatalf("no report in %s", out)
	}
	return s
}

// TestAdoptReportCounts: the dry run counts the branch's commits and
// the people members read in them, authors and committers (name and
// address as written: one name with two addresses is two; a committer
// who authored nothing counts), its files and pages, and the files once
// there and now gone (a deleted one, a rename's old name); without
// --json the facts come first, the members' line before any other,
// naming the entries that will read it all and every file's history,
// today's and the gone ones together.
func TestAdoptReportCounts(t *testing.T) {
	dir, getenv := adoptFrameWiki(t) // one commit by T <t@x>: page.md
	dev := adoptFrameSource(dir)
	formatFrameWrite(t, dir, "../dev/old.md", "o\n")
	formatFrameWrite(t, dir, "../dev/notes/a.md", "a\n")
	adoptReportCommit(t, dev, "Anna anna@a.org")
	formatFrameGit(t, dev, "rm", "-q", "old.md")
	formatFrameGit(t, dev, "mv", "notes/a.md", "notes/b.md")
	formatFrameWrite(t, dir, "../dev/notes/x.pdf", "%PDF\n")
	formatFrameGit(t, dev, "add", "-A")
	formatFrameGit(t, dev, "-c", "user.name=GitHub", "-c", "user.email=noreply@github.com", "commit", "-q", "--author=Anna <anna@b.org>", "-m", "x")
	s := adoptReportDry(t, getenv)
	got := *s.AdoptReport
	got.readers = ""
	want := AdoptReport{Commits: 3, People: 4, Files: 3, Pages: 2, Gone: 2, UnshownPaths: []string{}, LinkPagesSaid: []string{}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("report %+v, want %+v", got, want)
	}
	code, out, errs := adoptFrameRun(getenv, "SRC", "dev", "--dry-run", "+alice:owns", "+bob")
	if code != 0 {
		t.Fatalf("adopt: %d %s %s", code, out, errs)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "adopt: every version becomes the members': everyone the space's entries take in (alice:owns, bob:writes) will read the branch's whole history, 3 commits by 4 people (authors and committers, each one's name and e-mail address)") ||
		!strings.Contains(lines[0], "every version of 5 files (the 3 in its head and 2 once there and now gone)") || !strings.HasPrefix(lines[len(lines)-1], "adopt: nothing refuses adopting ") {
		t.Errorf("summary:\n%s", out)
	}
}

// TestAdoptReportReadersNameTheUser: a private or personal space's
// readers are its user, by name, not the space's key.
func TestAdoptReportReadersNameTheUser(t *testing.T) {
	for key, want := range map[string]string{"~/alice/journal": "its user alice alone", "~/bob/home": "its user bob alone"} {
		r := &adoptRun{key: key}
		r.kind, _ = adopt.KeyKind(key)
		if got := r.adoptReaders(); got != want {
			t.Errorf("%s: %q, want %q", key, got, want)
		}
	}
}

// TestAdoptReportUnshownUsesNameRules: the files the space's store would
// never show are those its rules refuse (Access.SpaceStoreRules: a dot
// or underscore folder, a name no page may have), counted and named in
// order, the first 20 of them; a page, a file in a page's folder and an
// upload are shown. The text names them and how many more there are.
func TestAdoptReportUnshownUsesNameRules(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	unshown := []string{".github/w.yml", "_x/y.md", "a:b.md"}
	for i := range 20 {
		unshown = append(unshown, fmt.Sprintf(".obsidian/f%02d.json", i))
	}
	for _, rel := range append([]string{"_assets/x.png", "notes/x.pdf", "notes/a.md"}, unshown...) {
		formatFrameWrite(t, dir, "../dev/"+rel, "x\n")
	}
	adoptReportCommit(t, adoptFrameSource(dir), "T t@x")
	s := adoptReportDry(t, getenv)
	slices.Sort(unshown)
	if s.Unshown != len(unshown) || !slices.Equal(s.UnshownPaths, unshown[:20]) || s.Files != 4+len(unshown) || s.Pages != 2 {
		t.Errorf("unshown %d %v of %d files, %d pages; want %d %v", s.Unshown, s.UnshownPaths, s.Files, s.Pages, len(unshown), unshown[:20])
	}
	_, out, _ := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run")
	if !strings.Contains(out, "adopt: files kept in the space's folder and history but shown by Zonewiki nowhere: 23: .github/w.yml, .obsidian/f00.json") ||
		!strings.Contains(out, ".obsidian/f18.json and 3 more\n") {
		t.Errorf("summary:\n%s", out)
	}
}

// TestAdoptReportAbsoluteLinks: the "/"-led links of the pages are
// counted (wikilinks and markdown links alike, none in code, none in a
// file the store doesn't show), with the pages holding them, the first
// 20 named by their names.
func TestAdoptReportAbsoluteLinks(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	for i := range 22 {
		formatFrameWrite(t, dir, fmt.Sprintf("../dev/p%02d.md", i), "[[/notes/a]] and [b](/notes/b) and [[c]]\n")
	}
	formatFrameWrite(t, dir, "../dev/code.md", "`[[/notes/a]]`\n")
	formatFrameWrite(t, dir, "../dev/.hidden/h.md", "[[/notes/a]]\n")
	adoptReportCommit(t, adoptFrameSource(dir), "T t@x")
	s := adoptReportDry(t, getenv)
	var want []string
	for i := range 20 {
		want = append(want, fmt.Sprintf("p%02d", i))
	}
	if s.LinksAbsolute != 44 || s.LinkPages != 22 || !slices.Equal(s.LinkPagesSaid, want) {
		t.Errorf("links %d in %d pages %v", s.LinksAbsolute, s.LinkPages, s.LinkPagesSaid)
	}
	_, out, _ := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run")
	if !strings.Contains(out, "adopt: links led by / (which names a space first, no longer this folder's top): 44 in 22 pages: p00, p01,") || !strings.Contains(out, "p19 and 2 more\n") {
		t.Errorf("summary:\n%s", out)
	}
}

// TestAdoptReportCountFailsClosed: a count that can't be made is an
// error, never 0: no history to read, or a page of the head missing from
// the checkout.
func TestAdoptReportCountFailsClosed(t *testing.T) {
	dir, _ := adoptFrameWiki(t)
	rules := wiki.NewWiki().Access.SpaceStoreRules("dev")
	if _, err := adoptReportOf(store.StagedRepo{Dir: t.TempDir(), Ctx: context.Background()}, nil, rules, ""); err == nil {
		t.Error("no history: no error")
	}
	head := []store.TreeEntry{{Mode: "100644", Type: "blob", Path: "missing.md"}}
	if _, err := adoptReportOf(store.StagedRepo{Dir: adoptFrameSource(dir), Ctx: context.Background()}, head, rules, ""); err == nil {
		t.Error("a page not there: no error")
	}
}

// adoptReportSnapshot: adoptStageSnapshot of the wiki at dir, but that
// a folder of its .zone is there or not, whatever its mtime (a stage
// made and removed in it changes that).
func adoptReportSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := adoptStageSnapshot(t, dir)
	for p, entry := range snap {
		if rel, _ := filepath.Rel(dir, p); strings.HasPrefix(entry, "d") && (rel == ".zone" || strings.HasPrefix(rel, ".zone/")) {
			snap[p] = "a folder"
		}
	}
	return snap
}

// TestAdoptDryRunTouchesNothing: a dry run that stages, commits and
// reports leaves the folder byte for byte and mtime for mtime, and
// nothing under .zone but adopt's lock file (which every run shares).
func TestAdoptDryRunTouchesNothing(t *testing.T) {
	dir, getenv := adoptFrameWiki(t)
	formatFrameWrite(t, dir, "../dev/.obsidian/app.json", "{}\n")
	formatFrameWrite(t, dir, "../dev/l.md", "[[/x]]\n")
	adoptReportCommit(t, adoptFrameSource(dir), "T t@x")
	before, src := adoptReportSnapshot(t, dir), adoptStageSnapshot(t, adoptFrameSource(dir))
	adoptReportDry(t, getenv)
	formatFrameSame(t, src, adoptStageSnapshot(t, adoptFrameSource(dir)))
	after := adoptReportSnapshot(t, dir)
	delete(after, store.AdoptLockPath(dir))
	delete(after, filepath.Join(dir, ".zone", "tmp"))
	if !mapsEqual(before, after) {
		for p, v := range after {
			if before[p] != v {
				t.Errorf("%s changed or made", p)
			}
		}
		for p := range before {
			if _, ok := after[p]; !ok {
				t.Errorf("%s gone", p)
			}
		}
	}
}
