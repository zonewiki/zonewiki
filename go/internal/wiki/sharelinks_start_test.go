package wiki

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
)

// sharesPath: the file of wk's share links.
func sharesPath(wk *Wiki) string { return wk.Store.StatePath("share-links") }

// sharesLeft: a share link to a page of the main space by each of makers in
// wk's folder, as an earlier run left them; carol's cut off in a move.
func sharesLeft(t *testing.T, wk *Wiki, makers ...string) {
	t.Helper()
	var links []access.ShareLink
	for _, by := range makers {
		links = append(links, access.ShareLink{ID: "of-" + by, Hash: people.HashToken(by), Target: "main/p", By: by,
			Made: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), Moving: by == "carol"})
	}
	b, err := json.Marshal(links)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sharesPath(wk), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// What Zonewiki's own start (startKindChildRun) does with the share links an
// earlier run left, alice having been taken out while it was down: off, their
// file goes, or the start stops; on, those of who lost the right go and
// those a stop left moving, and a file that can't be read is said in the
// log, left as it is, and stops nothing.
func TestShareLinksAtAStart(t *testing.T) {
	t.Parallel()
	damaged := func(t *testing.T, path string) {
		if err := os.WriteFile(path, []byte("[{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(t *testing.T, path string) {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	expired := func(t *testing.T, path string) {
		var links []access.ShareLink
		err := json.Unmarshal([]byte(plaintest.FileText(t, path)), &links)
		for i := range links {
			links[i].Until = time.Now().Add(-time.Minute)
		}
		b, marshalErr := json.Marshal(links)
		if err := errors.Join(err, marshalErr, os.WriteFile(path, b, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		env  string
		set  func(t *testing.T, path string)
		left string // in the file after the start; "": no file
		says string // in the start's output
		open string // the line on how many are open ("": none), after "share links are on"
		stop bool
	}{
		"off":                     {env: "off", says: "every share link ended: 3"},
		"not set":                 {says: "every share link ended: 3"},
		"off, all past their end": {env: "off", set: expired, says: "the share links' file is removed: no link in it was open any more"},
		"off, damaged":            {env: "off", set: damaged, says: "every share link ended; how many isn't known"},
		"off, not to be removed": {env: "off", set: func(t *testing.T, path string) {
			gone(t, path)
			if err := os.MkdirAll(filepath.Join(path, "in it"), 0o700); err != nil {
				t.Fatal(err)
			}
		}, says: ".zone/share-links can't be removed", stop: true},
		"on":                 {env: "on", left: "of-bob", says: "lost the right to them or a stop cut off their move: 2", open: "open now: 1\n"},
		"on, damaged":        {env: "on", set: damaged, left: "[{", says: "ending the share links whose makers lost the right to them: ", open: "how many are open can't be told: "},
		"on, past their end": {env: "on", set: expired, left: "[]", open: "open now: 0\n"},
		"off, no file":       {env: "off", set: gone},
		"on, no file":        {env: "on", set: gone, open: "open now: 0\n"},
		"another word":       {env: "onn", left: "of-alice", says: "ZONE_SHARE_LINKS is", stop: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk, _ := configWiki(t, "[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n[user carol]\npassword = "+people.HashPassword("carol-pw")+"\n")
			grantsNamed(t, wk)
			sharesLeft(t, wk, "alice", "bob", "carol")
			if c.set != nil {
				c.set(t, sharesPath(wk))
			}
			wk.Settle()
			out, err := startKindChildRun(wk.Store.Cfg.Data, "ZONE_SHARE_LINKS="+c.env)
			if (err != nil) != c.stop || !strings.Contains(out, c.says) {
				t.Errorf("the start: %v, want it stopped: %v, saying %q\n%s", err, c.stop, c.says, out)
			}
			if on := strings.Count(out, "share links are on"); on != min(len(c.open), 1) || !strings.Contains(out, c.open) || strings.Contains(out, "move: 0") {
				t.Errorf("the start says %d times how many are open, want %q:\n%s", on, c.open, out)
			}
			if c.says == "" && c.open == "" && strings.Contains(out, "share link") || c.says == "" && c.left == "" && namingThere(sharesPath(wk)+".lock") {
				t.Errorf("a start without share links says or writes something of them:\n%s", out)
			}
			if c.stop && c.left == "" {
				return // what can't be removed is there
			}
			if c.left == "" {
				if namingThere(sharesPath(wk)) {
					t.Error("the share links' file is there")
				}
				return
			}
			text := plaintest.FileText(t, sharesPath(wk))
			if !strings.Contains(text, c.left) || !c.stop && (strings.Contains(text, "of-alice") || strings.Contains(text, "of-carol")) {
				t.Errorf("the share links after the start: %s; want %s", text, c.left)
			}
		})
	}
}

// A start of a wiki without users, which isn't named, ends the share links
// from a time it had some too, on or off.
func TestShareLinksAtAStartWithoutUsers(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{true, false} {
		wk := namingWiki(t, false)
		wk.Store.Cfg.ShareLinks = on
		sharesLeft(t, wk, "alice")
		if kind := wk.StartFromSettings(wk.Store.Settings()); kind != store.NotNamed {
			t.Fatalf("on %v: the start: %v", on, kind)
		}
		if namingThere(sharesPath(wk)) && strings.Contains(plaintest.FileText(t, sharesPath(wk)), "of-alice") {
			t.Errorf("on %v: the share link is left", on)
		}
	}
}
