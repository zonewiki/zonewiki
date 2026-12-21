//go:build unix

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// zonewiki format --abort and --status on a folder in a newer Zonewiki's
// layout (its format file in .zone, a name this release's stage has as a
// folder) refuse in the newer format's words: --abort removes nothing,
// the newer format file least of all, and --status doesn't say a start
// goes ahead (0).
func TestFormatAbortRefusesANewerLayout(t *testing.T) {
	dir := t.TempDir()
	format := filepath.Join(dir, ".zone", "format")
	if err := os.MkdirAll(filepath.Dir(format), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(format, []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	if code, out, errs := formatFrameRun(t, getenv, nil, "--abort"); code != formatExitRefused || !strings.Contains(errs, "which a newer Zonewiki wrote") {
		t.Errorf("--abort: exit %d: %s %s", code, out, errs)
	}
	if b, err := os.ReadFile(format); err != nil || string(b) != "4\n" {
		t.Errorf("the newer format file after --abort: %q, %v", b, err)
	}
	if code, out, errs := formatFrameRun(t, getenv, nil, "--status"); code != formatExitSwitch || !strings.Contains(errs, "which a newer Zonewiki wrote") {
		t.Errorf("--status: exit %d: %s %s", code, out, errs)
	}
}

// On a newer Zonewiki's folder cut off in its own switch (.zone/format a
// file, its journal past the stage), --status says only the newer
// layout's words (exit 5, no format line), and export refuses in them,
// never "run zonewiki format --unserved again".
func TestFormatStatusAndExportWordANewerSwitchCutOffAsNewer(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"format": "5\n", "format.json": `{"step":"switch"}`} {
		p := filepath.Join(dir, ".zone", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	if code, out, errs := formatFrameRun(t, getenv, nil, "--status"); code != formatExitSwitch || out != "" || !strings.Contains(errs, "which a newer Zonewiki wrote") || strings.Contains(errs, "--unserved") {
		t.Errorf("--status: exit %d: %q %q", code, out, errs)
	}
	var out, errs bytes.Buffer
	if code := exportMain(wiki.NewWiki(), []string{"--output", filepath.Join(t.TempDir(), "x.tar.gz")}, getenv, &out, &errs); code == 0 || !strings.Contains(errs.String(), "which a newer Zonewiki wrote") || strings.Contains(errs.String(), "--unserved") {
		t.Errorf("export: exit %d: %q %q", code, out.String(), errs.String())
	}
}
