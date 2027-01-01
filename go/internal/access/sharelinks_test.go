package access

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store"
)

var shareNoon = time.Date(2026, 5, 4, 12, 0, 0, 0, time.UTC)

// shareWiki: the main space, which everyone writes in, and dev, which alice
// owns, bob writes in and rita reads; vera is a viewer, dora disabled, erin
// in no list by name; and the time, to set. No set of settings is swept as
// it is taken (sweepTaken), so that a test sees what comes before the sweep.
func shareWiki(t *testing.T) (*Access, *time.Time) {
	t.Helper()
	ac := testAccess(t, nil)
	ac.ListsTaken = func(*people.Settings) {}
	now := clock(t, ac, shareNoon)
	withUsers(t, ac, "alice", "bob", "rita", "vera", "dora", "erin")
	ac.Settings().Users["vera"].Role = people.RoleViewer
	ac.Settings().Users["dora"].Disabled = true
	writeSpaceFile(t, ac, "main", "members = everyone:writes\n")
	writeSpaceFile(t, ac, "dev", "members = alice:owns, bob:writes, rita:reads, vera:writes\n")
	return ac, now
}

// shareUser: the settings in effect with name's account as u (nil: none),
// a new set, put in effect.
func shareUser(ac *Access, name string, u *people.User) *people.Settings {
	users := maps.Clone(ac.Settings().Users)
	if users[name] = u; u == nil {
		delete(users, name)
	}
	s := ac.Settings().WithUsers(users)
	ac.Current.Store(s)
	return s
}

// shareUnswept: a new set, as one whose sweep has just begun.
func shareUnswept(ac *Access) *people.Settings {
	s := ac.Settings().WithUsers(ac.Settings().Users)
	ac.sharesUnswept.Lock()
	defer ac.sharesUnswept.Unlock()
	ac.sharesUnswept.sets = append(ac.sharesUnswept.sets, s)
	return s
}

func shareMade(t *testing.T, ac *Access, user, target string, folder bool) (string, ShareLink) {
	t.Helper()
	token, l, err := ac.MakeShare(AsUser(user), target, folder, 90)
	if err != nil {
		t.Fatalf("%s's link to %s: %v", user, target, err)
	}
	return token, l
}

// shareOpens: whether the link opens now, FindShare and OpenShares saying the
// same of it, or OpenShares, with a set not swept, that it can't be told, and
// SharesToList too, which lists it whether it opens or not; a
// failure to tell of FindShare's ends the test.
func shareOpens(t *testing.T, ac *Access, token string) bool {
	t.Helper()
	_, err := ac.FindShare(token, ac.Settings())
	if err != nil && !errors.Is(err, ErrNoShare) {
		t.Fatal(err)
	}
	is := func(l ShareLink) bool { return l.Hash == people.HashToken(token) }
	if all, opens, listErr := ac.SharesToList(ac.Settings()); listErr != nil || slices.ContainsFunc(all, func(l ShareLink) bool { return is(l) && opens(l) != (err == nil) }) {
		t.Errorf("the link listed to who may end it: %v; it opens: %v, and it is said not to, or the other way", listErr, err == nil)
	}
	open, listErr := ac.OpenShares(ac.Settings())
	if errors.Is(listErr, errSharesUnswept) && len(ac.unsweptShares()) > 0 {
		return err == nil
	}
	if listed := slices.ContainsFunc(open, is); listErr != nil || listed != (err == nil) {
		t.Errorf("the link is among the open ones: %v, %v; it opens: %v", listed, listErr, err == nil)
	}
	return err == nil
}

// shareTargets: what each link in the file leads to, "~" before one moving.
func shareTargets(t *testing.T, ac *Access) []string {
	t.Helper()
	links, err := ac.Shares()
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, l := range links {
		out = append(out, map[bool]string{true: "~"}[l.Moving]+l.Target)
	}
	return out
}

// The file has the token's hash alone, for no one else to read; the token
// opens the link, and nothing else does, the hash neither.
func TestAShareLinkIsKeptByItsHash(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	token, l := shareMade(t, ac, "bob", "dev/plan", false)
	other, _ := shareMade(t, ac, "erin", "main/plans", true)
	path := ac.StatePath("share-links")
	text := plaintest.FileText(t, path)
	if strings.Contains(text, token) || strings.Contains(text, other) || !strings.Contains(text, people.HashToken(token)) {
		t.Error("the file has a token, or lacks its hash")
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v, %v; want 0600", fi, err)
	}
	if strings.Contains(token, l.ID) {
		t.Error("the ID, which the log has, is a part of the token")
	}
	if got, err := ac.FindShare(token, ac.Settings()); err != nil || got != l || got.Target != "dev/plan" || got.By != "bob" || got.Folder {
		t.Errorf("found %+v, %v; want %+v", got, err, l)
	}
	for what, given := range map[string]string{"empty": "", "wrong": store.NewToken(), "the hash": l.Hash, "the id": l.ID, "in capitals": strings.ToUpper(token)} {
		if _, err := ac.FindShare(given, ac.Settings()); !errors.Is(err, ErrNoShare) {
			t.Errorf("a token that is %s: %v", what, err)
		}
	}
	if _, err := ac.FindShare(token, nil); !errors.Is(err, ErrNoShare) {
		t.Errorf("without settings: %v", err)
	}
	if got := shareTargets(t, ac); !slices.Equal(got, []string{"dev/plan", "main/plans"}) {
		t.Errorf("listed: %q", got)
	}
}

// A link is made for 7, 30 or 90 days and ends then to the second, however
// far on the file says; before it was made (a clock set back) it opens
// nothing, and is listed still, to be revoked.
func TestAShareLinkEnds(t *testing.T) {
	t.Parallel()
	ac, now := shareWiki(t)
	for _, days := range []int{-7, 0, 1, 8, 91, 365} {
		if token, _, err := ac.MakeShare(AsUser("bob"), "dev/plan", false, days); !errors.Is(err, ErrShareDays) || token != "" {
			t.Errorf("for %d days: %v", days, err)
		}
	}
	for _, days := range []int{7, 30, 90} {
		*now = shareNoon
		token, _, err := ac.MakeShare(AsUser("bob"), "dev/plan", false, days)
		if err != nil {
			t.Fatal(err)
		}
		if days == 90 { // a kept end beyond the longest is cut
			path := ac.StatePath("share-links")
			text := strings.ReplaceAll(plaintest.FileText(t, path), `"until": "2026-`, `"until": "2036-`)
			if err := os.WriteFile(path, []byte(text), 0o600); err != nil || !strings.Contains(text, "2036-") {
				t.Fatal(err)
			}
		}
		end := shareNoon.AddDate(0, 0, days)
		for _, c := range []struct {
			at            time.Time
			opens, listed bool
		}{{shareNoon.Add(-time.Second), false, true}, {shareNoon, true, true}, {end.Add(-time.Second), true, true}, {end, false, false}} {
			*now = c.at
			if opens, listed := shareOpens(t, ac, token), len(shareTargets(t, ac)) == 1; opens != c.opens || listed != c.listed {
				t.Errorf("for %d days, at %s: opens %v, listed %v; want %v, %v", days, c.at, opens, listed, c.opens, c.listed)
			}
		}
		if n, err := ac.SweepSharesAtStart(ac.Settings()); n != 0 || err != nil {
			t.Errorf("at the start, the link ended: %d, %v", n, err)
		}
		*now = shareNoon
		if got := shareTargets(t, ac); len(got) != 0 {
			t.Errorf("ended before a start, the clock set back after it: %q", got)
		}
	}
}

// A file that can't be read, or isn't whole, is an error to everything that
// asks it, never "no links", and is left as it is; only the end of all links
// takes it away. Without a file there are no links, and none is made.
func TestADamagedShareFileIsAnError(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	path := ac.StatePath("share-links")
	asks := func() map[string]error {
		_, find := ac.FindShare(store.NewToken(), ac.Settings())
		if open, err := ac.OpenShares(ac.Settings()); (err == nil) != errors.Is(find, ErrNoShare) || len(open) > 0 {
			t.Errorf("the open links: %v, %v, where a link is answered %v", open, err, find)
		}
		_, list := ac.Shares()
		_, revoke := ac.RevokeShare("x", func(ShareLink) bool { return true })
		_, lift := ac.LiftShares([]string{"dev/plan"}, "", nil)
		_, sweep := ac.sweepShares(ac.Settings(), false)
		_, user := ac.EndSharesOf("bob")
		return map[string]error{"end bob's": user, "find": find, "list": list, "revoke": revoke, "lift": lift, "sweep": sweep}
	}
	for what, err := range asks() {
		if want := map[string]error{"find": ErrNoShare, "revoke": ErrNoShare}[what]; !errors.Is(err, want) {
			t.Errorf("%s without a file: %v, want %v", what, err, want)
		}
	}
	if n, err := ac.EndAllShares(); n != 0 || err != nil {
		t.Errorf("end all without a file: %d, %v", n, err)
	}
	if left, _ := filepath.Glob(path + "*"); len(left) > 0 {
		t.Errorf("made for no link: %q", left)
	}

	_, l := shareMade(t, ac, "bob", "dev/plan", false)
	good := plaintest.FileText(t, path)
	twice := func(of, as string) string { // the entry again, with of as as
		entry := strings.Trim(strings.TrimSpace(good), "[]")
		return "[" + entry + "," + strings.Replace(entry, of, as, 1) + "]\n"
	}
	write := func(text string) func() error {
		return func() error { return os.WriteFile(path, []byte(text), 0o600) }
	}
	cases := map[string]func() error{
		"empty": write(""), "null": write("null\n"), "torn": write(good[:len(good)/2]), "an object": write("{}"),
		"a null entry": write("[null]"), "an empty entry": write("[{}]"),
		"a plain token":  write(strings.Replace(good, "sha256:", "", 1)),
		"no end":         write(strings.Replace(good, `"until"`, `"untl"`, 1)),
		"no maker":       write(strings.Replace(good, `"bob"`, `""`, 1)),
		"no id":          write(strings.Replace(good, `"id"`, `"idd"`, 1)),
		"no target":      write(strings.Replace(good, `"target"`, `"targt"`, 1)),
		"no made":        write(strings.Replace(good, `"made"`, `"mde"`, 1)),
		"no moving":      write(strings.Replace(good, `"moving"`, `"movng"`, 1)),
		"moving null":    write(strings.Replace(good, `"moving": false`, `"moving": null`, 1)),
		"no folder":      write(strings.Replace(good, `"folder"`, `"foldr"`, 1)),
		"an id twice":    write(twice(l.Hash, people.HashToken("another"))),
		"a hash twice":   write(twice(l.ID, "another")),
		"a folder there": func() error { return os.Mkdir(path, 0o700) },
		"a link nowhere": func() error { return os.Symlink(path+".away", path) },
	}
	for what, set := range cases {
		if err := errors.Join(os.Remove(path), set()); err != nil {
			t.Fatal(err)
		}
		was, _ := os.ReadFile(path)
		errs := asks()
		_, _, errs["make"] = ac.MakeShare(AsUser("bob"), "dev/plan", false, 7)
		for who, err := range errs {
			if err == nil || errors.Is(err, ErrNoShare) || errors.Is(err, ErrShareRefused) {
				t.Errorf("%s, %s: %v, want that it can't be read", what, who, err)
			}
		}
		if is, _ := os.ReadFile(path); string(is) != string(was) {
			t.Errorf("%s: written over", what)
		}
		if n, err := ac.EndAllShares(); n != -1 || err != nil {
			t.Errorf("%s: end all: %d, %v; want -1", what, n, err)
		}
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: still there after the end of all: %v", what, err)
		}
		if err := write(good)(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(ac.GrantsPath(), []byte("null\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if grants, err := ac.ReadGrants(); len(grants) != 0 || err != nil {
		t.Errorf("connections' file with null, as ever an empty list: %v, %v", grants, err)
	}
}

// The end of all links takes the file away, and says how many there were;
// where it can't, it says so by the file's name in the wiki.
func TestEveryShareLinkEnds(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	token, _ := shareMade(t, ac, "bob", "dev/plan", false)
	shareMade(t, ac, "bob", "main/plans", true)
	if n, err := ac.EndAllShares(); n != 2 || err != nil || shareOpens(t, ac, token) {
		t.Errorf("%d ended, %v", n, err)
	}

	shareMade(t, ac, "bob", "dev/plan", false)
	path := ac.StatePath("share-links")
	unlock, err := store.LockFile(path + ".lock") // the removal held up
	if err != nil {
		t.Fatal(err)
	}
	ended := make(chan error)
	go func() {
		_, err := ac.EndAllShares()
		ended <- err
	}()
	held := 0
	for range 500 { // until the removal has the links' lock, and waits
		time.Sleep(5 * time.Millisecond)
		if held++; ac.sharesMu.TryLock() {
			ac.sharesMu.Unlock()
			held = 0
		}
		if held == 4 {
			break
		}
	}
	late := shareUnswept(ac)
	unlock()
	if err := <-ended; err != nil || held < 4 {
		t.Errorf("the end of all beside another's change: %v; it took the lock: %v", err, held == 4)
	}
	if !slices.Contains(ac.unsweptShares(), late) {
		t.Error("settings to be swept as the end of all ran are forgotten")
	}
	if err := os.MkdirAll(filepath.Join(path, "in it"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.EndAllShares(); err == nil || !strings.Contains(err.Error(), ".zone/share-links") || strings.Contains(err.Error(), ac.Cfg.Data) {
		t.Errorf("a file that can't be removed: %v", err)
	}
}

// Who may make a link, and to what: who writes there, as they ask, with an
// account of their own; never to a guide, a whole space or a private one.
func TestWhoMakesAShareLink(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	readOnly, elsewhere := AsUser("bob"), AsUser("bob").WithSpaces([]string{"main"})
	readOnly.ReadOnly = true
	page, folder := false, true
	for _, c := range []struct {
		user   Asker
		target string
		folder bool
		may    bool
	}{
		{AsUser("bob"), "dev/plan", page, true},
		{AsUser("alice"), "dev/plans", folder, true},
		{AsUser("erin"), "main/a/b", page, true},
		{AsUser("bob"), "dev/agents", folder, true}, // a folder's name makes no guide
		{elsewhere, "main/a", page, true},
		{AsUser("rita"), "dev/plan", page, false},
		{AsUser("vera"), "dev/plan", page, false},
		{AsUser("vera"), "main/plans", folder, false},
		{AsUser("erin"), "dev/plan", page, false},
		{AsUser("erin"), "dev/plans", folder, false},
		{AsUser("dora"), "main/a", page, false},
		{AsUser("ghost"), "main/a", page, false},
		{AsUser(store.Visitor), "main/a", page, false},
		{Asker{}, "main/a", page, false},
		{readOnly, "main/a", page, false},
		{readOnly, "main/plans", folder, false},
		{elsewhere, "dev/plan", page, false},
		{elsewhere, "dev/plans", folder, false},
		{AsUser("alice"), "dev/agents", page, false},
		{AsUser("alice"), "dev/x/CLAUDE", page, false},
		{AsUser("alice"), "main/wiki-guide", page, false},
		{AsUser("bob"), "main", folder, false},
		{AsUser("bob"), "dev", folder, false},
		{AsUser("bob"), "~/bob/home/a", page, false},
		{AsUser("bob"), "~/bob/home/plans", folder, false},
		{AsUser("bob"), "dev/../main/a", page, false},
		{AsUser("bob"), "Dev/plan", page, false},
		{AsUser("bob"), "dev/plan.md", page, false}, // a file's name, no slug
		{AsUser("bob"), "dev/agents.md", page, false},
		{AsUser("bob"), "dev/plans/", folder, false},
		{AsUser("bob"), "nospace/plan", page, false},
		{AsUser("bob"), "", folder, false},
	} {
		token, _, err := ac.MakeShare(c.user, c.target, c.folder, 7)
		if c.may && (err != nil || !shareOpens(t, ac, token)) || !c.may && (!errors.Is(err, ErrShareRefused) || token != "") {
			t.Errorf("%q, %+v (folder %v): %v; want it made: %v", c.target, c.user, c.folder, err, c.may)
		}
	}
	if got := shareTargets(t, ac); len(got) != 5 {
		t.Errorf("in the file: %q", got)
	}
}

// A space has at most fifty open links, those moving among them, those that
// ended not; another space has its own.
func TestASpaceHasFiftyShareLinks(t *testing.T) {
	t.Parallel()
	ac, now := shareWiki(t)
	for i := range sharesInSpace {
		shareMade(t, ac, "bob", fmt.Sprintf("dev/p%d", i), i%2 == 0)
	}
	if lifted, err := ac.LiftShares([]string{"dev/p1"}, "", nil); len(lifted) != 1 || err != nil {
		t.Fatal(lifted, err)
	}
	if token, _, err := ac.MakeShare(AsUser("alice"), "dev/more", false, 7); !errors.Is(err, ErrSharesFull) || token != "" {
		t.Errorf("the 51st: %v", err)
	}
	shareMade(t, ac, "bob", "main/more", false)
	*now = shareNoon.Add(shareLongest)
	shareMade(t, ac, "alice", "dev/more", false)
	if got := shareTargets(t, ac); !slices.Equal(got, []string{"dev/more"}) {
		t.Errorf("after the others' end: %q", got)
	}
}

// Whatever ends the maker's right ends their link: at once where it is
// looked at, and for good with the sweep of the settings that ended it, also
// where the right is back before that sweep runs. A space whose file can't
// be read, or isn't there, for a while only refuses it meanwhile.
func TestAShareLinkEndsWithItsMakersRight(t *testing.T) {
	t.Parallel()
	user := func(name string, u *people.User) func(*testing.T, *Access) {
		return func(_ *testing.T, ac *Access) { shareUser(ac, name, u) }
	}
	file := func(space, text string) func(*testing.T, *Access) {
		return func(t *testing.T, ac *Access) { writeSpaceFile(t, ac, space, text) }
	}
	both := func(a, b func(*testing.T, *Access)) func(*testing.T, *Access) {
		return func(t *testing.T, ac *Access) { a(t, ac); b(t, ac) }
	}
	gone := func(space string) func(*testing.T, *Access) {
		return func(t *testing.T, ac *Access) {
			if err := os.Remove(ac.StatePath(people.SpaceFilesDir, space)); err != nil {
				t.Fatal(err)
			}
			ac.TakeSpacesNow()
		}
	}
	folderGone := func(t *testing.T, ac *Access) {
		dir := ac.StatePath(people.SpaceFilesDir)
		if err := os.Rename(dir, dir+".away"); err != nil {
			t.Fatal(err)
		}
		ac.TakeSpacesNow()
	}
	broken := file("dev", "no line of it\n")
	unlisted := func(t *testing.T, ac *Access) {
		dir := ac.StatePath(people.SpaceFilesDir)
		if err := errors.Join(os.Rename(dir, dir+".away"), os.Symlink(dir+".gone", dir)); err != nil {
			t.Fatal(err)
		}
		ac.TakeSpacesNow()
	}
	main, dev := []string{"main/a", "main/agents"}, []string{"dev/a", "dev/agents"}
	for name, c := range map[string]struct {
		targets []string // a page, a folder
		loses   func(*testing.T, *Access)
		ends    int
	}{
		"removed, everyone writes":  {main, user("bob", nil), 2},
		"disabled, everyone writes": {main, user("bob", &people.User{Name: "bob", Disabled: true}), 2},
		"a viewer":                  {main, user("bob", &people.User{Name: "bob", Role: people.RoleViewer}), 2},
		"everyone only reads":       {main, file("main", "members = everyone:reads\n"), 2},
		"removed":                   {dev, user("bob", nil), 2},
		"off the space":             {dev, file("dev", "members = alice:owns\n"), 2},
		"only reads":                {dev, file("dev", "members = alice:owns, bob:reads\n"), 2},
		"archived":                  {dev, file("dev", "members = alice:owns, bob:writes\narchived = yes\n"), 2},
		"closed":                    {dev, file("dev", "members = alice:owns, bob:writes\nended = yes\n"), 2},
		"deleted for good":          {dev, file("dev", "ended = erased\n"), 2},
		"the space's file gone":     {dev, gone("dev"), 0},
		"main's file gone":          {main, gone("main"), 0},
		"gone, and removed":         {dev, both(gone("dev"), user("bob", nil)), 2},
		"the spaces' folder gone":   {dev, folderGone, 0},
		"the space's file broken":   {dev, broken, 0},
		"main's file broken":        {main, file("main", "no line of it\n"), 0},
		"the spaces' files away":    {dev, unlisted, 0},
		"broken, and removed":       {dev, both(broken, user("bob", nil)), 2},
		"broken, and a viewer":      {dev, both(broken, user("bob", &people.User{Name: "bob", Role: people.RoleViewer})), 2},
		"another's right":           {dev, user("erin", nil), 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac, _ := shareWiki(t)
			had := ac.Settings()
			var tokens []string
			for i, target := range c.targets {
				token, _ := shareMade(t, ac, "bob", target, i == 1)
				tokens = append(tokens, token)
			}
			c.loses(t, ac)
			lost := ac.Settings()
			for i, token := range tokens {
				if open := shareOpens(t, ac, token); open != (name == "another's right") {
					t.Errorf("%s before the sweep: open %v", c.targets[i], open)
				}
			}
			ac.Current.Store(had) // the right is back before the sweep runs
			if n, err := ac.sweepShares(lost, false); n != c.ends || err != nil {
				t.Errorf("%d swept, %v; want %d", n, err, c.ends)
			}
			for i, token := range tokens {
				if open := shareOpens(t, ac, token); open != (c.ends == 0) {
					t.Errorf("%s with the right back: open %v", c.targets[i], open)
				}
			}
			if left := ac.unsweptShares(); len(left) != 0 {
				t.Errorf("%d sets unswept after a sweep that worked", len(left))
			}
		})
	}
}

// A maker the wiki never knew stands behind nothing, though main's everyone
// takes in any name.
func TestAShareLinkOfNoOneOpensNothing(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	token, _ := shareMade(t, ac, "bob", "main/a", false)
	path := ac.StatePath("share-links")
	if err := os.WriteFile(path, []byte(strings.Replace(plaintest.FileText(t, path), `"bob"`, `"ghost"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if shareOpens(t, ac, token) {
		t.Error("it opens")
	}
	if n, err := ac.sweepShares(ac.Settings(), false); n != 1 || err != nil {
		t.Errorf("%d swept, %v", n, err)
	}
}

// Settings without the spaces' lists sweep nothing: every link would end.
func TestShareLinksAreNotSweptWithoutLists(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	token, _ := shareMade(t, ac, "bob", "dev/a", false)
	for what, s := range map[string]*people.Settings{"none": nil, "without lists": ac.Settings().WithSpaceBook(nil)} {
		if n, err := ac.sweepShares(s, false); n != 0 || err == nil || !shareOpens(t, ac, token) {
			t.Errorf("settings %s: %d swept, %v", what, n, err)
		}
	}
}

// A link made beside the loss of its maker's right, or a new password of
// theirs, never stays: made after the settings changed, though asked for
// before, it is refused (another's new password refuses nothing); written by
// one who still might, it is in the file before the sweep looks for it, also
// where it is the wiki's first.
func TestAShareLinkMadeBesideASweep(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	had := ac.Settings()
	without := had.WithUsers(map[string]*people.User{"alice": had.Users["alice"]})
	changed := func(name string) *people.User { return &people.User{Name: name, PasswordHash: "another"} }
	for name, c := range map[string]struct {
		letIn *people.Settings // nil: no request
		whose string
		now   *people.User
		want  error
	}{
		"removed":                {nil, "bob", nil, ErrShareRefused},
		"a new password":         {had, "bob", changed("bob"), ErrShareRefused},
		"no user when let in":    {without, "bob", had.Users["bob"], ErrShareRefused},
		"another's new password": {had, "alice", changed("alice"), nil},
		"made outside a request": {nil, "bob", changed("bob"), nil},
	} {
		ac.Current.Store(had)
		ac.sharesMu.Lock()
		made := make(chan error)
		go func() {
			bob := AsUser("bob")
			if c.letIn != nil {
				bob.Since = c.letIn
			}
			_, _, err := ac.MakeShare(bob, "main/a", false, 7)
			made <- err
		}()
		shareUser(ac, c.whose, c.now)
		ac.sharesMu.Unlock()
		if err := <-made; !errors.Is(err, c.want) {
			t.Errorf("%s: made after the change: %v, want %v", name, err, c.want)
		}
	}
	if _, err := ac.EndAllShares(); err != nil {
		t.Fatal(err)
	}

	ac.Current.Store(had)
	lost := shareUser(ac, "bob", nil)
	ac.Current.Store(had)
	shareMade(t, ac, "bob", "main/a", false)
	path := ac.StatePath("share-links")
	if err := os.Rename(path, path+".later"); err != nil {
		t.Fatal(err)
	}
	ac.sharesMu.Lock() // the first link being written, its maker asked already
	ac.Current.Store(lost)
	swept := make(chan int)
	go func() {
		n, err := ac.sweepShares(lost, false)
		if err != nil {
			t.Error(err)
		}
		swept <- n
	}()
	select {
	case n := <-swept:
		t.Fatalf("the sweep ended beside the first link's write: %d", n)
	case <-time.After(50 * time.Millisecond):
	}
	if !slices.Contains(ac.unsweptShares(), lost) {
		t.Error("a sweep that waits isn't held against the links yet")
	}
	if err := os.Rename(path+".later", path); err != nil {
		t.Fatal(err)
	}
	ac.sharesMu.Unlock()
	if n := <-swept; n != 1 {
		t.Errorf("%d swept, want the first link", n)
	}
}

// A sweep that can't be written: its settings are held against the links,
// so that a right given back opens nothing, until a change of the file that
// works takes those links out. A link made after that is a new one. Which are
// open can't be told meanwhile, whether such a set ends the link or not: a
// restart forgets the set, and the link opens again.
func TestAFailedSweepLetsNoShareLinkBack(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	had := ac.Settings()
	bobs, bobsLink := shareMade(t, ac, "bob", "dev/a", false)
	alices, _ := shareMade(t, ac, "alice", "dev/b", false)
	lock := ac.StatePath("share-links.lock")
	if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
		t.Fatal(err)
	}
	lost := shareUser(ac, "bob", nil)
	if n, err := ac.sweepShares(lost, false); n != 0 || err == nil {
		t.Errorf("a sweep that can't be written: %d, %v", n, err)
	}
	if _, err := ac.RevokeShare(bobsLink.ID, func(ShareLink) bool { return true }); err == nil || errors.Is(err, ErrNoShare) {
		t.Errorf("a revoking that can't be written: %v", err)
	}
	ac.Current.Store(had)
	if shareOpens(t, ac, bobs) || !shareOpens(t, ac, alices) {
		t.Error("with bob back: his link opens, or alice's doesn't")
	}
	if open, err := ac.OpenShares(had); err == nil {
		t.Errorf("with bob back, his link not out of the file: %v; want that it can't be told", open)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.RevokeShare("none", func(ShareLink) bool { return true }); !errors.Is(err, ErrNoShare) {
		t.Error(err)
	}
	if shareOpens(t, ac, bobs) {
		t.Error("bob's link opens after a change that wrote nothing")
	}
	again, _ := shareMade(t, ac, "bob", "dev/c", false)
	if got := shareTargets(t, ac); !slices.Equal(got, []string{"dev/b", "dev/c"}) || shareOpens(t, ac, bobs) || !shareOpens(t, ac, again) {
		t.Errorf("after a change that works: %q", got)
	}

	// A space's file broken under the set not swept: refused, not ended.
	had = ac.Settings()
	writeSpaceFile(t, ac, "dev", "no line of it\n")
	broken := ac.Settings()
	if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.sweepShares(broken, false); err == nil {
		t.Error("a sweep that can't be written says nothing")
	}
	if open, err := ac.OpenShares(broken); err != nil || slices.ContainsFunc(open, func(l ShareLink) bool { return l.Target == "dev/b" }) {
		t.Errorf("refused by the settings asked too: %v, %v; want alice's link left out", open, err)
	}
	ac.Current.Store(had)
	if _, err := ac.FindShare(alices, had); !errors.Is(err, ErrNoShare) {
		t.Errorf("a link that a set not swept refuses: %v", err)
	}
	if open, err := ac.OpenShares(had); err == nil || !strings.Contains(err.Error(), "isn't damaged") || !strings.Contains(err.Error(), "an earlier line says why") {
		t.Errorf("a link that may open again: %v, %v; want that it can't be told", open, err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if n, err := ac.sweepShares(had, false); n != 0 || err != nil || !shareOpens(t, ac, alices) {
		t.Errorf("swept after it: %d, %v; want alice's link open", n, err)
	}
}

// Revoking ends the link named, if who asks may; a refusal is told as a link
// that isn't there.
func TestAShareLinkIsRevoked(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	token, l := shareMade(t, ac, "bob", "dev/a", false)
	other, _ := shareMade(t, ac, "bob", "dev/b", false)
	if _, err := ac.RevokeShare(l.ID, func(got ShareLink) bool { return got != l }); !errors.Is(err, ErrNoShare) || !shareOpens(t, ac, token) {
		t.Errorf("refused: %v", err)
	}
	shareUnswept(ac) // swept by the revoking
	var late *people.Settings
	if was, err := ac.RevokeShare(l.ID, func(ShareLink) bool { late = shareUnswept(ac); return true }); was != l || err != nil || shareOpens(t, ac, token) || !shareOpens(t, ac, other) {
		t.Errorf("revoked %+v, %v", was, err)
	}
	if got := ac.unsweptShares(); !slices.Equal(got, []*people.Settings{late}) {
		t.Errorf("%d sets unswept, want the one that came as the file was changed", len(got))
	}
}

// A user's links end before they are removed, those moving and those that
// ended too, and no one else's: a new account of the name gets none back.
// Where that can't be written it is an error, for the removal to be refused.
func TestAUsersShareLinksEnd(t *testing.T) {
	t.Parallel()
	ac, now := shareWiki(t)
	if _, _, err := ac.MakeShare(AsUser("erin"), "main/old", false, 7); err != nil {
		t.Fatal(err)
	}
	bobs, _ := shareMade(t, ac, "bob", "main/a", false)
	shareMade(t, ac, "bob", "dev/b", false)
	alices, _ := shareMade(t, ac, "alice", "dev/c", false)
	if _, err := ac.LiftShares([]string{"dev/b"}, "", nil); err != nil {
		t.Fatal(err)
	}
	*now = shareNoon.AddDate(0, 0, 8) // main/old, erin's only one, has ended
	lock := ac.StatePath("share-links.lock")
	if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
		t.Fatal(err)
	}
	if n, err := ac.EndSharesOf("bob"); n != 0 || err == nil {
		t.Errorf("not written: %d, %v", n, err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if n, err := ac.EndSharesOf("erin"); n != 0 || err != nil {
		t.Errorf("%d of erin's ended, %v; want none", n, err)
	}
	*now = shareNoon // set back, the clock opens none that ended before
	if got := shareTargets(t, ac); !slices.Equal(got, []string{"main/a", "~dev/b", "dev/c"}) {
		t.Errorf("after erin's: %q", got)
	}
	if n, err := ac.EndSharesOf("bob"); n != 2 || err != nil {
		t.Errorf("%d ended, %v; want 2", n, err)
	}
	shareUser(ac, "bob", &people.User{Name: "bob"})
	if got := shareTargets(t, ac); !slices.Equal(got, []string{"dev/c"}) || shareOpens(t, ac, bobs) || !shareOpens(t, ac, alices) {
		t.Errorf("left: %q, want alice's alone", got)
	}
}

// A landing's lift marks the links to what goes, and to all below a folder
// that moves, by whole names; they open nothing until placed. No such link:
// the file isn't written.
func TestShareLinksAreLifted(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		pages  []string
		folder string
		left   []string
		marked []string
	}{
		"a page":                      {[]string{"main/other", "main/plans"}, "", nil, []string{"main/plans page"}},
		"a page in a folder":          {[]string{"main/plans/a"}, "", nil, []string{"main/plans/a page"}},
		"a page by its file":          {[]string{"main/plans.md"}, "", nil, []string{"main/plans page"}},
		"a page named x.md":           {[]string{"main/other.md", "main/plans.md.md"}, "", nil, nil}, // its file x.md.md
		"a folder":                    {[]string{"main/plans/a"}, "main/plans", nil, []string{"main/plans folder", "main/plans/a page", "main/plans/deep folder"}},
		"no page of any link":         {[]string{"main/other", "dev/plans"}, "", nil, nil},
		"no folder of any link":       {nil, "main/plan", nil, nil},
		"a folder left without pages": {[]string{"main/plans/b"}, "", []string{"main/plans"}, []string{"main/plans folder"}},
		"nothing":                     {nil, "", nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac, _ := shareWiki(t)
			tokens := map[string]string{}
			for _, target := range []string{"main/plans page", "main/plans folder", "main/plans/a page", "main/plans/deep folder", "main/plansx/a page"} {
				rel, kind, _ := strings.Cut(target, " ")
				tokens[target], _ = shareMade(t, ac, "bob", rel, kind == "folder")
			}
			before, err := os.Stat(ac.StatePath("share-links"))
			if err != nil {
				t.Fatal(err)
			}
			lifted, err := ac.LiftShares(c.pages, c.folder, c.left)
			if err != nil || len(lifted) != len(c.marked) {
				t.Errorf("lifted %+v, %v; want %q", lifted, err, c.marked)
			}
			for target, token := range tokens {
				if open := shareOpens(t, ac, token); open == slices.Contains(c.marked, target) {
					t.Errorf("%s: open %v", target, open)
				}
			}
			if len(shareTargets(t, ac)) != len(tokens) {
				t.Error("a lifted link isn't listed")
			}
			after, err := os.Stat(ac.StatePath("share-links"))
			if err != nil || os.SameFile(before, after) != (len(c.marked) == 0) {
				t.Errorf("the file written: %v, %v", !os.SameFile(before, after), err)
			}
		})
	}
}

// What goes is named as links name it. A name no page or folder has meets
// no link: the landing is refused, not told that none is meant.
func TestShareLinksAreNotLiftedByOtherNames(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	shareMade(t, ac, "bob", "dev/a", false)
	shareMade(t, ac, "bob", "dev/f", true)
	for _, c := range []struct {
		pages  []string
		folder string
		left   []string
	}{{[]string{"dev/b", "Dev/a"}, "", nil}, {[]string{"dev//a"}, "", nil}, {[]string{""}, "", nil}, {nil, "dev/f/", nil}, {nil, "dev//f", nil},
		{[]string{"dev/a"}, "dev", nil}, {[]string{"dev/a"}, "", []string{"dev//f"}}} {
		if lifted, err := ac.LiftShares(c.pages, c.folder, c.left); err == nil || len(lifted) != 0 {
			t.Errorf("%q, folder %q, left %q: %d lifted, %v; want it refused", c.pages, c.folder, c.left, len(lifted), err)
		}
	}
	if got := shareTargets(t, ac); !slices.Equal(got, []string{"dev/a", "dev/f"}) {
		t.Errorf("in the file: %q", got)
	}
}

// After the landing a link follows its page within the space, stays where
// nothing landed, and ends in every other case; what ended it meanwhile
// holds.
func TestShareLinksArePlaced(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		folder  bool
		to      string // the name given, "" none
		between func(*testing.T, *Access, ShareLink)
		left    []string
	}{
		"renamed":               {false, "dev/b", nil, []string{"dev/other", "dev/b"}},
		"a folder renamed":      {true, "dev/agents", nil, []string{"dev/other", "dev/agents"}},
		"nothing landed":        {false, "dev/a", nil, []string{"dev/other", "dev/a"}},
		"deleted":               {false, "", nil, []string{"dev/other"}},
		"to another space":      {false, "main/a", nil, []string{"dev/other"}},
		"a folder to another":   {true, "main/a", nil, []string{"dev/other"}},
		"made private":          {false, "~/bob/home/a", nil, []string{"dev/other"}},
		"to a guide":            {false, "dev/agents", nil, []string{"dev/other"}},
		"a folder to the top":   {true, "dev", nil, []string{"dev/other"}},
		"its maker lost writes": {false, "dev/b", func(_ *testing.T, ac *Access, _ ShareLink) { shareUser(ac, "bob", nil) }, []string{"dev/other"}},
		"swept, the right back": {false, "dev/b", func(t *testing.T, ac *Access, _ ShareLink) {
			had := ac.Settings()
			if n, err := ac.sweepShares(shareUser(ac, "bob", nil), false); n != 1 || err != nil {
				t.Errorf("%d swept, %v", n, err)
			}
			ac.Current.Store(had)
		}, []string{"dev/other"}},
		"not moving any more": {false, "dev/b", func(t *testing.T, ac *Access, l ShareLink) {
			if err := ac.PlaceShares([]ShareLink{l}, map[string]string{l.ID: "dev/a"}); err != nil {
				t.Error(err)
			}
		}, []string{"dev/other", "dev/a"}},
		"to a file's name": {false, "dev/b.md", nil, []string{"dev/other"}},
		"revoked": {false, "dev/b", func(t *testing.T, ac *Access, l ShareLink) {
			if was, err := ac.RevokeShare(l.ID, func(ShareLink) bool { return true }); !was.Moving || err != nil {
				t.Errorf("revoked %+v, %v", was, err)
			}
		}, []string{"dev/other"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ac, _ := shareWiki(t)
			token, l := shareMade(t, ac, "bob", "dev/a", c.folder)
			shareMade(t, ac, "alice", "dev/other", false)
			var pages []string
			folder := "dev/a"
			if !c.folder {
				pages, folder = []string{"dev/a"}, ""
			}
			lifted, err := ac.LiftShares(pages, folder, nil)
			if err != nil || len(lifted) != 1 || lifted[0] != l {
				t.Fatalf("lifted %+v, %v", lifted, err)
			}
			if c.between != nil {
				c.between(t, ac, l)
			}
			names := map[string]string{}
			if c.to != "" {
				names[l.ID] = c.to
			}
			if err := ac.PlaceShares(lifted, names); err != nil {
				t.Error(err)
			}
			got := shareTargets(t, ac)
			slices.Sort(got)
			slices.Sort(c.left)
			if !slices.Equal(got, c.left) || shareOpens(t, ac, token) != (len(c.left) == 2) {
				t.Errorf("left %q, want %q", got, c.left)
			}
		})
	}
}

// A landing stopped after its lift leaves its links dead: a sweep while
// Zonewiki runs keeps them (their landing may be under way), the next lift
// that writes and the start take them out. A link of another landing isn't
// placed with this one's.
func TestShareLinksLeftMovingStayDead(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	shareMade(t, ac, "bob", "dev/a", false)
	shareMade(t, ac, "bob", "dev/b", false)
	shareMade(t, ac, "bob", "dev/c", false)
	left := func(when string, want ...string) {
		t.Helper()
		if got := shareTargets(t, ac); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", when, got, want)
		}
	}
	lift := func(page string) []ShareLink {
		t.Helper()
		lifted, err := ac.LiftShares([]string{page}, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return lifted
	}
	stopped := lift("dev/a")
	if n, err := ac.sweepShares(ac.Settings(), false); n != 0 || err != nil {
		t.Errorf("%d swept, %v", n, err)
	}
	left("after a sweep", "~dev/a", "dev/b", "dev/c")
	lift("dev/b")
	left("after the next lift", "~dev/b", "dev/c")
	if err := ac.PlaceShares(stopped, map[string]string{stopped[0].ID: "dev/a"}); err != nil {
		t.Error(err)
	}
	left("after placing the one gone", "~dev/b", "dev/c")
	if n, err := ac.SweepSharesAtStart(ac.Settings()); n != 1 || err != nil {
		t.Errorf("at the start: %d ended, %v", n, err)
	}
	left("after the start", "dev/c")
}

// Each set of settings the wiki takes, a change of one space's file alone
// too, ends the links it refuses, without being asked (NewAccess), and says
// so in the log; a sweep that can't be written is said too, and lets no link
// back. A space whose file can't be read for a while keeps its links.
func TestEachSetTakenEndsTheShareLinksItRefuses(t *testing.T) {
	ac := testAccess(t, nil)
	clock(t, ac, shareNoon)
	withUsers(t, ac, "alice", "bob")
	in, out := "members = alice:owns, bob:writes\n", "members = alice:owns\n"
	writeSpaceFile(t, ac, "dev", in)
	lock := ac.StatePath("share-links.lock")
	for _, c := range []struct {
		what, text string
		stuck      bool // the links' file can't be written
		left       []string
		says       string
	}{
		{"broken", "no line of it\n", false, []string{"dev/a", "dev/b"}, ""},
		{"bob taken off, not to be written", out, true, []string{"dev/a", "dev/b"}, "ending the share links whose makers lost the right to them: "},
		{"bob taken off", out, false, []string{"dev/b"}, "share links ended, as their makers lost the right to them: 1\n"},
	} {
		if err := os.RemoveAll(ac.StatePath("share-links")); err != nil {
			t.Fatal(err)
		}
		bobs, _ := shareMade(t, ac, "bob", "dev/a", false)
		alices, _ := shareMade(t, ac, "alice", "dev/b", false)
		if c.stuck {
			if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
				t.Fatal(err)
			}
		}
		said := plaintest.StderrOf(t, func() { writeSpaceFile(t, ac, "dev", c.text) })
		if got := shareTargets(t, ac); !slices.Equal(got, c.left) || shareOpens(t, ac, bobs) {
			t.Errorf("%s: left %q, want %q; bob's opens %v", c.what, got, c.left, shareOpens(t, ac, bobs))
		}
		if c.says == "" && strings.Contains(said, "share link") || !strings.Contains(said, c.says) {
			t.Errorf("%s: the log says %q, want %q", c.what, said, c.says)
		}
		writeSpaceFile(t, ac, "dev", in)
		if back := c.text != out; shareOpens(t, ac, bobs) != back || !shareOpens(t, ac, alices) {
			t.Errorf("%s, then as it was: bob's opens %v, want %v; alice's %v", c.what, !back, back, shareOpens(t, ac, alices))
		}
		if c.what == "broken" { // as a command finds a wiki whose settings file is away
			ac.PutInEffect(ac.Settings().WithUsers(nil))()
			if got := shareTargets(t, ac); len(got) != 2 {
				t.Errorf("settings without a user: left %q", got)
			}
			withUsers(t, ac, "alice", "bob")
		}
		if c.stuck {
			if err := os.Remove(lock); err != nil {
				t.Fatal(err)
			}
			writeSpaceFile(t, ac, "dev", in+"title = Dev\n") // the next set taken does the rest
			if got := shareTargets(t, ac); !slices.Equal(got, []string{"dev/b"}) {
				t.Errorf("%s, then mended: left %q", c.what, got)
			}
			writeSpaceFile(t, ac, "dev", in)
		}
	}
}

// Who has an account and is in the page's space by its list is told of its
// share links, however little they may do there; no one else.
func TestWhoIsToldOfShareLinksIsInTheSpace(t *testing.T) {
	t.Parallel()
	ac, _ := shareWiki(t)
	for slug, want := range map[string][]string{"dev/plan": {"alice", "bob", "rita", "vera"}, "main/plan": {"alice", "bob", "rita", "vera", "erin"}} {
		for _, name := range []string{"alice", "bob", "rita", "vera", "erin", "dora", "nobody", store.Visitor, ""} {
			if got := ac.ToldOfShares(AsUser(name), slug); got != slices.Contains(want, name) {
				t.Errorf("%q is told of %s: %v", name, slug, got)
			}
		}
	}
}
