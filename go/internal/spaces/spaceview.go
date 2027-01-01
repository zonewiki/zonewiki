// What the Spaces page shows of the spaces (docs/spec/users.md, Making
// and managing a space): to a user the spaces they are in, each
// with its member list as written and the people it comes to, their role
// and what they may do with it; to an admin besides every space there is,
// how many pages each holds, those without an owner, the folders in
// spaces/ that are no space, and the entries that name no one or can't be
// read; and under Manage… the changes to a space's member list, to who is
// in it or manages it. No space is shown to anyone who isn't in it but an
// admin, its name neither, but a listed one's name, title and owners
// (ListedSpaces).

package spaces

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// SpaceShown: a space as the Spaces page shows it to someone.
// Open to the doors as a type they show.
//
//zone:door
type SpaceShown struct {
	people.Space
	People    []string // the users its list takes in, A–Z
	Owns      bool     // the one it is shown to owns it
	Writes    bool     // they change what is in it (Writes): not who reads it alone, nor a viewer
	In        bool     // the one it is shown to is in it
	Manages   bool     // they change its list and title and end it (ManagesSpace)
	Lists     bool     // they mark it listed, or not (OwnsSpace)
	Leaves    bool     // the list names them, and theirs isn't its last owning entry
	Pages     int      // how many pages its folder holds
	Uncounted bool     // its pages couldn't be listed: Pages is 0, and says nothing
	NoOwner   bool     // no entry that owns takes in anyone who may change things
	NoOne     []string // its entries that name no user and no group of the wiki
	Main      bool     // the main space: never ended, its home the wiki's
	// Restores: they bring it back, an ended space (RestoresSpace).
	Restores bool
}

// SpacesOf: the spaces rq's user is in, as the Spaces page shows them:
// the main space first, where they are in it, then the made ones
// (SpacePlaces), A–Z by name.
func (sps *Spaces) SpacesOf(rq *shared.Req) []SpaceShown { return sps.ofOneSet(rq, sps.spacesOf) }

// ofOneSet: rows worked out of one set of settings (UnderOneSet): of two,
// a space listed by one and shown as the other has it told who was taken
// off it its people and title from after that.
func (sps *Spaces) ofOneSet(rq *shared.Req, rows func(rq *shared.Req) []SpaceShown) (out []SpaceShown) {
	sps.UnderOneSet(rq.User, func(*people.Settings) { out = rows(rq) })
	return out
}

// spacesOf: SpacesOf, once.
func (sps *Spaces) spacesOf(rq *shared.Req) []SpaceShown {
	var out []SpaceShown
	user := rq.User
	places := sps.SpacePlaces(user)
	pages, named := sps.spacePages(rq), entryNames(sps.Settings())
	if sps.Sees(place.Everyone(), user) {
		if sp, ok := sps.spaceShown(user, place.MainSpaceFile, pages, named); ok {
			out = append(out, sp)
		}
	}
	for _, p := range places {
		if sp, ok := sps.spaceShown(user, path.Base(p.LinkedFolder()), pages, named); ok {
			out = append(out, sp)
		}
	}
	return out
}

// EverySpace: every space there is a file of, the main one first, but the
// ended ones (EndedSpaces), as the Spaces page shows them to rq's user, an
// admin; nil for anyone else.
func (sps *Spaces) EverySpace(rq *shared.Req) []SpaceShown {
	return sps.ofOneSet(rq, func(rq *shared.Req) []SpaceShown { return sps.adminsSpaces(rq, false) })
}

// MainToAdd: Spaces offers user to add the main space: nobody is in it
// (NobodyInMain) and they manage it, which then only an admin does, through
// a connection only one that reaches it (ManagesSpace). Adding it is a
// change of its member list as any other (SpaceMembersOp), which asks for
// itself who may.
func (sps *Spaces) MainToAdd(user access.Asker) bool {
	return sps.Settings().NobodyInMain() && sps.ManagesSpace(user, place.MainSpaceFile)
}

// EndedSpaces: the closed spaces, as Closed on the Spaces page shows them
// to rq's user: those they own (EndedPlaces), to an admin every one their
// connection reaches (adminsSpaces), A–Z by name.
func (sps *Spaces) EndedSpaces(rq *shared.Req) []SpaceShown { return sps.ofOneSet(rq, sps.endedSpaces) }

// endedSpaces: EndedSpaces, once.
func (sps *Spaces) endedSpaces(rq *shared.Req) []SpaceShown {
	user := rq.User
	if sps.Settings().IsAdmin(user.Name) {
		return sps.adminsSpaces(rq, true)
	}
	var out []SpaceShown
	places := sps.EndedPlaces(user)
	pages, named := sps.spacePages(rq), entryNames(sps.Settings())
	for _, p := range places {
		if sp, ok := sps.spaceShown(user, path.Base(p.LinkedFolder()), pages, named); ok {
			out = append(out, sp)
		}
	}
	return out
}

// adminsSpaces: every space there is a file of that is ended, or every
// other one (the main one first), one whose file can't be read or looked at too, as the Spaces page shows them to rq's
// user, an admin: those their connection reaches (AdminAt), and an ended
// space is in no connection's limit; nil for anyone else.
func (sps *Spaces) adminsSpaces(rq *shared.Req, ended bool) []SpaceShown {
	user := rq.User
	if !sps.Settings().IsAdmin(user.Name) {
		return nil
	}
	var out []SpaceShown
	pages, named := sps.spacePages(rq), entryNames(sps.Settings())
	unread, _ := sps.Settings().Spaces().MadeUnread()
	made := slices.Concat(sps.SpaceNames(), unread)
	slices.Sort(made)
	for _, name := range append([]string{place.MainSpaceFile}, slices.Compact(made)...) {
		if p, _ := managedPlace(name); !sps.AdminAt(user, p) {
			continue
		}
		if sp, ok := sps.spaceShown(user, name, pages, named); ok && sp.Ended == ended {
			out = append(out, sp)
		}
	}
	return out
}

// ListedSpace: a listed space as the Spaces page shows it to someone who
// isn't in it: its name, its title and its owners, nothing else, and
// whether they asked to join it (asked).
// Open to the doors as a type they show.
//
//zone:door
type ListedSpace struct {
	Name, Title string
	Owners      []string // its owners as listedOwners says them
	Asked       bool
}

// ListedSpaces: the spaces listed to rq's user (listedTo: not an archived
// one, nothing in it to join while it is), A–Z by name,
// while the wiki lists spaces (ListingOn). The space
// justAsked says Asked whatever its owners hold: the answer to the ask.
func (sps *Spaces) ListedSpaces(rq *shared.Req, justAsked string) []ListedSpace {
	s, user := sps.Settings(), rq.User
	if !sps.ListingOn() {
		return nil
	}
	var out []ListedSpace
	for _, name := range s.Spaces().Names() {
		if sp, p, ok := sps.listedTo(s, user, name); ok {
			out = append(out, ListedSpace{Name: name, Title: sp.Title, Owners: listedOwners(s, sp),
				Asked: name == justAsked || sps.asked(s, sp, p, user.Name)})
		}
	}
	return out
}

// listedOwners: the owners of the listed space sp as shown to who isn't
// in it: the users its owning entries name who can sign in, each once,
// A–Z, then "admins" and "a group" once each where such an entry owns,
// never whom they take in: who is in a group, or an admin, no other user
// sees (Groups); nor how many such entries there are.
func listedOwners(s *people.Settings, sp people.Space) []string {
	var users []string
	admins, group := false, false
	for _, e := range sp.Entries {
		switch {
		case e.Role != people.SpaceOwns:
		case e.Who == place.AdminsEntry:
			admins = true
		case strings.HasPrefix(e.Who, "@"):
			group = true
		case !access.AccountGone(s, e.Who):
			users = append(users, e.Who)
		}
	}
	slices.Sort(users)
	users = slices.Compact(users)
	if admins {
		users = append(users, "admins")
	}
	if group {
		users = append(users, "a group")
	}
	return users
}

// spaceShown: the space name (main: the main space), as shown to user,
// with pages its count of pages (spacePages) and named the names an entry
// may name (entryNames), both worked out once for all the rows.
func (sps *Spaces) spaceShown(user access.Asker, name string, pages pageCounts, named map[string]bool) (SpaceShown, bool) {
	sp, ok := sps.spaceOrUnseen(name)
	p, placed := managedPlace(name)
	if !ok || !placed {
		return SpaceShown{}, false
	}
	s := sps.Settings()
	them := sps.PlacePeople(s, p)
	v := SpaceShown{Space: sp, People: slices.Clone(them.In()), Owns: sps.OwnedBy(p, user), In: sps.Sees(p, user), Writes: sps.Writes(p, user),
		Manages: sps.ManagesSpace(user, name), Lists: sps.OwnsSpace(user, name), Pages: pages.of[name], Uncounted: pages.unread(name), Restores: sp.Ended && sps.RestoresSpace(user, name)}
	for _, e := range sp.Entries {
		if e.Who != place.EveryoneEntry && e.Who != place.AdminsEntry && !named[e.Who] {
			v.NoOne = append(v.NoOne, e.Who)
		}
	}
	v.Main = name == place.MainSpaceFile
	if i := slices.IndexFunc(sp.Entries, func(e people.SpaceEntry) bool { return e.Who == user.Name }); i >= 0 && v.In && !sp.Ended {
		rest := slices.Delete(slices.Clone(sp.Entries), i, i+1)
		v.Leaves = sp.Entries[i].Role != people.SpaceOwns || keepsOwner(rest)
	}
	// Its owners as its list takes them in (PlacePeople): the list as read
	// where it can be read and the space isn't ended, the only case asked.
	v.NoOwner = !sp.Ended && sp.Broken == "" &&
		!slices.ContainsFunc(them.Owners(), func(name string) bool { return !sps.IsViewer(s, name) })
	return v, true
}

// spaceOrUnseen: spaceOf, and a space whose file can't be looked at or is
// none (SpaceFileUnseen) as one whose file can't be read (Broken).
func (sps *Spaces) spaceOrUnseen(name string) (people.Space, bool) {
	sp, ok := sps.spaceOf(name)
	if why := sps.Settings().Spaces().SpaceFileUnseen(name); !ok && why != "" {
		return people.Space{Name: name, Title: people.DefaultTitle(name), Broken: why}, true
	}
	return sp, ok
}

// pageCounts: how many pages each space holds, by its name (spacePages).
type pageCounts struct {
	of map[string]int
	// unread: the pages of the space name couldn't all be listed, so it has
	// no count: never 0, nor that of the rest.
	unread func(name string) bool
}

// said: the count of the space name in words (pagesSaid), "pages" where it
// has none.
func (c pageCounts) said(name string) said {
	if c.unread(name) {
		return msgPagesUncounted.With()
	}
	return pagesSaid(c.of[name])
}

// spacePages: how many pages each space holds, by its name: a made
// space's folder (dev), the main space
// (main) the pages of the main space's place; from rq's list of the pages
// (PagesApart), walked once for the request: a space that couldn't be
// listed has no count, and takes no other's away; nor has one with a folder
// in it that the listing went past as it couldn't be read (LeftOut; where
// pages are rows, a page too), whose count would be too small, nor a made space
// whose file can't be looked at (SpaceFileUnseen), whose store isn't listed.
func (sps *Spaces) spacePages(rq *shared.Req) pageCounts {
	if rq == nil {
		rq = &shared.Req{} // one to keep what was left out
	}
	out := map[string]int{}
	files, unlisted, err := rq.PagesApart(sps.Content.Shared)
	pages, folders := rq.LeftOut()
	left := slices.Concat(pages, folders)
	spaces := place.SpaceFolder("") // what a made space's folder starts with: "spaces/", nothing
	for _, p := range files {
		switch {
		case place.InSpaceFolder(p.Slug) && !place.InUserFolder(p.Slug):
			name, _, _ := strings.Cut(strings.TrimPrefix(p.Slug, spaces), "/")
			out[name]++
		case sps.PlaceOf(p.Slug).Shared():
			out[place.MainSpaceFile]++
		}
	}
	return pageCounts{out, func(name string) bool {
		folder := place.SpaceFolder(name)
		if name == place.MainSpaceFile {
			folder = place.MainFolder()
		} else if sps.Settings().Spaces().SpaceFileUnseen(name) != "" {
			return true
		}
		return err != nil || unlisted.Failed(folder) || slices.ContainsFunc(left, func(rel string) bool { return shared.InFolder(rel, folder) })
	}}
}

// FoldersNoSpace: the folders in spaces/ that are no space, for an admin:
// what lies there outside the users' folders that no space's file is of
// (StraySpaces, less the folders of spaces whose list takes in no one or
// whose file can't be read);
// a spaces/ that can't be listed the error, with what was read.
func (sps *Spaces) FoldersNoSpace() ([]string, error) {
	stray, err := sps.StraySpaces()
	var out []string
	for _, f := range stray {
		if _, ok := sps.Space(path.Base(f)); !ok && sps.Settings().Spaces().SpaceFileUnseen(path.Base(f)) == "" {
			out = append(out, f)
		}
	}
	return out, err
}

// MainSpaceLine: the warning of a named wiki whose main space has no file
// or one that can't be read, "" where it has one or the wiki isn't named:
// the start's (SpacesStartLines), and that of a naming while the server
// runs, which writes no first list over a lost one (WriteMainSpace).
func (sps *Spaces) MainSpaceLine() string {
	if sps.Settings().Users == nil {
		return ""
	}
	file := people.SpaceFileName(place.MainSpaceFile)
	if why := mainUnread(sps.Settings()); why != "" {
		return fmt.Sprintf("%s can't be read (%s): the main space, everything outside the spaces' folders, is no one's until it can", file, why)
	}
	if _, ok := sps.MainSpace(); !ok {
		return fmt.Sprintf("%s isn't there: the main space, everything outside the spaces' folders, is no one's, and no one "+
			"sees it. Write it as a new wiki gets it (members = %s), or with the entries it should have", file,
			strings.Join(access.EntryWords(people.MainFirstList()), ", "))
	}
	return ""
}

// SpacesStartLines: the start's warnings of what lies in spaces/ that no
// one sees: the folders there with no space's file (no list is guessed
// for them from a name: an admin says who is in each), what else lies
// there that no space's list takes anyone into, or whose space's file can't
// be read (said so: what it lists isn't known), a spaces/ that can't be
// listed, and, in a named wiki (one with users: StartKind starts no
// format 2 without), a main space with no file, which leaves everything
// outside spaces/ no one's; one whose file can't be read (mainUnread) is said
// so, never to be written anew: it may let in fewer. A wiki not named yet has no main file before
// the naming writes it, and what lies in spaces/ is listed: no one sees it
// after the naming either, but a user's folder (StrayPrivate). A wiki that
// came to spaces/ before the upgrade wrote the spaces' files (a
// development build's) is not mended: these lines name what it lacks.
// Where nobody is in the main space, which is no fault, they say what
// sign-up and ZONE_PUBLIC come to (nobodyInMainLines).
func (sps *Spaces) SpacesStartLines() []string {
	var lines []string
	if line := sps.MainSpaceLine(); line != "" {
		lines = append(lines, line)
	}
	lines = append(lines, sps.nobodyInMainLines()...)
	stray, err := sps.StraySpaces()
	if err != nil {
		lines = append(lines, fmt.Sprintf("what lies in the spaces' folders that no one sees isn't known: %v", err))
	}
	noSpace, _ := sps.FoldersNoSpace() // its error is stray's, said above
	if len(noSpace) > 0 {
		lines = append(lines, fmt.Sprintf("%s: no space's file names them (%s), so no one sees what lies there, and Zonewiki doesn't guess "+
			"who should from a name. On the host, move each out of the wiki's folder; one that holds a git repository of your own then "+
			"becomes a space with zonewiki space adopt THAT-FOLDER NAME +ENTRY:owns (where an adopt of it was cut off, leave it and run "+
			"that command again; where Zonewiki made its repository, or there is no folder to move, as in a database, write %s by hand)", strings.Join(noSpace, ", "), people.SpaceFileName("<name>"), people.SpaceFileName("NAME")))
	}
	for _, p := range stray {
		if slices.Contains(noSpace, p) {
			continue
		}
		// An emptied file may be mended by a list (mendedByList).
		if sp, _ := sps.spaceOrUnseen(path.Base(p)); sp.Broken != "" && sp.Broken != people.MsgSpaceFileEmpty {
			lines = append(lines, fmt.Sprintf("%s: its space's file can't be read (%s), so no one sees it until it can", p, sp.Broken))
		} else {
			lines = append(lines, fmt.Sprintf("%s: its space's member list takes in no one, so no one sees it: an admin says who is in it on "+
				"Spaces (zonewiki space members NAME +ENTRY)", p))
		}
	}
	return lines
}

// nobodyInMainLines: the start's lines on what sign-up and a public wiki show
// while nobody is in the main space. Another space may take in everyone, so a
// new account isn't said to see nothing; a visitor is in no other space. None
// of a wiki not named yet, where neither is on.
func (sps *Spaces) nobodyInMainLines() []string {
	s := sps.Settings()
	if s.Users == nil || !s.NobodyInMain() {
		return nil
	}
	const add = "on Spaces (or: zonewiki space members main +everyone:writes +admins:owns)"
	var lines []string
	if sps.SignupOn(s) {
		sees := "only the spaces that take it in"
		if s.SignupRole == people.RoleEditor {
			sees = "only its own pages and the spaces that take it in"
		}
		lines = append(lines, fmt.Sprintf("sign-up is on, but nobody is in the main space: a new account sees %s. An admin adds people to it %s", sees, add))
	}
	if sps.Cfg.Public != "" {
		lines = append(lines, fmt.Sprintf("ZONE_PUBLIC=%s shows visitors nothing but the sign-in page, as nobody is in the main space: only everyone on its member list shows them its pages. An admin adds it %s", sps.Cfg.Public, add))
	}
	return lines
}

// SpaceChange: a change of a space's member list or title, a line of
// .zone/spaces.log, as Manage… lists it: when, by whom ("" for Zonewiki
// or the host), the entries added, taken out and changed (with the role
// they have now), the title it was given ("" where that didn't change),
// or that its file was saved without any of these (AddsNobody);
// or who came into it and who left it by a change elsewhere, to a group
// its list names or to who is an admin (CameIn, Left).
// Open to the doors as a type they show.
//
//zone:door
type SpaceChange struct {
	At                      time.Time
	By                      string
	Added, Removed, Changed []string
	Title                   string
	Listed                  string // "on" where it was marked listed, "off" where no longer; "" neither
	CameIn, Left            []string
	AddsNobody              bool   // its file saved with no entry added, taken out or changed: an answer JustMe's line, an edit of a comment
	Share                   string // "made" or "revoked": a share link into the space; "" neither
}

// How many of a space's changes Manage… lists, the newest: spaceChangesShown
// of its member list and title, and besides shareChangesShown of its share
// links, made and revoked by who only writes in it, so that they push no
// change of the list out.
const (
	spaceChangesShown = 20
	shareChangesShown = 20
)

// spacesLogLineMax: the longest line of the spaces log SpacesChanges
// reads; a longer one is passed over.
const spacesLogLineMax = 1 << 20

// SpaceChanges: the latest changes to the space name's member list and
// title, as SpacesChanges lists them.
func (sps *Spaces) SpaceChanges(user access.Asker, name string) []SpaceChange {
	out, _ := sps.SpacesChanges(user, name)
	return out[name]
}

// SpacesChanges: by name, for each of the spaces names, the latest changes
// to its member list and title, and its share links made and revoked
// (spaceChangesShown, shareChangesShown), newest first, the log read once for all of them; for user, who is in it or manages it
// (ManagesSpace): so an admin who lets themselves in, and out again, is
// seen to by its members. No key (nil) for a space anyone else asks of,
// nor for an ended space, which is no one's, and a line of such a space is
// passed over, as is one that says a space ended, or restored and nothing
// else (restoredAlone). A line of the log that can't be read (over
// spacesLogLineMax, or no line of the log) is passed over, and logged; a
// log that can't be read, or not to its end, lists none, which unread says
// and the server's log: the list itself is what holds. Who sees them and
// the log are of one set (UnderOneSet), so who is taken off a space
// meanwhile isn't told what came after.
func (sps *Spaces) SpacesChanges(user access.Asker, names ...string) (out map[string][]SpaceChange, unread bool) {
	sps.UnderOneSet(user, func(*people.Settings) { out, unread = sps.spacesChanges(user, names) })
	return out, unread
}

// changesShown: those of the spaces names whose changes user is shown
// (SpacesChanges), each with none yet.
func (sps *Spaces) changesShown(user access.Asker, names []string) map[string][]SpaceChange {
	out := map[string][]SpaceChange{}
	for _, name := range names {
		if _, told := sps.SpaceToldTo(user, name); told {
			out[name] = []SpaceChange{}
		}
	}
	return out
}

// SpaceToldTo: the space name (main: the main space) as its file says,
// where user may be told what was done to it: it isn't ended, and they are
// in it or manage it. ok false for any other, as for one that isn't there.
func (sps *Spaces) SpaceToldTo(user access.Asker, name string) (sp people.Space, ok bool) {
	p, placed := managedPlace(name)
	sp, there := sps.spaceOf(name)
	if !placed || !there || sp.Ended || !sps.Sees(p, user) && !sps.ManagesSpace(user, name) {
		return people.Space{}, false
	}
	return sp, true
}

// spacesChanges: SpacesChanges, once.
func (sps *Spaces) spacesChanges(user access.Asker, names []string) (out map[string][]SpaceChange, unread bool) {
	out = sps.changesShown(user, names)
	if len(out) == 0 {
		return out, false
	}
	sps.SpacesLogReads.Add(1)
	f, err := sps.SpacesLog()
	if errors.Is(err, fs.ErrNotExist) {
		return out, false
	}
	if err != nil {
		oplog.Logf("the spaces log couldn't be read, so no changes of spaces are listed: %v", err)
		return out, true
	}
	defer f.Close()
	skipped, err := eachSpacesLogLine(f, func(line []byte) bool {
		var l people.SpaceLogLine
		if json.Unmarshal(line, &l) != nil {
			return false
		}
		got, shown := out[l.Space]
		if !shown || l.Ended || restoredAlone(l) {
			return true
		}
		out[l.Space] = withSpaceChange(got, spaceChangeOf(l))
		return true
	})
	if skipped > 0 {
		oplog.Logf("the spaces log: %d line(s) passed over in the changes of spaces (over 1 MB, or no line of the log)", skipped)
	}
	if err != nil { // the latest changes can't be told
		oplog.Logf("the spaces log couldn't be read to its end, so no changes of spaces are listed: %v", err)
		for name := range out {
			out[name] = []SpaceChange{}
		}
	}
	for _, got := range out {
		slices.Reverse(got)
	}
	return out, err != nil
}

// withSpaceChange: got, a space's changes, oldest first, and c after them;
// the oldest of c's kind, a share link's or any other, goes where that has as
// many as are shown.
func withSpaceChange(got []SpaceChange, c SpaceChange) []SpaceChange {
	most, oldest, n := spaceChangesShown, 0, 0
	if c.Share != "" {
		most = shareChangesShown
	}
	for i := len(got) - 1; i >= 0; i-- {
		if (got[i].Share != "") == (c.Share != "") {
			oldest = i
			n++
		}
	}
	if n == most {
		got = slices.Delete(got, oldest, oldest+1)
	}
	return append(got, c)
}

// restoredAlone: l says its space restored and no change of its list or
// title: a restore's line, not one of an older version's Share…, which took a
// name back and let someone in or gave another title.
func restoredAlone(l people.SpaceLogLine) bool {
	return l.Restored && l.Title == nil && len(l.Added)+len(l.Removed)+len(l.Changed) == 0
}

// eachSpacesLogLine hands each line of the spaces log r to each, without
// its newline, blank lines none; a line over spacesLogLineMax, or one
// each says it can't read (false), is passed over and counted in skipped.
// An error where r couldn't be read to its end.
func eachSpacesLogLine(r io.Reader, each func(line []byte) (read bool)) (skipped int, err error) {
	br := bufio.NewReader(r)
	var line []byte
	long := false
	for {
		chunk, err := br.ReadSlice('\n')
		long = long || len(line)+len(chunk) > spacesLogLineMax+1 // +1: its newline
		if !long {
			line = append(line, chunk...)
		}
		if err == bufio.ErrBufferFull {
			continue // the line goes on
		}
		if text := bytes.TrimSuffix(line, []byte("\n")); long || len(text) > 0 && !each(text) {
			skipped++
		}
		line, long = line[:0], false
		if err == io.EOF {
			return skipped, nil
		}
		if err != nil {
			return skipped, err
		}
	}
}

// spaceChangeOf: the row a line of the spaces log is in SpacesChanges. One
// that says nothing but when, who and which space is a save of the list that
// changed no entry (AddsNobody).
func spaceChangeOf(l people.SpaceLogLine) SpaceChange {
	c := SpaceChange{By: l.By, Added: l.Added, Removed: l.Removed, Changed: l.Changed, CameIn: l.CameIn, Left: l.Left, Share: l.Share}
	c.At, _ = time.Parse(time.RFC3339, l.At)
	if l.Title != nil {
		c.Title = cmp.Or(*l.Title, l.Space) // none: its name
	}
	if l.Listed != nil {
		c.Listed = map[bool]string{true: "on", false: "off"}[*l.Listed]
	}
	c.AddsNobody = reflect.DeepEqual(l, people.SpaceLogLine{At: l.At, By: l.By, Space: l.Space})
	return c
}
