package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
)

// zonewiki user add of a wiki's first user writes the main space's first
// list, so that they are in it; a later user add leaves the file as its
// owners left it.
func TestTheFirstUserAddedWritesTheMainSpacesList(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	add := func(name string) {
		t.Helper()
		var out, errs bytes.Buffer
		if code := userMain(wk, []string{"add", name}, getenv, strings.NewReader("password\npassword\n"), &out, &errs); code != 0 {
			t.Fatalf("add %s: %d %q", name, code, errs.String())
		}
	}
	main := filepath.Join(dir, ".zone", "spaces", "main")
	add("alice")
	if b, err := os.ReadFile(main); err != nil || string(b) != "members = everyone:writes, admins:owns\n" {
		t.Fatalf("the main space's file after the first user: %q %v", b, err)
	}
	if err := os.WriteFile(main, []byte("members = alice:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	add("bob")
	if b, _ := os.ReadFile(main); string(b) != "members = alice:owns\n" {
		t.Errorf("a later user add wrote over it: %q", b)
	}
}

// zonewiki user add of the first user where private/ or groups/ hold
// folders to move writes the user into the settings file all the same, for
// the next start, which moves them, and says that a running Zonewiki takes
// the user only then; with nothing to move it says nothing of a restart.
func TestTheFirstUserAddedWithFoldersToMoveSaysRestart(t *testing.T) {
	for _, folder := range []bool{true, false} {
		wk := wiki.NewWiki()
		dir := t.TempDir()
		if folder {
			if err := os.MkdirAll(filepath.Join(dir, "private", "alice"), 0o777); err != nil ||
				os.WriteFile(filepath.Join(dir, "private", "alice", "diary.md"), []byte("# D\n"), 0o666) != nil {
				t.Fatal("the folder")
			}
		}
		getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
		var out, errs bytes.Buffer
		if code := userMain(wk, []string{"add", "alice"}, getenv, strings.NewReader("password\npassword\n"), &out, &errs); code != 0 {
			t.Fatalf("add alice: %d %q", code, errs.String())
		}
		b, _ := os.ReadFile(filepath.Join(dir, people.ConfigName()))
		if said := out.String(); !strings.Contains(string(b), "[user alice]") || strings.Contains(said, "restart") != folder ||
			folder && !strings.Contains(said, "without a login where it had none") {
			t.Errorf("folder %v: the file %q, said %q", folder, b, said)
		}
	}
}

// The first user added where private/ or groups/ hold folders to move:
// a running Zonewiki keeps the wiki's own MCP token until its next start,
// so the command doesn't say it no longer works, only that it ends then.
func TestTheFirstUserWaitingDoesNotEndTheWikisTokenYet(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "private", "alice"), 0o777); err != nil ||
		os.WriteFile(filepath.Join(dir, "private", "alice", "diary.md"), []byte("# D\n"), 0o666) != nil ||
		os.MkdirAll(filepath.Join(dir, people.StateDirName), 0o700) != nil ||
		os.WriteFile(filepath.Join(dir, people.ConfigName()), []byte("mcp-token = "+people.HashToken("tok")+"\n"), 0o600) != nil {
		t.Fatal("the folder and the token")
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	if code := userMain(wk, []string{"add", "alice"}, getenv, strings.NewReader("password\npassword\n"), &out, &errs); code != 0 {
		t.Fatalf("add alice: %d %q", code, errs.String())
	}
	if said := out.String(); strings.Contains(said, "The wiki's MCP token no longer works") ||
		!strings.Contains(said, "After the restart the wiki's MCP token no longer works") {
		t.Errorf("said %q", said)
	}
}

// A host command on a settings file with an error, which no running
// Zonewiki has read, doesn't know which users and groups there were: a
// change that mends the file would make dave a user without taking out
// the entry an earlier dave left in the main space's list, and he would be
// in it by his name alone. It is refused, and nothing is written: the file
// is mended first, then the user added.
func TestAHostCommandOnABrokenSettingsFileIsRefused(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	if code := userMain(wk, []string{"add", "alice", "--role", "admin"}, getenv, strings.NewReader("password\npassword\n"), &out, &errs); code != 0 {
		t.Fatalf("add alice: %d %q", code, errs.String())
	}
	main := filepath.Join(dir, ".zone", "spaces", "main")
	if err := os.WriteFile(main, []byte("members = alice:owns, dave:writes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, people.ConfigName())
	b, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	broken := string(b) + "\n[user dave]\npassword = " + people.HashPassword("dave-pw") + "\nrole = boss\n"
	for _, args := range [][]string{{"role", "dave", "editor"}, {"remove", "dave"}} {
		if err := os.WriteFile(config, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		errs.Reset()
		code := userMain(wiki.NewWiki(), args, getenv, strings.NewReader(""), &out, &errs)
		if code == 0 || !strings.Contains(errs.String(), "mend it by hand first, then try again") {
			t.Errorf("%v on a broken settings file: %d %q", args, code, errs.String())
		}
		if now, _ := os.ReadFile(config); string(now) != broken {
			t.Errorf("%v wrote the settings file: %q", args, now)
		}
		if now, _ := os.ReadFile(main); string(now) != "members = alice:owns, dave:writes\n" {
			t.Errorf("%v wrote the main space's list: %q", args, now)
		}
	}
}
