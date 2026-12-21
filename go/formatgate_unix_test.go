//go:build unix

package main

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatGateCommand: a command run on the wiki getenv names, by its
// name, given its stderr; its exit code.
type formatGateCommand struct {
	name string
	run  func(stderr io.Writer) int
}

// formatGateCommands: the commands that refuse on a wiki whose format
// isn't served (design-6e S3's words: user, group, space, config,
// export, eval), each one that reads and one that writes where it has
// both. eval reads ZONE_DATA from the process's environment, set here.
func formatGateCommands(t *testing.T, dir string, getenv func(string) string) []formatGateCommand {
	t.Setenv("ZONE_DATA", dir)
	none := strings.NewReader("")
	return []formatGateCommand{
		{"user list", func(e io.Writer) int { return userMain(wiki.NewWiki(), []string{"list"}, getenv, none, io.Discard, e) }},
		{"user add", func(e io.Writer) int {
			return userMain(wiki.NewWiki(), []string{"add", "bob"}, getenv, strings.NewReader("password\npassword\n"), io.Discard, e)
		}},
		{"group list", func(e io.Writer) int { return groupMain(wiki.NewWiki(), []string{"list"}, getenv, io.Discard, e) }},
		{"space add", func(e io.Writer) int {
			return spaceMain(wiki.NewWiki(), []string{"add", "x", "+alice:owns"}, getenv, io.Discard, e)
		}},
		{"config check", func(e io.Writer) int {
			return configMain(wiki.NewWiki(), []string{"check"}, getenv, none, io.Discard, e)
		}},
		{"config set", func(e io.Writer) int {
			return configMain(wiki.NewWiki(), []string{"set", "locale", "de"}, getenv, none, io.Discard, e)
		}},
		{"export", func(e io.Writer) int {
			return exportMain(wiki.NewWiki(), []string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, getenv, io.Discard, e)
		}},
		{"eval", func(e io.Writer) int {
			return evalMain(wiki.NewWiki(), []string{filepath.Join(t.TempDir(), "questions.json")}, io.Discard, e)
		}},
	}
}

// On a wiki in format 3 the commands that read or change a wiki refuse
// with the start's words (store.FormatRefusalIn, which names zonewiki
// format), before they read or write anything: the folder is as it was.
func TestCommandsRefuseFormat3(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	want := store.FormatRefusalIn(dir)
	if want == nil || !strings.Contains(want.Error(), "run zonewiki format") {
		t.Fatalf("FormatRefusalIn = %v, want format 3's words", want)
	}
	for _, c := range formatGateCommands(t, dir, getenv) {
		before := formatStageSnapshot(t, dir)
		var errs bytes.Buffer
		if code := c.run(&errs); code == 0 || !strings.Contains(errs.String(), want.Error()) {
			t.Errorf("%s: exit %d, want a refusal with %q: %s", c.name, code, want, errs.String())
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
	}
}

// On a wiki in format 3 the format runs (a dry run, its status), and so
// do the commands that read no wiki (version, licenses; help and health
// never take a folder); an import into an empty folder runs, the
// archive's wiki its own.
func TestCommandsRunOnFormat3(t *testing.T) {
	_, getenv := formatFrameWiki(t)
	if code, out, errs := formatFrameRun(t, getenv, nil, "--dry-run"); code != 0 {
		t.Errorf("format --dry-run: exit %d, want 0: %s %s", code, out, errs)
	}
	if code, out, errs := formatFrameRun(t, getenv, nil, "--status"); code != 0 || !strings.Contains(out, "3") {
		t.Errorf("format --status: exit %d, want 0 saying format 3: %s %s", code, out, errs)
	}
	if code := versionMain(wiki.NewWiki(), nil); code != 0 {
		t.Errorf("version: exit %d", code)
	}
	if code := licensesMain(nil, io.Discard, io.Discard); code != 0 {
		t.Errorf("licenses: exit %d", code)
	}
	archive := transferSpacesExport(t, transferSpacesWiki(t, nil))
	into := t.TempDir()
	var errs bytes.Buffer
	if code := importMain(wiki.NewWiki(), []string{archive}, transferSpacesEnv(into), nil, io.Discard, &errs); code != 0 {
		t.Errorf("import into an empty folder: exit %d, want 0: %s", code, errs.String())
	}
}

// A real run needs no flag: zonewiki format alone formats a wiki in
// format 3, after which the commands run on it; --unserved is no flag
// any more (exit 2), and changes nothing.
func TestFormatRealRunWithoutUnserved(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	before := formatStageSnapshot(t, dir)
	if code, out, errs := formatFrameRun(t, getenv, nil, "--unserved"); code != formatExitUsage || !strings.Contains(errs, "not defined: -unserved") {
		t.Errorf("format --unserved: exit %d, want %d: %s %s", code, formatExitUsage, out, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	if code, out, errs := formatFrameRun(t, getenv, nil); code != 0 || !strings.Contains(out, "formatted:") {
		t.Fatalf("format: exit %d, want 0, formatted: %s %s", code, out, errs)
	}
	if err := store.FormatRefusalIn(dir); err != nil {
		t.Fatalf("FormatRefusalIn after the format = %v", err)
	}
	var errs bytes.Buffer
	if code := userMain(wiki.NewWiki(), []string{"list"}, getenv, strings.NewReader(""), io.Discard, &errs); code != 0 {
		t.Errorf("user list after the format: exit %d, want 0: %s", code, errs.String())
	}
}
