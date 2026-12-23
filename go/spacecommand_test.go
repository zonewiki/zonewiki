package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// zonewiki space list, add, members and title: the page's rules, by the
// host.
func TestSpaceCommand(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := spaceMain(wk, args, getenv, &out, &errs)
		return code, out.String(), errs.String()
	}
	for _, name := range []string{"alice", "bob", "carol"} {
		var out, errs bytes.Buffer
		if code := userMain(wk, []string{"add", name}, getenv, strings.NewReader("password\npassword\n"), &out, &errs); code != 0 {
			t.Fatalf("user add %s: %s", name, errs.String())
		}
	}
	startWikiFolder(t, wk)
	file := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, ".zone", "spaces", name))
		return string(b)
	}
	if code, _, errs := run("add", "garden", "+bob"); code != 1 || !strings.Contains(errs, "keeps an owner") {
		t.Errorf("a space without an owner: %d %q", code, errs)
	}
	for _, bad := range [][]string{{"add", "main", "+bob:owns"}, {"add", "garden", "+bob:reads"}, {"add", "garden", "+ghost:owns"}, {"add", "garden", "+everyone:owns"}} {
		if code, _, errs := run(bad...); code != 1 || file("garden") != "" {
			t.Errorf("%v: %d %q", bad, code, errs)
		}
	}
	if code, out, errs := run("add", "Garden", "+alice:owns", "+bob"); code != 0 || out != "garden: alice:owns, bob:writes (alice, bob).\n" {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	if code, _, errs := run("add", "garden", "+carol:owns"); code != 1 || !strings.Contains(errs, "taken") {
		t.Errorf("a taken name: %d %q", code, errs)
	}
	if code, _, errs := run("members", "garden", "-alice"); code != 1 || !strings.Contains(errs, "keeps an owner") {
		t.Errorf("the last owner taken out: %d %q", code, errs)
	}
	if code, out, errs := run("members", "garden", "+bob:reads"); code != 0 || out != "garden: alice:owns, bob:reads (alice, bob).\n" || !strings.Contains(file("garden"), "bob:reads") {
		t.Errorf("a member who reads: %d %q %q", code, out, errs)
	}
	if code, out, errs := run("members", "garden", "+carol:owns", "-alice", "+bob:owns"); code != 0 || out != "garden: carol:owns, bob:owns (bob, carol).\n" {
		t.Errorf("members: %d %q %q", code, out, errs)
	}
	if code, out, _ := run("title", "garden", "The", "garden"); code != 0 || !strings.HasPrefix(out, "garden (The garden): ") || !strings.Contains(file("garden"), "title = The garden\n") {
		t.Errorf("title: %d %q", code, out)
	}
	if code, _, errs := run("members", "nothere", "+bob"); code != 1 || !strings.Contains(errs, "there is no space nothere") {
		t.Errorf("no such space: %d %q", code, errs)
	}
	code, out, _ := run("list")
	if code != 0 || !strings.Contains(out, "  garden (The garden): carol:owns, bob:owns (bob, carol)\n") || !strings.Contains(out, "  main") {
		t.Errorf("list: %d %q", code, out)
	}
	if _, out, _ := run("list", "--member", "alice"); strings.Contains(out, "garden") || !strings.Contains(out, "main") {
		t.Errorf("alice's spaces: %q", out)
	}
	if _, out, _ := run("list", "--member", "bob"); !strings.Contains(out, "garden") {
		t.Errorf("bob's spaces: %q", out)
	}
	// A space's folder that no space's file is of: taken; on format 4
	// --existing-folder can't make the space on it (no repository would
	// be made there), so the refusal doesn't point there either.
	if err := os.MkdirAll(filepath.Join(dir, "stray"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stray", "page.md"), []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := run("add", "stray", "+alice:owns"); code != 1 || strings.Contains(errs, "--existing-folder") || file("stray") != "" {
		t.Errorf("a leftover folder, unasked: %d %q", code, errs)
	}
	if code, out, errs := run("add", "stray", "--existing-folder", "+alice:owns"); code != 1 || file("stray") != "" {
		t.Errorf("a leftover folder taken: %d %q %q", code, out, errs)
	}
	if code, _, errs := run("add", "nowhere", "--existing-folder", "+alice:owns"); code != 1 || file("nowhere") != "" {
		t.Errorf("no folder to take: %d %q", code, errs)
	}
	// A title that turns the text's direction is refused; one written into
	// the file before is listed with it escaped, as a terminal is shown it.
	if code, _, errs := run("title", "stray", "St\u202eray"); code != 1 || strings.Contains(file("stray"), "title") {
		t.Errorf("a title that turns the text: %d %q", code, errs)
	}
	if err := os.WriteFile(filepath.Join(dir, ".zone", "spaces", "stray"), []byte("title = St\u202eray\x1b[2J\nmembers = alice:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, out, _ := run("list"); !strings.Contains(out, `  stray (St\u202eray\x1b[2J): alice:owns`) {
		t.Errorf("a title written before, listed: %q", out)
	}
	// A closed space says so in place of its list; one deleted for good
	// isn't listed.
	for name, text := range map[string]string{"stray": "title = Stray\nmembers = alice:owns\nended = yes\n", "gone": "ended = erased\nlists = attic\n"} {
		if err := os.WriteFile(filepath.Join(dir, ".zone", "spaces", name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, out, _ := run("list"); !strings.Contains(out, "  stray (Stray): closed\n") || strings.Contains(out, "gone") || strings.Contains(out, "attic") {
		t.Errorf("a closed space and a deleted one, listed: %q", out)
	}
	if code, _, _ := run("archive", "garden"); code != 2 {
		t.Error("archive is no command yet")
	}
}
