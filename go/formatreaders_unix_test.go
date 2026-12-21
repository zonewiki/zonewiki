package main

// The dry run's readers check (formatreaders.go): reported in the text
// and in --json, and a dry run whose readers can't be told fails.

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// A dry run over a wiki whose readers stay, a space renamed among it,
// exits 0 with no readers_changed; one where who reads the files can't
// be told (the stage's files gone from the run before the summary)
// exits 1, saying why, and is never read as the same.
func TestFormatDryRunReportsReaders(t *testing.T) {
	_, getenv := formatFrameWiki(t)
	code, out, errs := formatFrameRun(t, getenv, nil, "--dry-run", "--json", "--rename", "dev=garden")
	if code != 0 || strings.Contains(out, "readers_changed") {
		t.Fatalf("exit %d, %s (%s): want 0 with no readers changed", code, out, errs)
	}
	code, out, _ = formatFrameRun(t, getenv, nil, "--dry-run")
	if code != 0 || strings.Contains(out, "readers would change") {
		t.Errorf("text: exit %d, %s", code, out)
	}

	var o, e bytes.Buffer
	r, _ := formatOptions([]string{"--dry-run", "--json"}, &o, &e)
	r.atStep = func(string) error { r.rels = nil; return nil }
	if code := r.main(wiki.NewWiki(), getenv); code != formatExitFailed || !strings.Contains(e.String(), "the readers can't be checked") {
		t.Errorf("readers that can't be told: exit %d, %s; want 1 saying so", code, e.String())
	}
	var s formatSummary
	if err := json.Unmarshal(o.Bytes(), &s); err != nil || s.Result != "dry-run" {
		t.Errorf("summary %+v (%v): want the dry run's", s, err)
	}
}

// A change is a line of the text and an entry of readers_changed, and
// the dry run exits 3 for it; a run that failed otherwise keeps its own
// exit.
func TestFormatReadersSaid(t *testing.T) {
	var out bytes.Buffer
	r := &formatRun{stdout: &out, readersExit: formatExitRefused}
	s := formatSummary{ReadersChanged: []formatReadersChange{
		{Path: "spaces/dev/a.md", Moved: "ops/a.md", Before: []string{"alice"}, After: []string{"alice", store.Visitor}},
		{Path: "spaces/ops/a.md", Before: []string{"bob"}},
	}}
	r.sayReaders(s)
	want := "  readers would change: spaces/dev/a.md -> ops/a.md: alice now, alice, a visitor after\n" +
		"  readers would change: spaces/ops/a.md -> (no space keeps it): bob now, no one after\n"
	if out.String() != want {
		t.Errorf("text %q, want %q", out.String(), want)
	}
	b, _ := json.Marshal(s)
	if !strings.Contains(string(b), `"readers_changed":[{"path":"spaces/dev/a.md","moved":"ops/a.md","before":["alice"],"after":["alice","_visitor"]}`) {
		t.Errorf("json %s", b)
	}
	if got := r.readersExited(0); got != formatExitRefused {
		t.Errorf("exit %d, want %d", got, formatExitRefused)
	}
	if got := r.readersExited(formatExitStaged); got != formatExitStaged {
		t.Errorf("a stopped run's exit %d, want %d", got, formatExitStaged)
	}
}
