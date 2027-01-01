package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
)

// What zonewiki user add says and writes where nobody is in the main space.
const (
	justMeSays = "No one is in the main space. To share pages later: Spaces, Add the main space…\n"
	justMeList = "members = \n"
)

// justMeUser: zonewiki user with args on the wiki in dir, the password given
// twice on stdin: its exit code, stdout and stderr.
func justMeUser(dir string, args ...string) (int, string, string) {
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	code := userMain(wiki.NewWiki(), slices.Clone(args), getenv, strings.NewReader("password\npassword\n"), &out, &errs)
	return code, out.String(), errs.String()
}

// justMePut: text in the file rel of dir, as a hand or a stopped command
// leaves it.
func justMePut(t *testing.T, dir, rel, text string) {
	t.Helper()
	at := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// --just-me, before the name or after it, adds the first user, an admin,
// with nobody in the main space, and says so; a later plain add leaves the
// list and speaks no more of it.
func TestUserAddJustMe(t *testing.T) {
	main := people.SpaceFileName(place.MainSpaceFile)
	for _, args := range [][]string{{"add", "alice", "--just-me"}, {"add", "--just-me", "alice"}, {"add", "alice", "--role", "admin", "-just-me"}} {
		dir := t.TempDir()
		code, out, errs := justMeUser(dir, args...)
		if code != 0 || !strings.HasSuffix(out, "\n"+justMeSays) {
			t.Fatalf("%v: %d %q %q", args, code, out, errs)
		}
		if got := userAddLostText(t, dir, main); got != justMeList {
			t.Errorf("%v: the main space's list %q", args, got)
		}
		if got := userAddLostText(t, dir, people.ConfigName()); !strings.Contains(got, "[user alice]") || !strings.Contains(got, "role = admin") {
			t.Errorf("%v: the settings %q", args, got)
		}
		if code, out, errs := justMeUser(dir, "add", "bob"); code != 0 || strings.Contains(out, "main space") || userAddLostText(t, dir, main) != justMeList {
			t.Errorf("%v, then bob: %d %q %q", args, code, out, errs)
		}
	}
}

// --just-me is refused where it can't be kept, before the password is asked
// (its question isn't said) and with nothing written: for a second user,
// another role than admin, a wiki that isn't new; and as a word of the
// usage on another command, as an unknown flag is.
func TestUserAddJustMeRefused(t *testing.T) {
	userAddLostSkip(t)
	const first = "[user bob]\npassword = x\nrole = admin\n"
	for name, c := range map[string]struct {
		config, rel, text string
		args              []string
		code              int
		says              string
	}{
		"a second user":   {first, "", "", []string{"add", "alice", "--just-me"}, 1, "--just-me is for a new wiki's first user"},
		"an editor":       {"", "", "", []string{"add", "alice", "--just-me", "--role", "editor"}, 1, "leave --role out"},
		"a page":          {"", "main/plans.md", "# Plans\n", []string{"add", "alice", "--just-me"}, 1, "main/plans.md is in it"},
		"a list":          {"", people.SpaceFileName(place.MainSpaceFile), "members = bob:owns\n", []string{"add", "alice", "--just-me"}, 1, "is a list of its own"},
		"passwd":          {first, "", "", []string{"passwd", "bob", "--just-me"}, 2, "Usage: zonewiki user"},
		"an unknown flag": {"", "", "", []string{"add", "alice", "--just-us"}, 2, "Usage: zonewiki user"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if c.rel != "" {
				userAddLostStarted(t, dir, "").Settle()
				justMePut(t, dir, c.rel, c.text)
			}
			if c.config != "" {
				justMePut(t, dir, people.ConfigName(), strings.Replace(c.config, "= x", "= "+people.HashPassword("bob-pw"), 1))
			}
			list := people.SpaceFileName(place.MainSpaceFile)
			config, main := userAddLostText(t, dir, people.ConfigName()), userAddLostText(t, dir, list)
			code, out, errs := justMeUser(dir, c.args...)
			if code != c.code || out != "" || !strings.Contains(errs, c.says) || strings.Contains(errs, "assword:") {
				t.Errorf("%d %q %q", code, out, errs)
			}
			if got := userAddLostText(t, dir, people.ConfigName()); got != config {
				t.Errorf("the settings written: %q", got)
			}
			if got := userAddLostText(t, dir, list); got != main {
				t.Errorf("the main space's list written: %q", got)
			}
		})
	}
}

// What a plain user add of the first user says of the main space, and how it
// leaves the list: closed where a --just-me stopped before its user, or the
// list is gone and the spaces' log names it, and how to open it, for who is no
// admin by one; nothing on a new wiki, of an empty list the next start
// writes, or of one prepared by hand, which waits for its users.
func TestUserAddSaysNobodyIsInTheMainSpace(t *testing.T) {
	userAddLostSkip(t)
	const gone = "(none)"
	main := people.SpaceFileName(place.MainSpaceFile)
	byHand := []string{"add", "anna", "--role", "editor"}
	for name, c := range map[string]struct {
		stopped    bool   // after a --just-me stopped before its user
		list       string // then put there, gone for none
		args       []string
		left, says string // "" for nothing said of the main space
	}{
		"stopped":                     {true, justMeList, []string{"add", "anna"}, justMeList, justMeSays},
		"stopped, for an editor":      {true, justMeList, byHand, justMeList, "No one is in the main space. To share pages later, an admin adds it: Spaces, Add the main space…\n"},
		"lost":                        {true, gone, []string{"add", "anna"}, gone, main + " isn't there: the main space is no one's, and no one sees it. Write who is in it into that file, as a new wiki has it (members = everyone:writes, admins:owns)"},
		"emptied after a stop":        {true, "", []string{"add", "anna"}, "", main + " lets no user in: the main space is no one's"},
		"new":                         {false, gone, []string{"add", "anna"}, "members = everyone:writes, admins:owns\n", ""},
		"a write cut off":             {false, "", []string{"add", "anna"}, "", ""},
		"prepared for another":        {false, "members = bob:owns\n", []string{"add", "anna"}, "members = bob:owns\n", ""},
		"prepared, and for no editor": {false, "members = admins:owns\n", byHand, "members = admins:owns\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			userAddLostStarted(t, dir, "").Settle()
			if c.stopped {
				if code, _, errs := justMeUser(dir, "add", "alice", "--just-me"); code != 0 {
					t.Fatal(errs)
				}
				if err := os.Remove(filepath.Join(dir, people.ConfigName())); err != nil {
					t.Fatal(err)
				}
			}
			if c.list != gone {
				justMePut(t, dir, main, c.list)
			} else if c.stopped {
				if err := os.Remove(filepath.Join(dir, filepath.FromSlash(main))); err != nil {
					t.Fatal(err)
				}
			}
			code, out, errs := justMeUser(dir, c.args...)
			if code != 0 || !strings.Contains(out, "\n"+c.says) || c.says == "" && strings.Contains(out, "main space") {
				t.Errorf("%d %q %q", code, out, errs)
			}
			if got := userAddLostText(t, dir, main); got != c.left {
				t.Errorf("the main space's list %q", got)
			}
			if c.list == "" { // what was said holds at the next start
				userAddLostStarted(t, dir, userAddLostText(t, dir, people.ConfigName())).Settle()
				if got := userAddLostText(t, dir, main); (got == "") != c.stopped {
					t.Errorf("after the next start: %q", got)
				}
			}
		})
	}
}

// --just-me writes no list before the save's lock: where a page came while
// the password was asked, the save refuses the answer, and neither a user nor
// a list, the first one for everyone neither, is left.
func TestUserAddJustMeRefusedAtTheSaveWritesNothing(t *testing.T) {
	userAddLostSkip(t)
	dir := t.TempDir()
	userAddLostStarted(t, dir, "").Settle()
	config := userAddLostText(t, dir, people.ConfigName())
	in := &userAddLostPrompt{text: strings.NewReader("password\npassword\n"), then: func() { justMePut(t, dir, "main/plans.md", "# Plans\n") }}
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	code := userMain(wiki.NewWiki(), []string{"add", "alice", "--just-me"}, getenv, in, &out, &errs)
	if code != 1 || out.String() != "" || !strings.Contains(errs.String(), "main/plans.md is in it") {
		t.Errorf("%d %q %q", code, out.String(), errs.String())
	}
	for rel, was := range map[string]string{people.ConfigName(): config, people.SpaceFileName(place.MainSpaceFile): "(none)"} {
		if got := userAddLostText(t, dir, rel); got != was {
			t.Errorf("%s written: %q", rel, got)
		}
	}
}
