package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// earlierWiki: a wiki with users as an earlier Zonewiki kept it, in format
// 1: alice's page in private/alice/, dev's in groups/dev/, a shared page
// linking both, all committed.
func earlierWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.ImportOpWiki(t)
	for rel, text := range map[string]string{
		"private/alice/plan.md":       "# Plan\n\n![p](/private/alice/_assets/p.png)\n",
		"private/alice/_assets/p.png": "PNG",
		"groups/dev/roadmap.md":       "# Roadmap\n",
		"index.md":                    "# Home\n\n[[groups/dev/roadmap]] [[private/alice/plan]]\n",
		".zone-format":                "1\n",
	} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	wk.RunGit("add", "-A")
	wk.RunGit("commit", "-q", "-m", "An earlier wiki")
	return wk
}

func envOf(dir string) func(string) string {
	return func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
}

// zonewiki upgrade --dry-run says what the next start moves and changes
// nothing; --help shows its usage, and without --dry-run it does nothing.
func TestUpgradeDryRun(t *testing.T) {
	wk := earlierWiki(t)
	head := wikitest.HeadSHA(t, wk)
	var out, errs bytes.Buffer
	if code := upgradeMain(wiki.NewWiki(), []string{"--dry-run"}, envOf(wk.Cfg.Data), &out, &errs); code != 0 {
		t.Fatalf("exit %d: %s%s", code, out.String(), errs.String())
	}
	for _, want := range []string{"private/alice/ to spaces/~/alice/ (alice's)", "groups/dev/ to spaces/dev/", "index.md"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("it doesn't say %q:\n%s", want, out.String())
		}
	}
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "private", "alice", "plan.md")) || pagefiles.Exists(filepath.Join(wk.Cfg.Data, "spaces")) ||
		wikitest.HeadSHA(t, wk) != head || wikitest.FileText(t, filepath.Join(wk.Cfg.Data, ".zone-format")) != "1\n" {
		t.Error("the dry run changed the wiki")
	}
	out.Reset()
	if code := upgradeMain(wiki.NewWiki(), []string{"--help"}, envOf(wk.Cfg.Data), &out, &errs); code != 0 || !strings.Contains(out.String(), "zonewiki upgrade --dry-run") {
		t.Errorf("--help: %d %q", code, out.String())
	}
	errs.Reset()
	if code := upgradeMain(wiki.NewWiki(), nil, envOf(wk.Cfg.Data), &out, &errs); code != 2 || !strings.Contains(errs.String(), "no upgrade without --dry-run") {
		t.Errorf("without --dry-run: %d %q", code, errs.String())
	}
}

// An archive an earlier Zonewiki made imports as it is (format 1), and the
// first start of the imported wiki moves its users' and groups' folders
// into spaces/.
func TestAnImportedEarlierWikiMovesAtItsFirstStart(t *testing.T) {
	src := earlierWiki(t)
	archive := filepath.Join(t.TempDir(), "wiki.tar.gz")
	var out, errs bytes.Buffer
	if code := exportMain(wiki.NewWiki(), []string{"--output", archive}, envOf(src.Cfg.Data), &out, &errs); code != 0 {
		t.Fatalf("export: %d %s", code, errs.String())
	}
	dst := filepath.Join(t.TempDir(), "wiki")
	if code := importMain(wiki.NewWiki(), []string{archive}, envOf(dst), nil, &out, &errs); code != 0 {
		t.Fatalf("import: %d %s", code, errs.String())
	}
	if !pagefiles.Exists(filepath.Join(dst, "private", "alice", "plan.md")) {
		t.Fatal("the import moved the folders already")
	}
	wk := wiki.NewWiki()
	c, s, err := wk.LoadConfig(envOf(dst))
	if err != nil {
		t.Fatal(err)
	}
	wk.Cfg = c
	wk.StartSettings(s)
	t.Cleanup(wk.Settle)
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	format, err := wiki.ReadFormatFile(filepath.Join(dst, wiki.FormatFileName))
	if err != nil || format != 1 {
		t.Fatalf("the imported format: %d, %v", format, err)
	}
	if format, err = wk.MoveToSpaces(format); err != nil || format != wiki.WikiFormat {
		t.Fatalf("the first start: %d, %v", format, err)
	}
	if !pagefiles.Exists(filepath.Join(dst, "spaces", "~", "alice", "plan.md")) || !pagefiles.Exists(filepath.Join(dst, "spaces", "dev", "roadmap.md")) ||
		pagefiles.Exists(filepath.Join(dst, "private")) {
		t.Error("the folders aren't in spaces/")
	}
	if got := wikitest.FileText(t, filepath.Join(dst, "spaces", "~", "alice", "plan.md")); !strings.Contains(got, "(/spaces/~alice/_assets/p.png)") {
		t.Errorf("alice's plan: %q", got)
	}
	if got := wikitest.FileText(t, filepath.Join(dst, "index.md")); !strings.Contains(got, "[[spaces/dev/roadmap") {
		t.Errorf("the home: %q", got)
	}
	if !wk.CanSee(wiki.AsUser("alice"), "spaces/~/alice/plan") || wk.CanSee(wiki.AsUser("bob"), "spaces/~/alice/plan") {
		t.Error("alice's plan isn't hers alone")
	}
}

// What zonewiki upgrade --dry-run says names what lies in the wiki's
// folders, and a name there may hold what a terminal takes as a command
// (an escape that clears the screen or sets its title): such a character
// is shown escaped, never as it is.
func TestUpgradeDryRunShowsControlCharactersEscaped(t *testing.T) {
	wk := earlierWiki(t)
	p := filepath.Join(wk.Cfg.Data, "groups", "x\x1b[2Jy\x9b", "page.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	upgradeMain(wiki.NewWiki(), []string{"--dry-run"}, envOf(wk.Cfg.Data), &out, &errs)
	said := out.String() + errs.String()
	if strings.Contains(said, "\x1b") || strings.Contains(said, "\x9b") || !strings.Contains(said, `x\x1b[2Jy\x9b`) {
		t.Errorf("the dry run says:\n%q", said)
	}
}
