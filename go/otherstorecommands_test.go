package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// otherStoreCommand: the command run (user, space, group or config, by
// the first of args) on the wiki in dir, as zonewiki runs it; its exit
// code and what it said on stderr.
func otherStoreCommand(t *testing.T, dir string, args ...string) (int, string) {
	t.Helper()
	wk := wiki.NewWiki()
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	in := strings.NewReader("s3cret-pw\ns3cret-pw\n")
	code := map[string]func() int{
		"user":   func() int { return userMain(wk, args[1:], getenv, in, &out, &errs) },
		"space":  func() int { return spaceMain(wk, args[1:], getenv, &out, &errs) },
		"group":  func() int { return groupMain(wk, args[1:], getenv, &out, &errs) },
		"config": func() int { return configMain(wk, args[1:], getenv, in, &out, &errs) },
	}[args[0]]()
	return code, errs.String()
}

// The commands of Zonewiki's own build don't use a folder that holds the
// SQLite store's database, as its start doesn't (OtherStoreError): no
// user, space or setting is written beside a wiki kept in wiki.db.
func TestTheCommandsRefuseTheOtherStoresFolder(t *testing.T) {
	for _, args := range [][]string{{"user", "add", "bob"}, {"space", "list"}, {"group", "list"}, {"config", "set", "locale", "de"}} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "wiki.db"), nil, 0o666); err != nil {
			t.Fatal(err)
		}
		code, errs := otherStoreCommand(t, dir, args...)
		if code == 0 || !strings.Contains(errs, "wiki.db") {
			t.Errorf("%s: exit %d, %q; want refused for wiki.db", args, code, errs)
		}
		if _, err := os.Stat(filepath.Join(dir, ".zone")); err == nil {
			t.Errorf("%s: .zone written beside wiki.db", args)
		}
	}
}

// zonewiki eval reads the wiki as the start does, so it refuses the
// other store's folder too, before the store opens or writes anything.
func TestEvalRefusesTheOtherStoresFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "wiki.db"), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ZONE_DATA", dir)
	var out, errs bytes.Buffer
	if code := evalMain(wiki.NewWiki(), []string{filepath.Join(dir, "questions.json")}, &out, &errs); code == 0 || !strings.Contains(errs.String(), "wiki.db") {
		t.Errorf("eval: exit %d, %q; want refused for wiki.db", code, errs.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".zone")); err == nil {
		t.Error("eval: .zone written beside wiki.db")
	}
}
