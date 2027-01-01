package spaces

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
)

// naiveSpaceChanges: SpaceChanges as it was before SpacesChanges, the log
// read anew for the one space name: what the batch must answer, row by
// row, for every asker.
func naiveSpaceChanges(wk *spacesTestWiki, user access.Asker, name string) []SpaceChange {
	p, ok := managedPlace(name)
	sp, there := wk.spaceOf(name)
	if !ok || !there || sp.Ended || !wk.Sees(p, user) && !wk.ManagesSpace(user, name) {
		return nil
	}
	log, err := os.ReadFile(wk.StatePath(people.SpacesLogName))
	if err != nil {
		return []SpaceChange{}
	}
	out := []SpaceChange{}
	for _, line := range strings.Split(string(log), "\n") {
		if len(line) > spacesLogLineMax {
			continue
		}
		var l people.SpaceLogLine
		if json.Unmarshal([]byte(line), &l) != nil || l.Space != name || l.Ended ||
			l.Restored && l.Title == nil && len(l.Added)+len(l.Removed)+len(l.Changed) == 0 {
			continue
		}
		c := SpaceChange{By: l.By, Added: l.Added, Removed: l.Removed, Changed: l.Changed, CameIn: l.CameIn, Left: l.Left}
		c.At, _ = time.Parse(time.RFC3339, l.At)
		if l.Title != nil {
			c.Title = cmp.Or(*l.Title, name)
		}
		if len(out) == spaceChangesShown {
			out = out[1:]
		}
		out = append(out, c)
	}
	slices.Reverse(out)
	return out
}

// SpacesChanges of many spaces answers for each what the one-space reading
// did, to every kind of asker: lines of other spaces, of a name in another
// case or a user's, of an ended space, ended and plain restored lines, a
// broken line and more than a row's worth for one space never reach a row;
// a restored line that changes the list or title does (Share…'s take-back).
func TestSpacesChangesAnswersAsEachSpaceAlone(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	spacesWriteSpace(t, wk, "shed", "members = frank:owns\n")
	spacesWriteSpace(t, wk, "yard", "members = bob:owns\nended = true\n")
	var log strings.Builder
	line := func(space, by, extra string) {
		fmt.Fprintf(&log, `{"at":"2026-12-%02dT10:00:00Z","by":%q,"space":%q%s}`+"\n", 1+log.Len()%27, by, space, extra)
	}
	for i := range 25 {
		line("garden", "alice", fmt.Sprintf(`,"added":["u%d"]`, i))
		line("shed", "frank", `,"title":""`)
	}
	line("Garden", "carol", `,"added":["carol"]`)
	line("~bob", "bob", `,"added":["bob"]`)
	line("yard", "bob", `,"added":["carol"]`)
	line("garden", "dana", `,"ended":true`)
	line("garden", "dana", `,"restored":true`)
	line("garden", "alice", `,"added":["erin:reads"],"restored":true`)
	line("garden", "alice", `,"title":"Garden back","restored":true`)
	log.WriteString("{broken\n")
	line(place.MainSpaceFile, "dana", `,"title":"Home"`)
	if err := os.WriteFile(wk.StatePath(people.SpacesLogName), []byte(log.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := wk.SpaceChanges(access.AsUser("alice"), "garden"); len(got) != spaceChangesShown || got[0].Title != "Garden back" ||
		!slices.Equal(got[1].Added, []string{"erin:reads"}) || !slices.Equal(got[2].Added, []string{"u24"}) {
		t.Errorf("garden's changes: %+v; want the title and erin its take-backs gave, the plain restored line passed over", got)
	}
	names := []string{place.MainSpaceFile, "garden", "shed", "yard", "Garden", "~bob", "nowhere"}
	for _, who := range []string{"alice", "bob", "carol", "dana", "erin", "frank"} {
		got, _ := wk.SpacesChanges(access.AsUser(who), names...)
		for _, name := range names {
			if want := naiveSpaceChanges(wk, access.AsUser(who), name); !reflect.DeepEqual(got[name], want) {
				t.Errorf("%s, %s: %+v, alone %+v", who, name, got[name], want)
			}
		}
	}
	// Share links made and revoked push no change of the list out, nor it them:
	// each kind has its own newest, all in the order of the log.
	before := wk.SpaceChanges(access.AsUser("alice"), "garden")
	log.Reset()
	for range shareChangesShown {
		line("garden", "bob", `,"share":"made"`)
		line("garden", "bob", `,"share":"revoked"`)
	}
	line("garden", "alice", `,"added":["last"]`)
	line("garden", "bob", `,"share":"made"`)
	f, err := os.OpenFile(wk.StatePath(people.SpacesLogName), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(log.String()); errors.Join(err, f.Close()) != nil {
		t.Fatal(err)
	}
	after := wk.SpaceChanges(access.AsUser("alice"), "garden")
	var shares, others []SpaceChange
	for _, c := range after {
		if c.Share != "" {
			shares = append(shares, c)
		} else {
			others = append(others, c)
		}
	}
	if len(others) != spaceChangesShown || !reflect.DeepEqual(others[1:], before[:spaceChangesShown-1]) {
		t.Errorf("beside share links, the changes of the list: %+v, want the last one and %+v", others, before)
	}
	if len(shares) != shareChangesShown || after[0].Share != "made" || !slices.Equal(after[1].Added, []string{"last"}) || after[2].Share != "revoked" {
		t.Errorf("%d share links' lines, the newest %+v; want %d, in the log's order with the list's", len(shares), after[:3], shareChangesShown)
	}
}

// A line of the log too long to read (over spacesLogLineMax, which
// RecordSpaceChange doesn't cap) is passed over: the lines around it are
// still listed, not none of the log.
func TestSpacesChangesPassOverALongLine(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	log := `{"at":"2026-12-01T10:00:00Z","by":"alice","space":"garden","added":["u1"]}` + "\n" +
		`{"at":"2026-12-02T10:00:00Z","by":"alice","space":"garden","added":["` + strings.Repeat("u", 1<<20) + `"]}` + "\n" +
		`{"at":"2026-12-03T10:00:00Z","by":"alice","space":"garden","added":["u3"]}` + "\n"
	if err := os.WriteFile(wk.StatePath(people.SpacesLogName), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	all, unread := wk.SpacesChanges(access.AsUser("alice"), "garden")
	got, shown := all["garden"]
	if unread || !shown || len(got) != 2 || !slices.Equal(got[0].Added, []string{"u3"}) || !slices.Equal(got[1].Added, []string{"u1"}) {
		t.Errorf("shown %v, %+v; want shown, u3's then u1's", shown, got)
	}
	if alone := naiveSpaceChanges(wk, access.AsUser("alice"), "garden"); !reflect.DeepEqual(alone, got) {
		t.Errorf("alone %+v, batch %+v", alone, got)
	}
}

// A log that can't be opened, or not read, is told apart from none, and the
// server's log says so; who sees no space's changes isn't told.
func TestSpacesChangesSayTheLogCantBeRead(t *testing.T) { // no t.Parallel: StderrOf
	for name, c := range map[string]struct {
		log    func(path string) error
		unread bool
	}{
		"no log":            {func(string) error { return nil }, false},
		"a link to nowhere": {func(path string) error { return os.Symlink(path+".away", path) }, true},
		"a folder":          {func(path string) error { return os.Mkdir(path, 0o700) }, true},
	} {
		wk := spacesOpsWiki(t)
		path := wk.StatePath(people.SpacesLogName)
		if err := errors.Join(os.RemoveAll(path), c.log(path)); err != nil {
			t.Fatal(err)
		}
		for who, sees := range map[string]bool{"alice": true, "frank": false} {
			var got map[string][]SpaceChange
			var unread bool
			said := plaintest.StderrOf(t, func() { got, unread = wk.SpacesChanges(access.AsUser(who), "garden") })
			rows, shown := got["garden"]
			if want := sees && c.unread; shown != sees || len(rows) != 0 || unread != want || strings.Contains(said, "the spaces log couldn't be read") != want {
				t.Errorf("%s, %s: %+v, unread %v, the log says %q; want unread %v", name, who, got, unread, said, want)
			}
		}
	}
}

// eachSpacesLogLine hands on the lines it can read, passes over and
// counts a long one (the last too, with no newline) and one each can't
// read, not a blank one; and a read that fails is an error, not the log's
// end.
func TestEachSpacesLogLineSkipsAndFails(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", spacesLogLineMax+2)
	var seen []string
	skipped, err := eachSpacesLogLine(strings.NewReader("a\n\nbad\n"+long+"\nb\n"+long), func(line []byte) bool {
		seen = append(seen, string(line))
		return string(line) != "bad"
	})
	if want := []string{"a", "bad", "b"}; err != nil || skipped != 3 || !slices.Equal(seen, want) {
		t.Errorf("seen %q, skipped %d, err %v; want %q, 3, nil", seen, skipped, err, want)
	}
	broke := errors.New("disk gone")
	_, err = eachSpacesLogLine(io.MultiReader(strings.NewReader("a\n"), iotest.ErrReader(broke)), func([]byte) bool { return true })
	if !errors.Is(err, broke) {
		t.Errorf("err %v, want %v", err, broke)
	}
}
