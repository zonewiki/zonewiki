package spaces

import (
	"cmp"
	"errors"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// Who another owner's change just lowered, or took off, changes nothing
// more in the space's file, though that change is written and not in effect
// yet: they are refused as in their next request. Who owns it still, and an
// admin whatever the list says, a list without an owner too, go ahead; but
// only an owner lists it, no admin who was one. One closed so changes no
// more.
func TestWhoManagesASpaceIsAskedOfItsFile(t *testing.T) {
	t.Parallel()
	const both = "alice:owns, bob:owns"
	type op struct {
		ended   string // the file's end: a closed space's
		admins  bool   // an admin who is no owner does it too
		do      func(wk *spacesTestWiki, user access.Asker, confirmed string) error
		written string // what it leaves in the file
	}
	ops := map[string]op{
		"members": {"", true, func(wk *spacesTestWiki, user access.Asker, yes string) error {
			list := []people.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}, {Who: "carl", Role: people.SpaceReads}}
			err := wk.formSaved(user, "recipes", list, yes)
			if err != nil && err.Error() == msgSpaceListChanged.With("recipes").String() { // opened before the change: opened again
				err = wk.formSaved(user, "recipes", list, yes)
			}
			return err
		}, "carl:reads"},
		"title": {"", true, func(wk *spacesTestWiki, user access.Asker, _ string) error {
			return wk.SpaceTitleOp(user, "recipes", "Mine")
		}, "title = Mine"},
		"listed": {"", false, func(wk *spacesTestWiki, user access.Asker, _ string) error {
			return wk.SpaceListedOp(user, "recipes", true)
		}, "listed = yes"},
		"archive": {"", true, func(wk *spacesTestWiki, user access.Asker, _ string) error {
			return wk.SpaceArchiveOp(user, "recipes", true)
		}, "archived = yes"},
		"close": {"", true, func(wk *spacesTestWiki, user access.Asker, yes string) (err error) {
			wk.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.EndSpaceOp(ph, user, "recipes", yes) })
			return err
		}, "ended = yes"},
		"reopen": {"ended = yes\n", true, func(wk *spacesTestWiki, user access.Asker, yes string) error {
			return restoreLocked(wk, user, "recipes", yes)
		}, "members"},
	}
	for name, o := range ops {
		for change, c := range map[string]struct {
			user, list string // who does it, and the list written meanwhile
			want       error  // nil: made
			was        string // the list before: both
			closed     bool   // closed meanwhile too
		}{
			"lowered":                {user: "bob", list: "alice:owns, bob:writes", want: refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceOwnersOnly, "recipes")},
			"taken off":              {user: "bob", list: "alice:owns", want: refusal.ErrNotFound},
			"an owner still":         {user: "bob", list: "bob:owns, alice:owns"},
			"an admin":               {user: "dana", list: "alice:owns"},
			"an admin, no owners":    {user: "dana", list: "alice:writes"},
			"an admin, no owner now": {user: "dana", list: "alice:owns", was: both + ", dana:owns"},
			"closed":                 {user: "bob", list: both, want: refusal.ErrNotFound, closed: true},
		} {
			if c.closed && (name == "close" || name == "reopen") {
				continue // nothing to refuse
			}
			if c.user == "dana" && !o.admins {
				if c.was == "" {
					continue // refused before it waits
				}
				c.want = refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceListedOwners, "recipes")
			}
			was, ended := cmp.Or(c.was, both), o.ended
			if c.closed {
				ended = "ended = yes\n"
			}
			t.Run(name+", "+change, func(t *testing.T) {
				t.Parallel()
				wk, _ := spacesConfig(t, "listed-spaces = yes\n"+userSection("alice", "")+userSection("bob", "")+userSection("carl", "")+userSection("dana", "role = admin\n"))
				spacesWriteSpace(t, wk, "recipes", "members = "+was+"\n"+o.ended)
				path := wk.StatePath(people.SpaceFilesDir, "recipes")
				written := false
				do := func(yes string) error {
					whileItWaits(wk, func() {
						written = true
						if err := os.WriteFile(path, []byte("members = "+c.list+"\n"+ended), 0o600); err != nil {
							t.Error(err)
						}
					})
					err := o.do(wk, access.AsUser(c.user), yes)
					wk.Store.FormatRefusal = nil
					return err
				}
				err := do("")
				var ask *shared.AskError
				for n := 0; n < 2 && errors.As(err, &ask) && c.want == nil; n++ { // twice: the first question was of the people before
					err = do(ask.Digest())
				}
				if !written {
					t.Fatal("refused before it waited, or never waited")
				}
				b, rerr := os.ReadFile(path)
				if rerr != nil {
					t.Fatal(rerr)
				}
				made := strings.Contains(string(b), o.written) && (o.ended == "" || !strings.Contains(string(b), "ended"))
				if c.want == nil && (err != nil || !made) {
					t.Errorf("not made: %v\n%s", err, b)
				}
				if c.want != nil && (err == nil || err.Error() != c.want.Error() && !(name == "reopen" && errors.Is(err, refusal.ErrNotFound)) || made) {
					t.Errorf("answered %v, want %v; made: %v", err, c.want, made)
				}
			})
		}
	}
}
