package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki/wikitest"
)

// user and space on a folder in format 4 take it as the start does
// (TakeFolder, then its stores read by its settings): user remove names
// alice's stores' folders, and space refuses where the stores can't be
// read (a listed space's folder a file), as the start does.
func TestCommandsTakeFolderFormat4(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	data := wk.Store.Cfg.Data
	for rel, text := range map[string]string{
		store.FormatFileName:                   "4\n",
		people.SpaceFileName("~alice/journal"): "title = Journal\n",
		"main/home.md":                         "# Home\n",
		"~/alice/home/index.md":                "# Alice\n",
		"~/alice/journal/day.md":               "# Day\n",
		"ops/notes.md":                         "# Notes\n",
	} {
		p := filepath.Join(data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{"main", "~/alice/home", "~/alice/journal"} {
		if out, err := exec.Command("git", "init", "-q", filepath.Join(data, filepath.FromSlash(d))).CombinedOutput(); err != nil {
			t.Fatalf("git init %s: %v %s", d, err, out)
		}
		transferReposListed(t, data, d)
	}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": data}[k] }
	var out, errs bytes.Buffer
	if code := userMain(wk, []string{"remove", "alice"}, getenv, strings.NewReader(""), &out, &errs); code != 0 {
		t.Fatalf("user remove alice: %d, %q", code, errs.String())
	}
	if want := "Their files stay in the wiki, seen by no one: ~/alice/home/, ~/alice/journal/."; !strings.Contains(out.String(), want) {
		t.Errorf("user remove alice said %q, want %q", out.String(), want)
	}
	if err := os.WriteFile(filepath.Join(data, filepath.FromSlash(people.SpaceFileName("dev"))), []byte("title = Dev\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "dev"), []byte("not a folder\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	errs.Reset()
	if code := spaceMain(wk, []string{"list"}, getenv, &out, &errs); code == 0 || !strings.Contains(errs.String(), "is no folder") {
		t.Errorf("space list with dev's folder a file: %d, %q, %q; want it refused as the start is", code, out.String(), errs.String())
	}
}
