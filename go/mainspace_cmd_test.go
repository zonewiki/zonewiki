package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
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

// zonewiki user add of the first user asks what every naming door asks
// (HadUsersBefore): with a folder holding a page in private/ it refuses in
// the same words, before anything is written (no main space's file, the
// token kept, no line of it ending); else it writes the user, speaks of no
// restart, and the wiki's old MCP token line goes with it.
func TestTheFirstUserAddedAsksWhatANamingAsks(t *testing.T) {
	for _, folder := range []bool{true, false} {
		wk := wiki.NewWiki()
		dir := t.TempDir()
		if folder {
			if err := os.MkdirAll(filepath.Join(dir, "private", "alice"), 0o777); err != nil ||
				os.WriteFile(filepath.Join(dir, "private", "alice", "diary.md"), []byte("# D\n"), 0o666) != nil {
				t.Fatal("the folder")
			}
		}
		token := "mcp-token = " + people.HashToken("tok") + "\n"
		if err := os.MkdirAll(filepath.Join(dir, people.StateDirName), 0o700); err != nil ||
			os.WriteFile(filepath.Join(dir, people.ConfigName()), []byte(token), 0o600) != nil {
			t.Fatal("the token")
		}
		getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
		var out, errs bytes.Buffer
		code := userMain(wk, []string{"add", "alice"}, getenv, strings.NewReader("password\npassword\n"), &out, &errs)
		b, _ := os.ReadFile(filepath.Join(dir, people.ConfigName()))
		_, mainErr := os.Stat(filepath.Join(dir, people.StateDirName, people.SpaceFilesDir, place.MainSpaceFile))
		if folder {
			if code == 0 || !strings.Contains(errs.String(), "Zonewiki 0.8") || !strings.Contains(errs.String(), "rename private/ and groups/") ||
				string(b) != token || mainErr == nil || out.String() != "" {
				t.Errorf("with private/alice/: %d, said %q %q, the file %q, the main space's file there %v", code, out.String(), errs.String(), b, mainErr == nil)
			}
			continue
		}
		if said := out.String(); code != 0 || !strings.Contains(string(b), "[user alice]") || strings.Contains(said, "restart") ||
			!strings.Contains(said, "Took out the wiki's old MCP token lines") {
			t.Errorf("the file %q, said %q %q", b, said, errs.String())
		}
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
