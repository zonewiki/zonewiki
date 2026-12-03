package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
