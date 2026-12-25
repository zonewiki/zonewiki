package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
)

// zonewiki user remove refuses while the assistants' connections can't be
// read, before it changes anything: removed all the same, the user's
// connection was there again for whoever is added by the name later.
func TestUserRemoveRefusesWhileTheGrantsCantBeRead(t *testing.T) {
	wk, dir := wiki.NewWiki(), t.TempDir()
	run := func(input string, args ...string) (int, string) {
		var out, errs bytes.Buffer
		code := userMain(wk, args, func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }, strings.NewReader(input), &out, &errs)
		return code, errs.String()
	}
	run("", "list")
	startWikiFolder(t, wk)
	for _, name := range []string{"alice", "bob"} {
		if code, errs := run("s3cret-pw\ns3cret-pw\n", "add", name); code != 0 {
			t.Fatal(errs)
		}
	}
	config, grants := filepath.Join(dir, ".zone", "config"), filepath.Join(dir, ".zone", "grants")
	before, err := os.ReadFile(config)
	if err := errors.Join(err, os.Mkdir(grants, 0o700)); err != nil {
		t.Fatal(err)
	}
	code, errs := run("", "remove", "bob")
	after, err := os.ReadFile(config)
	if code == 0 || !strings.Contains(errs, ".zone/grants") || err != nil || !bytes.Equal(before, after) {
		t.Errorf("exit %d, %q (%v); want it refused, naming .zone/grants, and bob still a user", code, errs, err)
	}
	if _, err := os.Lstat(filepath.Join(dir, ".zone", "removed-users")); !os.IsNotExist(err) {
		t.Errorf("bob is noted as removed: %v", err)
	}
	// Read again, the connection ends with its user.
	text := `[{"id":"g1","user":"bob","client":"c","access":"x","made":"2026-01-01T00:00:00Z","refresh_expires":"2099-01-01T00:00:00Z"}]`
	if err := errors.Join(os.Remove(grants), os.WriteFile(grants, []byte(text), 0o600)); err != nil {
		t.Fatal(err)
	}
	if code, errs := run("", "remove", "bob"); code != 0 {
		t.Errorf("with the file back: %s", errs)
	}
	if left, err := wk.Access.ReadGrants(); err != nil || len(left) != 0 {
		t.Errorf("connections left: %v, %v", left, err)
	}
}

// zonewiki user remove refuses while the user's open invite can't be ended
// (.zone/links unreadable, or not to be written): removed all the same, the
// invite made a new user of the name, who got the old one's private files.
func TestUserRemoveRefusesWhileTheInviteCantBeEnded(t *testing.T) {
	for what, blocked := range map[string]string{"unwritable": "links.lock", "unreadable": "links"} {
		t.Run(what, func(t *testing.T) {
			wk, run := userRemoveWiki(t)
			if code, errs := run("", "invite", "carol"); code != 0 {
				t.Fatal(errs)
			}
			config, path := wk.Store.ConfigPath(), wk.Store.StatePath(blocked)
			// Added by hand, which doesn't look at the links.
			before := readFile(t, config) + "\n[user carol]\npassword = " + people.HashPassword("pw") + "\n"
			if err := errors.Join(settingsfile.Write(config, before), os.Rename(path, path+".kept"), os.Mkdir(path, 0o700)); err != nil {
				t.Fatal(err)
			}
			code, errs := run("", "remove", "carol")
			if code == 0 || !strings.Contains(errs, "carol isn't removed") || !strings.Contains(errs, ".zone/links") {
				t.Errorf("exit %d, %q; want it refused, naming .zone/links", code, errs)
			}
			if after := readFile(t, config); after != before {
				t.Errorf("the settings are changed: %s", after)
			}
			if err := errors.Join(os.Remove(path), os.Rename(path+".kept", path)); err != nil {
				t.Fatal(err)
			}
			if code, errs := run("", "remove", "carol"); code != 0 {
				t.Errorf("with the file back: %s", errs)
			}
			if links, _ := userRemoveOpen(t, wk); slices.Contains(links, "carol") {
				t.Errorf("links left: %v", links)
			}
		})
	}
}
