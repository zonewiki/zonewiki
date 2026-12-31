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

// No new user is called me, none or anonymous: zonewiki user add and an
// invite refuse.
func TestReservedUserNames(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	var errs bytes.Buffer
	run := func(input string, args ...string) (int, string) {
		t.Helper()
		var out bytes.Buffer
		errs.Reset()
		code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, errs.String()
	}
	if code, errs := run("password\npassword\n", "add", "alice"); code != 0 {
		t.Fatalf("add alice: %d %q", code, errs)
	}
	for _, name := range []string{"me", "none", "anonymous"} {
		if code, errs := run("password\npassword\n", "add", name); code == 0 || !strings.Contains(errs, "can't be a user name") {
			t.Errorf("add %s: %d %q", name, code, errs)
		}
		if code, errs := run("", "invite", name); code == 0 || !strings.Contains(errs, "can't be a user name") {
			t.Errorf("invite %s: %d %q", name, code, errs)
		}
	}
	if code, errs := run("password\npassword\n", "add", "men"); code != 0 {
		t.Errorf("add men: %d %q", code, errs)
	}
	// Nor does a settings file written by hand have one: it is refused, naming the line.
	hash := people.HashPassword("p")
	for _, name := range []string{"me", "none", "anonymous"} {
		f, err := people.ParseConfig("[user alice]\npassword = " + hash + "\n\n[user " + name + "]\npassword = " + hash + "\n")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := people.LoadSettings(f); err == nil || !strings.Contains(err.Error(), "can't be a user name") || !strings.Contains(err.Error(), "line 4") {
			t.Errorf("a file with [user %s]: %v", name, err)
		}
	}
}

// Disabling or removing a user says how many open tasks they still have in
// the main space.
func TestUserCommandsNameTheTasksToHandOn(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	var errs bytes.Buffer
	run := func(input string, args ...string) (int, string) {
		t.Helper()
		var out bytes.Buffer
		errs.Reset()
		code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, out.String() + errs.String()
	}
	for _, name := range []string{"alice", "bob", "carol", "dave"} {
		if code, out := run("password\npassword\n", "add", name); code != 0 {
			t.Fatalf("add %s: %d %q", name, code, out)
		}
	}
	startWikiFolder(t, wk)
	if err := os.MkdirAll(filepath.Join(dir, "main", "_tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	tasks := `[{"id": "a", "title": "One", "assignee": "bob"}, {"id": "b", "title": "Two", "assignee": "bob"},
		{"id": "c", "title": "Done", "assignee": "bob", "closed_at": "2026-01-02T10:00:00"}, {"id": "d", "title": "Hers", "assignee": "carol"}]`
	if err := os.WriteFile(filepath.Join(dir, "main", "_tasks", "tasks.json"), []byte(tasks), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := run("", "disable", "bob"); code != 0 || !strings.Contains(out, "2 open tasks in the main space are assigned to bob") ||
		!strings.Contains(out, "/tasks?assignee=bob") {
		t.Errorf("disable bob: %d %q", code, out)
	}
	if code, out := run("", "remove", "carol"); code != 0 || !strings.Contains(out, "1 open task in the main space is assigned to carol and now counts as no one's") {
		t.Errorf("remove carol: %d %q", code, out)
	}
	// dave has none in the main space, and isn't said to have none at all;
	// tasks that can't be read are said, and he is removed all the same.
	if code, out := run("", "disable", "dave"); code != 0 || !strings.Contains(out, "No open task in the main space is assigned to dave. Tasks in other spaces aren't counted") {
		t.Errorf("disable dave: %d %q", code, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "main", "_tasks", "tasks.json"), []byte("{not tasks"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := run("", "remove", "dave"); code != 0 || !strings.Contains(out, "Removed dave") || !strings.Contains(errs.String(), "couldn't be counted") {
		t.Errorf("remove dave, the tasks unreadable: %d %q", code, out)
	}
}
