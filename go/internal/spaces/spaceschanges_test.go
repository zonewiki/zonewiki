package spaces

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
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
	f, err := os.Open(wk.StatePath(people.SpacesLogName))
	if err != nil {
		return []SpaceChange{}
	}
	defer f.Close()
	out := []SpaceChange{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var l people.SpaceLogLine
		if json.Unmarshal(sc.Bytes(), &l) != nil || l.Space != name || l.Ended || l.Restored {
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
	if sc.Err() != nil {
		return []SpaceChange{}
	}
	slices.Reverse(out)
	return out
}

// SpacesChanges of many spaces answers for each what the one-space reading
// did, to every kind of asker: lines of other spaces, of a name in another
// case or a user's, of an ended space, ended and restored lines, a broken
// line and more than a row's worth for one space never reach a row.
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
	log.WriteString("{broken\n")
	line(place.MainSpaceFile, "dana", `,"title":"Home"`)
	if err := os.WriteFile(wk.StatePath(people.SpacesLogName), []byte(log.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	names := []string{place.MainSpaceFile, "garden", "shed", "yard", "Garden", "~bob", "nowhere"}
	for _, who := range []string{"alice", "bob", "carol", "dana", "erin", "frank"} {
		got := wk.SpacesChanges(access.AsUser(who), names...)
		for _, name := range names {
			if want := naiveSpaceChanges(wk, access.AsUser(who), name); !reflect.DeepEqual(got[name], want) {
				t.Errorf("%s, %s: %+v, alone %+v", who, name, got[name], want)
			}
		}
	}
}

// A log with a line too long to read (over 1 MB) can't say the latest
// changes: it lists none, as an unreadable log does, rather than those
// before the line as if they were the latest.
func TestSpacesChangesListNoneOfALogCutShort(t *testing.T) {
	t.Parallel()
	wk := spacesOpsWiki(t)
	log := `{"at":"2026-12-01T10:00:00Z","by":"alice","space":"garden","added":["u1"]}` + "\n" +
		`{"at":"2026-12-02T10:00:00Z","by":"alice","space":"garden","added":["` + strings.Repeat("u", 1<<20) + `"]}` + "\n" +
		`{"at":"2026-12-03T10:00:00Z","by":"alice","space":"garden","added":["u3"]}` + "\n"
	if err := os.WriteFile(wk.StatePath(people.SpacesLogName), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	got, shown := wk.SpacesChanges(access.AsUser("alice"), "garden")["garden"]
	if !shown || len(got) != 0 {
		t.Errorf("shown %v, %+v; want shown, none", shown, got)
	}
	if alone := naiveSpaceChanges(wk, access.AsUser("alice"), "garden"); !reflect.DeepEqual(alone, got) {
		t.Errorf("alone %+v, batch %+v", alone, got)
	}
}
