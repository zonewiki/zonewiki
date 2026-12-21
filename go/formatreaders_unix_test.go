package main

// The format's readers check (formatreaders.go): read against the
// settings the stage wrote, reported in the text and in --json, a dry
// run's exit and a real run's stop.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatReadersRun: a format run of the wiki in getenv with args, its
// stage's dev space file written as text once the stage is verified
// (text "" leaves it as the stage wrote it); its exit, stdout and stderr.
func formatReadersRun(t *testing.T, getenv func(string) string, text string, args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, code := formatOptions(args, &out, &errs)
	if r == nil {
		t.Fatalf("%v: exit %d, %s", args, code, errs.String())
	}
	r.atStep = func(step string) error {
		if step != "verified" || text == "" {
			return nil
		}
		return os.WriteFile(r.stageDir("state", people.SpaceFilesDir, "dev"), []byte(text), 0o600)
	}
	code = r.main(wiki.NewWiki(), getenv)
	return code, out.String(), errs.String()
}

// formatReadersSummary: the --json summary in out.
func formatReadersSummary(t *testing.T, out string) formatSummary {
	t.Helper()
	var s formatSummary
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("summary %q: %v", out, err)
	}
	return s
}

// A dry run whose stage writes the settings as they are, a space renamed
// among them, says readers same and exits 0; one whose stage writes dev's
// file with no members lists dev's file, says readers changed,
// refuses on stderr and exits 3; one where who reads the files can't be
// told exits 1, readers unknown, saying why: never read as the same.
func TestFormatDryRunReportsReaders(t *testing.T) {
	_, getenv := formatFrameWiki(t)
	for _, args := range [][]string{{"--dry-run", "--json"}, {"--dry-run", "--json", "--rename", "dev=garden"}} {
		code, out, errs := formatReadersRun(t, getenv, "", args...)
		if s := formatReadersSummary(t, out); code != 0 || s.Readers != formatReadersSame || len(s.ReadersChanged) != 0 {
			t.Errorf("%v: exit %d, %s (%s): want 0, readers same", args, code, out, errs)
		}
	}
	code, out, _ := formatFrameRun(t, getenv, nil, "--dry-run")
	if code != 0 || !strings.Contains(out, "nothing refuses") || strings.Contains(out, "readers would change") {
		t.Errorf("text: exit %d, %s", code, out)
	}

	code, out, errs := formatReadersRun(t, getenv, "title = Dev\n", "--dry-run", "--json")
	s := formatReadersSummary(t, out)
	if code != formatExitRefused || s.Result != "dry-run" || s.Readers != formatReadersChanged || len(s.ReadersChanged) != 1 ||
		s.ReadersChanged[0].Path != "spaces/dev/b.md" || !strings.Contains(errs, "refused: readers: 1 files would change readers") {
		t.Errorf("a stage that changes dev's members: exit %d, %s (%s); want 3 listing spaces/dev/b.md", code, out, errs)
	}
	code, out, _ = formatReadersRun(t, getenv, "title = Dev\n", "--dry-run")
	if code != formatExitRefused || !strings.Contains(out, "readers would change for 1 files") || strings.Contains(out, "nothing refuses") ||
		!strings.Contains(out, "readers would change: spaces/dev/b.md -> dev/b.md: alice now,") {
		t.Errorf("text: exit %d, %s", code, out)
	}

	code, out, errs = formatReadersRun(t, getenv, "nonsense = 1\n", "--dry-run", "--json")
	if s := formatReadersSummary(t, out); code != formatExitFailed || s.Result != "dry-run" || s.Readers != formatReadersUnknown ||
		!strings.Contains(errs, "the readers can't be checked") {
		t.Errorf("a stage's space file that can't be read: exit %d, %s (%s); want 1, readers unknown", code, out, errs)
	}
}

// A real run whose stage would change readers stops before the switch,
// exit 4, the file listed and the wiki as it was; one where they can't be
// told stops too; a faithful one formats.
func TestFormatRealRunStopsOnReaders(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	code, out, errs := formatReadersRun(t, getenv, "title = Dev\n", "--unserved", "--json")
	s := formatReadersSummary(t, out)
	if code != formatExitStaged || s.Result != "stopped" || s.Readers != formatReadersChanged || len(s.ReadersChanged) != 1 ||
		!strings.Contains(errs, "stopped: readers: 1 files would change readers") {
		t.Errorf("exit %d, %s (%s); want 4, readers changed", code, out, errs)
	}
	code, out, errs = formatReadersRun(t, getenv, "nonsense = 1\n", "--unserved")
	if code != formatExitStaged || !strings.Contains(errs, "stopped: readers: who would read the files after the switch can't be told") {
		t.Errorf("readers that can't be told: exit %d, %s (%s); want 4", code, out, errs)
	}
	for _, rel := range []string{"main", filepath.Join(".zone", store.FormatStageDirName)} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			t.Errorf("%s is there after a stopped run", rel)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, store.FormatFileName)); string(b) != "3\n" {
		t.Errorf("format file %q, want 3 as it was", b)
	}
	if code, out, errs := formatReadersRun(t, getenv, "", "--unserved", "--json"); code != 0 || formatReadersSummary(t, out).Readers != formatReadersSame {
		t.Errorf("a faithful run: exit %d, %s (%s); want 0, readers same", code, out, errs)
	}
}

// Every summary carries readers, unknown where it wasn't checked; the
// text lists the first formatShownMax changes and counts the rest, the
// JSON lists them all.
func TestFormatReadersSaid(t *testing.T) {
	var out bytes.Buffer
	r := &formatRun{stdout: &out, json: true}
	r.summary(formatSummary{Result: "already"}, "")
	if !strings.Contains(out.String(), `"readers":"unknown"`) {
		t.Errorf("unchecked: %s", out.String())
	}
	r.readers = formatReadersChanged
	r.readersChanged = []formatReadersChange{
		{Path: "spaces/dev/a.md", Moved: "ops/a.md", Before: []string{"alice"}, After: []string{"alice", store.Visitor}},
		{Path: "spaces/ops/a.md", Before: []string{"bob"}},
	}
	for i := range formatShownMax + 1 {
		r.readersChanged = append(r.readersChanged, formatReadersChange{Path: fmt.Sprintf("x%d.md", i), Moved: "main/x.md"})
	}
	out.Reset()
	r.summary(formatSummary{}, "")
	if !strings.Contains(out.String(), `"readers":"changed","readers_changed":[{"path":"spaces/dev/a.md","moved":"ops/a.md","before":["alice"],"after":["alice","_visitor"]}`) ||
		strings.Count(out.String(), `"path"`) != formatShownMax+3 {
		t.Errorf("json %s", out.String())
	}
	out.Reset()
	r.sayReaders()
	want := "  readers would change: spaces/dev/a.md -> ops/a.md: alice now, alice, a visitor after\n" +
		"  readers would change: spaces/ops/a.md -> (no space keeps it): bob now, no one after\n"
	if !strings.HasPrefix(out.String(), want) || strings.Count(out.String(), "\n") != formatShownMax+1 ||
		!strings.HasSuffix(out.String(), "  and 3 more files whose readers would change\n") {
		t.Errorf("text %q", out.String())
	}
}
