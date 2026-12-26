// Making, managing, leaving and closing a space (docs/spec/users.md, Making
// and managing a space): the operations the Spaces page (/spaces, spacesweb.go) and the
// command zonewiki space ask, each with the place it changes. Whoever may
// write makes a space and owns it; its owners, and an admin who isn't in
// it, change its member list and title and close it; its owners alone mark
// it listed (SpaceListedOp); whoever its list names leaves it. Every one of these is a write, so a viewer who owns, or a
// connection that only reads, changes nothing. A space keeps an owner: no
// change leaves its list without an entry that owns. A change that takes
// the space from anyone, or shows it to anyone new, is asked first
// (AskError), and so are closing it and reopening it.
//
// A space's name is its folder (dev/, a repository of its own where each space is a store) and the path its history is read under, so
// it is taken for good (SpaceNameTaken): a closed space keeps its file,
// with ended = yes, its list as it stood (ListOf) and everything in it, and
// nobody opens it, until an owner of it or an admin reopens it
// (RestoreSpaceOp). The file is written first and
// the folder after, so a stop in between leaves a space without pages,
// never pages without their space. To anyone who isn't in a space and
// isn't an admin it is not there: every refusal about one reads as for a
// space that isn't.
//
// The file itself, its lookups and the log are access/spacefile.go's; who an
// entry takes in access/membership.go's. Closing and reopening a space is
// spaceend.go's; a private space made, renamed and removed
// spaceprivate.go's.

package spaces

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// spaceNamedMost: up to how many people a question about a space names;
// more are said by their number ("14 people").
const spaceNamedMost = 8

// peopleSaid: people by their names, more than spaceNamedMost by their
// number, none as nobody.
func peopleSaid(names []string) fmt.Stringer {
	switch {
	case len(names) == 0:
		return access.MsgPlaceWhoNobody.With()
	case len(names) > spaceNamedMost:
		return shared.MsgPeopleCount.With(len(names))
	}
	return tasksyntax.NameList(strings.Join(names, ", "))
}

// managedPlace: the place of the space name as managing it asks: the main
// space's for main (main/), a made space's for a name
// one can have (SpaceName); ok false for any other name.
func managedPlace(name string) (place.Place, bool) {
	switch {
	case name == place.MainSpaceFile:
		return place.Everyone(), true
	case place.SpaceName(name):
		return access.SpacePlace(name), true
	}
	return place.Place{}, false
}

// spaceOf: the space name's file as read: the main space's for main
// (MainSpace), a made space's for any other name (Space).
func (sps *Spaces) spaceOf(name string) (people.Space, bool) {
	if name == place.MainSpaceFile {
		return sps.MainSpace()
	}
	return sps.Space(name)
}

// SpaceNameOf: the space's name text names (lowercase, its spaces around
// it trimmed), or why it can be none: not lowercase letters, digits and
// hyphens, longer than 40, or one of private, main, everyone and admins,
// which stand for places and people wherever a space is named.
// Open to the doors as a pure function of what was typed.
//
//zone:door
func SpaceNameOf(text string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(text))
	if !place.SpaceName(name) {
		return "", refusal.Refuse(msgSpaceName, strings.TrimSpace(text), people.MsgGroupNameRule.With())
	}
	return name, nil
}

// newSpaceNameOf: SpaceNameOf for a made space not there yet, which has
// none of the names adopt refuses either
// (place.ReservedSpaceNames). A private space may be called spaces or
// groups: its folder is in its user's.
func newSpaceNameOf(text string) (string, error) {
	name, err := SpaceNameOf(text)
	if err == nil && slices.Contains(place.ReservedSpaceNames, name) {
		return "", refusal.Refuse(msgSpaceNameReserved, name)
	}
	return name, err
}

// SpaceNameTaken: no new space may have the name, for good: a space has it
// or had it, a connection's limit or a watch names it, or it is held
// (nameFreeButFolder, the one list of these), a folder lies under it
// (FolderLies: in a store per space anything at its place on the disk), or
// the history holds anything under <name>/. What can't be read takes it.
// What the history holds there is read by who is in the space of that name
// (HistoryPlaceOf), so a new space on such a name would be shown a
// stranger's past. Folders are judged in any case, as PlaceOf and
// HistoryPlaceOf read a path. A user's or a group's name is no space's, so
// neither takes it.
func (sps *Spaces) SpaceNameTaken(name string) bool {
	folder := place.SpaceFolder(name)
	return sps.nameFreeButFolder(name) != nil || sps.FolderLies(folder) || sps.FolderHasHistory(folder)
}

// grantsName: a connection's limit (in .zone/grants) or an open
// authorization code's names the space name: a connection given that name
// before would reach a new space of it. A file that can't be read names
// every name.
func (sps *Spaces) grantsName(name string) bool {
	names := func(l access.Less) bool { return l.Spaces != nil && slices.Contains(*l.Spaces, name) }
	sps.AuthCodes.Lock()
	for _, c := range sps.AuthCodes.ByHash {
		if names(c.Less) {
			sps.AuthCodes.Unlock()
			return true
		}
	}
	sps.AuthCodes.Unlock()
	grants, err := sps.ReadGrants()
	if err != nil {
		return true
	}
	return slices.ContainsFunc(grants, func(g access.Grant) bool { return names(g.Less) })
}

// watchesName: a user's watch file names a page or folder in the space
// name's folder (a watch, a page seen, a mention), in any case, or follows
// a list of it: what a watch tells reads the past, so a new space of the
// name would tell a stranger's news. content's WatchesUnder reads every
// file from disk; one that can't be read names every name.
func (sps *Spaces) watchesName(name string) bool {
	return sps.WatchesUnder(place.SpaceFolder(name), taskmodel.SpaceOwner(name).String()+"#")
}

// CheckSpaceEntries: why the entries can't be a space's member list, nil
// when they can: an entry that doesn't read back as itself (ParseSpaceEntry:
// a role it doesn't know, a name no entry can have), one named twice, or
// one that names no user and no group of the wiki in the settings s (everyone and admins name no one and
// are always there). Whether it keeps an owner is keepsOwner's.
func CheckSpaceEntries(s *people.Settings, entries []people.SpaceEntry) error {
	if _, err := access.MemberWords(entries); err != nil {
		return err
	}
	named := entryNames(s)
	for _, e := range entries {
		if e.Who != place.EveryoneEntry && e.Who != place.AdminsEntry && !named[e.Who] {
			return refusal.RefuseAs(refusal.RefusedInvalid, msgSpaceNoOne, e.Who)
		}
	}
	return nil
}

// namedInFile: CheckSpaceEntries of the entries a change by by brings into
// a space's list, against the settings file as it is now. The settings in
// effect may be older for a moment and still know a group or user the file
// has renamed or ended, whose entry would name no one once they follow, or
// whoever is given the name later. Asked under the settings lock, held
// shared by every writer of a space's file (LockSpaceFile): no Zonewiki
// changes the file, nor what the lists name for it (saveConfig), before the
// list is written. It takes no lock. Where the file doesn't say who is there
// (settingsInFile's error) it refuses, the settings in effect never taken
// in its place (settingsBefore): the host and an admin are told why, anyone
// else only that it can't be done now, as the error may name users and
// their addresses. The host's entries (by "") that name no user or group
// (everyone, admins, or none: names only taken out) ask nothing of the file.
func (sps *Spaces) namedInFile(by string, entries []people.SpaceEntry) error {
	if by == "" && !slices.ContainsFunc(entries, func(e people.SpaceEntry) bool { return e.Who != place.EveryoneEntry && e.Who != place.AdminsEntry }) {
		return nil
	}
	s, err := sps.settingsInFile()
	if err == nil {
		return CheckSpaceEntries(s, entries)
	}
	if by == "" || sps.Settings().IsAdmin(by) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgSettingsUnknown, err)
	}
	oplog.Logf("a space's member list isn't written for %s, as who the settings file names can't be told: %v", by, err)
	return refusal.RefuseAs(refusal.RefusedConflict, msgNamesNotNow)
}

// ParseSpaceEntries: the entries text writes, commas or spaces between
// them ("@family, bob:owns"; writes where no role is said), checked
// (CheckSpaceEntries) against the settings s.
// Open to the doors as a pure function of the settings and what was typed.
//
//zone:door
func ParseSpaceEntries(s *people.Settings, text string) ([]people.SpaceEntry, error) {
	var entries []people.SpaceEntry
	for _, w := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' || r == '\r' }) {
		e, ok := people.ParseSpaceEntry(w)
		if !ok {
			return nil, refusal.Refuse(msgSpaceNoEntries, w)
		}
		entries = append(entries, e)
	}
	return entries, CheckSpaceEntries(s, entries)
}

// SpaceEntriesText: the entries as a form's field and a confirmation write
// them ("@family:writes, bob:owns").
// Open to the doors as a pure function, for the forms and the commands.
//
//zone:door
func SpaceEntriesText(entries []people.SpaceEntry) string {
	words := make([]string, len(entries))
	for i, e := range entries {
		words[i] = e.String()
	}
	return strings.Join(words, ", ")
}

// keepsOwner: one of the entries owns.
func keepsOwner(entries []people.SpaceEntry) bool {
	return slices.ContainsFunc(entries, func(e people.SpaceEntry) bool { return e.Role == people.SpaceOwns })
}

// withOwner: the entries with name's own entry owning: raised where it is
// there, added at the end where it isn't.
func withOwner(entries []people.SpaceEntry, name string) []people.SpaceEntry {
	out := slices.Clone(entries)
	for i, e := range out {
		if e.Who == name {
			out[i].Role = people.SpaceOwns
			return out
		}
	}
	return append(out, people.SpaceEntry{Who: name, Role: people.SpaceOwns})
}

// MayMakeSpace: user may make a space: a user of the wiki who may write
// (not a viewer, not disabled, not a connection that only reads); never a
// visitor, and nobody in a wiki not named yet. The same as for a group
// (mayMakeGroup), under every set a write is asked under.
func (sps *Spaces) MayMakeSpace(user access.Asker) bool {
	return sps.mayMakeGroup(user)
}

// MakeSpaceOp makes the space nameText for user, who owns it: its file,
// with the title (its name where empty) and the entries besides theirs
// (user's own, if named, made to own). Refused for who may not write, for
// a name no new space can have (newSpaceNameOf) and one taken (SpaceNameTaken:
// "taken" is all that is said), a title with a lock (mdtext.HasLockSign),
// and entries that can't be a list.
// Its file, then its repository (MakeStore), there before the answer; one
// that can't be made is said in the log, and the space is there all the
// same. Its home comes after, at the first visit of someone in the space
// who writes (SpaceHomeText), as this request was let in before the space
// was, so writes nothing in it (UnderBoth). Returns the name.
func (sps *Spaces) MakeSpaceOp(user access.Asker, nameText, title string, entries []people.SpaceEntry) (string, error) {
	if !sps.MayMakeSpace(user) {
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := newSpaceNameOf(nameText)
	if err != nil {
		return "", err
	}
	title = strings.TrimSpace(title)
	if people.SpaceTitleBad(title) {
		return "", refusal.Refuse(msgSpaceTitleBad)
	}
	if mdtext.HasLockSign(title) {
		return "", refusal.Refuse(msgSpaceTitleLock)
	}
	entries = withOwner(entries, user.Name)
	if err := CheckSpaceEntries(sps.Settings(), entries); err != nil {
		return "", err
	}
	if err := sps.spaceFilesAway(); err != nil {
		return "", err
	}
	// Taken whoever asks: an ended space's members, whom its place refuses
	// every write, are told "taken" too. No one is in a space not made
	// yet, so its place is asked nothing: who makes it owns it.
	if sps.SpaceNameTaken(name) {
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	err = sps.writeNewSpace(user.Name, name, title, entries, func() error {
		if !sps.MayMakeSpace(user) { // lowered while this waited for the lock
			return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
		}
		return nil
	})
	if err == nil {
		sps.MakeStore(storage.StoreKey(name))
	}
	return name, err
}

// spaceFilesAway: why no space is made while the spaces' files' folder
// can't be listed (a disk not mounted, a folder no one may read): what it
// holds, a space of the name too, can't be told. Nil where it can be, or
// isn't there yet. Its log line is LoadSpaceBook's.
func (sps *Spaces) spaceFilesAway() error {
	if !sps.spaceFilesUnread() {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgEntriesNotNow)
}

// spaceFilesAwayOnHost: spaceFilesAway in the words for the host, who can
// mend the folder: which it is, and not to remove it.
func (sps *Spaces) spaceFilesAwayOnHost() error {
	if !sps.spaceFilesUnread() {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceFilesUnread, spaceFilesPath)
}

// spaceFilesUnread: the spaces' files' folder is there and can't be listed.
func (sps *Spaces) spaceFilesUnread() bool {
	return slices.Contains(sps.Settings().Spaces().Unreadable(), spaceFilesPath)
}

// writeNewSpace writes the file of the new space name, by by: its title
// (unless it is the name) and its entries. Refused as taken when, under
// the file's lock, a file is found there after all (made meanwhile, an
// empty one, a link or a folder too, or one that can't be read), or a line
// on .zone/repos (an adopt's) or a space's deletion left open names the
// name (keyHeld): adopt holds the settings lock from its last check to its
// file, so a maker that checked before it sees one of the two here
// (design-8 S6). may (nil for the host) is asked under the lock first; its error is why nothing is written.
// Then the entries are checked against the settings file (namedInFile;
// adopt, which holds the settings lock, has checked them under it itself).
func (sps *Spaces) writeNewSpace(by, name, title string, entries []people.SpaceEntry, may func() error) error {
	return sps.writeNewSpaceFile(name, title, entries, func() error {
		if may != nil {
			if err := may(); err != nil {
				return err
			}
		}
		if sps.keyHeld(name) != nil {
			return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
		}
		return sps.namedInFile(by, entries)
	}, func(edit people.SpaceEdit) error { return sps.ChangeSpaceFile(by, name, edit) })
}

// writeNewSpaceFile: writeNewSpace through write (ChangeSpaceFile, or
// the held file: adoptMadeFile), may (nil: nothing) asked first under the
// file's lock, its error why nothing is written.
func (sps *Spaces) writeNewSpaceFile(name, title string, entries []people.SpaceEntry, may func() error, write func(people.SpaceEdit) error) error {
	words, err := access.MemberWords(entries)
	if err != nil {
		return err
	}
	taken, read := refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name), false
	err = write(func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		read = true
		if may != nil {
			if err := may(); err != nil {
				return err
			}
		}
		if strings.TrimSpace(f.Text()) != "" || was.Broken != "" { // an emptied one is there too
			return taken
		}
		f.Set("", "members", strings.Join(words, ", "))
		if title != "" && title != name {
			f.Set("", "title", title)
			line.Title = &title
		}
		line.Diff(was, entries)
		return nil
	})
	if _, broken := refusal.RefusalOf(err); broken && !read { // a file there that can't be read
		return taken
	}
	return err
}

// SpaceHomeText: what the home of the space name holds when Zonewiki makes
// it: its title, a line that asks what it is for, and who sees it.
func (sps *Spaces) SpaceHomeText(name string) string {
	title := name
	if sp, ok := sps.Space(name); ok {
		title = sp.Title
	}
	return spaceHomeText(title)
}

// MakeGroupHomeOp makes the home of group (GroupHomeSlug), SpaceHomeText
// written as any page and committed in user's name, when it isn't there
// yet; one there is left as it is (EnsureHomeOp). Under the page lock
// (ph), as every page write, so two first visits make it once. Who may not
// write there is refused as for any page.
func (sps *Spaces) MakeGroupHomeOp(ph shared.PagesHeld, user access.Asker, group string) error {
	if err := sps.CheckHeld(ph, "MakeGroupHomeOp"); err != nil {
		return err
	}
	slug := sps.GroupHomeSlug(group)
	// The name judged without a file (PageNamed), on every store.
	if !sps.CanWrite(user, slug) || !sps.PageNamed(slug) {
		return sps.RefuseNotWritable(user, slug, access.MsgNoPage.With(slug))
	}
	return sps.EnsureHomeOp(ph, user, slug, sps.SpaceHomeText(group))
}

// spaceHomeText: SpaceHomeText of a space titled title.
func spaceHomeText(title string) string {
	return "# " + title + "\n\n_What is this space for? A team, a project: say it here in a line or two._\n\n" +
		"Pages in this space are seen by its members, as its member list on Spaces says, and by no one else in this wiki.\n\n## Links\n\n"
}

// ManagesSpace: user changes the space name's member list and title and
// ends it: one of its owners (OwnedBy), or an admin, who manages every
// space without being in it, through a connection only the spaces it
// reaches (AdminAt). An ended space is managed by no one: its
// list stays as it stood until it is reopened (RestoreSpaceOp), and
// asked as a write is (UnderBoth).
func (sps *Spaces) ManagesSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	if !ok || !there || sp.Ended {
		return false
	}
	return sps.UnderBoth(user, func(u access.Asker) bool {
		s := sps.SettingsUnder(u)
		list, _ := s.MembersIn(p)
		return !list.Closed() && (sps.AdminAt(u, p) || sps.OwnedBy(p, u))
	})
}

// spaceToManage: the space name as its file says and its place, for user,
// who manages it (ManagesSpace) and may write; to anyone else who isn't in
// it there is no such space, and to one who is but doesn't manage it, or
// changes nothing, the refusal says so. A closed space is said to be closed
// to who may reopen it (RestoresSpace), one closed for good to its owner
// and an admin whose connection reaches it (toldForGood); to its other members
// it isn't there. The space, its title and what user is to it are of one
// set of settings (UnderOneSet).
func (sps *Spaces) spaceToManage(user access.Asker, name string) (sp people.Space, p place.Place, err error) {
	p, _ = managedPlace(name)
	sps.UnderOneSet(user, func(s *people.Settings) {
		var there bool
		sp, there = sps.spaceOf(name)
		if sps.ManagesSpace(user, name) {
			err = sps.CapRefused(user, p)
			return
		}
		switch err = refusal.ErrNotFound; {
		case !there || s.Users[user.Name] == nil:
		case sps.toldForGood(user, sp):
			err = closedForGoodRefused(sp)
		case sps.RestoresSpace(user, name):
			err = refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndedClosed, sp.Title)
		case sps.Sees(p, user):
			err = refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceOwnersOnly, sp.Title)
		}
	})
	if err != nil {
		return people.Space{}, place.Place{}, err
	}
	return sp, p, nil
}

// guidePulledPages: how many pages of the main space's folder the wiki's
// guide pulls in (WikiGuidePulls), its own files at the top aside: the
// guide's, which every user reads however the main space is narrowed, as
// a line the guide holds already stays. Asked of the store: a page it
// couldn't say of is counted, so the question never says fewer pages
// stay read than do.
func (sps *Spaces) guidePulledPages() int {
	n := 0
	for slug := range sps.WikiGuidePulls() {
		if sps.GuideAtTopNow(slug) {
			continue
		}
		if there, err := storage.Exists(context.Background(), sps.PageStore(), slug); there || err != nil {
			n++
		}
	}
	return n
}

// membersAsk: what changing the space sp's list (as sp has it) to the
// entries would do to who sees it and who changes it, as a question:
// whom it takes the space from and whom it shows it to (readers among
// them), for the main space how many pages go dark for who loses it and
// how many more the wiki's guide pulls in, which stay read by every user
// (guidePulledPages); then who still reads it but no longer changes it,
// and who changes it now who only read it (RoleChanges). nil when it does
// none of these (a role changed between writes and owns, an entry that
// takes in nobody new). facts: who loses and gains it, who is lowered and
// raised, by name, which the question says by their number past
// spaceNamedMost: what a yes to it is a yes to (membersAsked).
func (sps *Spaces) membersAsk(sp people.Space, entries []people.SpaceEntry) (*said, string) {
	was, after := sps.ListPeople(sp.Name, sp.Entries), sps.ListPeople(sp.Name, entries)
	var lose, gain []string
	for _, name := range was.In() {
		if !slices.Contains(after.In(), name) {
			lose = append(lose, name)
		}
	}
	for _, name := range after.In() {
		if !slices.Contains(was.In(), name) {
			gain = append(gain, name)
		}
	}
	lowered, raised := sps.RoleChanges(was, after)
	var parts sentences
	if sight, ok := sps.sightSaid(sp, lose, gain); ok {
		parts = append(parts, sight)
	}
	if len(lowered) > 0 {
		parts = append(parts, msgSpaceNoLongerWrites.With(peopleSaid(lowered), sp.Title))
	}
	if len(raised) > 0 {
		parts = append(parts, msgSpaceNowWrites.With(peopleSaid(raised), sp.Title))
	}
	var ask said
	switch {
	case len(parts) == 0:
		return nil, ""
	case len(parts) == 1 && len(lose) > 0 && len(gain) == 0:
		ask = msgSpaceAskTakeOut.With(parts)
	case len(parts) == 1 && len(gain) > 0 && len(lose) == 0:
		ask = msgSpaceAskLetIn.With(parts)
	default:
		ask = msgSpaceAskChange.With(parts)
	}
	return &ask, "lose " + strings.Join(lose, ",") + "\ngain " + strings.Join(gain, ",") +
		"\nlowered " + strings.Join(lowered, ",") + "\nraised " + strings.Join(raised, ",")
}

// sightSaid: whom a change of the space sp's list takes it from (lose) and
// whom it shows it to (gain), as the question's first sentence; ok false
// when neither.
//
//zone:complex 19
func (sps *Spaces) sightSaid(sp people.Space, lose, gain []string) (sight said, ok bool) {
	main := sp.Name == place.MainSpaceFile
	pulled := 0 // the main space's pages the wiki's guide pulls in, which stay read
	if main && len(lose) > 0 {
		pulled = sps.guidePulledPages()
	}
	switch {
	case len(lose) > 0 && main && len(gain) > 0 && pulled > 0:
		return msgMainTakesShowsGuide.With(peopleSaid(lose), sp.Title, sps.spacePages(nil).said(place.MainSpaceFile), peopleSaid(gain), pulled), true
	case len(lose) > 0 && main && len(gain) > 0:
		return msgMainTakesShows.With(peopleSaid(lose), sp.Title, sps.spacePages(nil).said(place.MainSpaceFile), peopleSaid(gain)), true
	case len(lose) > 0 && main && pulled > 0:
		return msgMainTakesFromGuide.With(peopleSaid(lose), sp.Title, sps.spacePages(nil).said(place.MainSpaceFile), pulled), true
	case len(lose) > 0 && main:
		return msgMainTakesFrom.With(peopleSaid(lose), sp.Title, sps.spacePages(nil).said(place.MainSpaceFile)), true
	case len(lose) > 0 && len(gain) > 0:
		return msgSpaceTakesShows.With(peopleSaid(lose), sp.Title, peopleSaid(gain)), true
	case len(lose) > 0:
		return msgSpaceTakesFrom.With(peopleSaid(lose), sp.Title), true
	case len(gain) > 0:
		return msgSpaceShowsTo.With(peopleSaid(gain), sp.Title), true
	}
	return sight, false
}

// sentences: a question's sentences, said one after another.
type sentences []said

func (ss sentences) String() string {
	words := make([]string, len(ss))
	for i, s := range ss {
		words[i] = s.String()
	}
	return strings.Join(words, " ")
}

// SpaceMembersOp sets the member list of the space name to entries, for
// user, who manages it, by a form opened when the list was was
// (SpaceEntriesText). Where the space's file has another list by now it is
// refused and nothing is asked: a group renamed since has its new name
// there, and the form's old one may be another group's. A space keeps an owner: a list without an entry
// that owns is refused. A change that takes the space from anyone, or
// shows it to anyone new, is asked first (AskError) unless confirmed is the
// Digest of the question it returns (membersAsked), asked from the list it
// has now: a yes to one list is none to another, nor to the same list once another owner
// has changed it meanwhile, nor once the people it named have changed.
// The question is asked, and its yes checked, on the list in the space's
// file under its lock, the lock the write is made under: another owner's
// change written meanwhile, taken up yet or not, is never undone unasked.
// It holds at the people's next request. That user manages the space is
// asked again under that lock (as for its title, listed and archived), of
// that list too (spaceToEdit): they may have been lowered while this
// waited for it. The names are checked there once more, against the
// settings file (namedInFile), before anything is asked.
func (sps *Spaces) SpaceMembersOp(user access.Asker, name, was string, entries []people.SpaceEntry, confirmed string) error {
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return err
	}
	if err := CheckSpaceEntries(sps.Settings(), entries); err != nil {
		return err
	}
	if !keepsOwner(entries) {
		return refusal.Refuse(msgSpaceKeepsOwner)
	}
	return sps.editSpaceMembers(user.Name, name, func(now people.Space) ([]people.SpaceEntry, error) {
		if err := sps.spaceToEdit(user, now); err != nil {
			return nil, err
		}
		if SpaceEntriesText(now.Entries) != was {
			return nil, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceListChanged, now.Title)
		}
		if err := sps.namedInFile(user.Name, entries); err != nil {
			return nil, err
		}
		if asked := sps.membersAsked(now, entries); asked != nil && confirmed != asked.Digest() {
			return nil, asked
		}
		return entries, nil
	})
}

// thereAndOpen: nil where the space, whose file is being written, is there
// and open as its file has it (was), read under its lock; else there is no
// such space to change: its file is gone since the settings in effect read
// it, so writing it would make one that holds the change alone, or it was
// closed or deleted for good. An empty file is refused as one that can't be
// read: it may have said that the space is deleted for good, and the change
// alone would read as a whole file; only a list mends it, where the space
// wasn't deleted (mendedByList). The main space is asked as any: what makes its first file
// (WriteMainSpace) doesn't come here.
func (sps *Spaces) thereAndOpen(was people.Space) error {
	switch there, err := sps.SpaceFileThere(was.Name); {
	case err != nil:
		return err
	case !there, was.Ended:
		return refusal.ErrNotFound
	case was.Broken != "":
		return refusal.Refuse(people.MsgSpaceFileBroken, people.SpaceFileName(was.Name), was.Broken)
	}
	return nil
}

// spaceToEdit: why user doesn't change the space whose file is being
// written, nil where they do: spaceToManage, and asked of the space as its
// file has it too (was), read under its lock: another's change written and
// not in effect yet may have lowered them, taken them off or closed it
// (thereAndOpen). An admin manages it whatever its list says (AdminAt).
func (sps *Spaces) spaceToEdit(user access.Asker, was people.Space) error {
	sp, p, err := sps.spaceToManage(user, was.Name)
	if err == nil {
		err = sps.thereAndOpen(was)
	}
	switch {
	case err != nil:
		return err
	case sps.AdminAt(user, p), sps.inAsRead(user, was).Owns():
		return nil
	case sps.inAsRead(user, was).In():
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceOwnersOnly, sp.Title)
	}
	return refusal.ErrNotFound
}

// inAsRead: how the list of the space was, as its file has it, takes user
// in, whether it is ended or not; which limits a connection has is asked of
// the settings in effect (spaceToManage, reopens).
func (sps *Spaces) inAsRead(user access.Asker, was people.Space) people.Membership {
	was.Ended = false
	return people.ListOf(was).MembershipIn(sps.Settings(), user.Name, false)
}

// membersAsked: the question of changing the space was's member list to
// now (membersAsk), nil where it asks nothing, with what its yes is to
// besides its words: the space's name, both lists and the people the
// question named, so a yes to one change is none to another, nor to the
// same change of another space, nor to the same list from another one (a
// change by another owner in between, which the question didn't say), nor
// to other people (a group it names changed).
func (sps *Spaces) membersAsked(was people.Space, now []people.SpaceEntry) *shared.AskError {
	ask, facts := sps.membersAsk(was, now)
	if ask == nil {
		return nil
	}
	return &shared.AskError{Said: *ask, Facts: fmt.Sprintf("members of %q\nwas %q\nnow %q\n", was.Name, SpaceEntriesText(was.Entries), SpaceEntriesText(now)) + facts}
}

// SpaceTitleOp gives the space name the title (its name where empty), for
// user, who manages it.
func (sps *Spaces) SpaceTitleOp(user access.Asker, name, title string) error {
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return err
	}
	return sps.SetSpaceTitle(user.Name, name, title, func(was people.Space) error { return sps.spaceToEdit(user, was) })
}

// OwnsSpace: user is one of the owners of the made space name (OwnedBy),
// asked as a write is (UnderBoth), and it isn't ended: who marks it listed. An admin outside it doesn't.
func (sps *Spaces) OwnsSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	if !ok || !there || sp.Ended || name == place.MainSpaceFile {
		return false
	}
	return sps.UnderBoth(user, func(u access.Asker) bool {
		list, _ := sps.SettingsUnder(u).MembersIn(p)
		return !list.Closed() && sps.OwnedBy(p, u)
	})
}

// ListingOn: the wiki shows listed spaces to who isn't in them
// (listed-spaces), under the settings in effect.
func (sps *Spaces) ListingOn() bool {
	s := sps.Settings()
	return s != nil && s.ListedSpaces
}

// SpaceListedOp marks the space name listed, or not, for user, one of its
// owners (OwnsSpace), while the wiki lists spaces (ListingOn). To anyone
// else it is refused as managing it is (spaceToManage), and to an admin
// outside it as for owners only.
func (sps *Spaces) SpaceListedOp(user access.Asker, name string, listed bool) error {
	if err := sps.listedRefused(user, name); err != nil {
		return err
	}
	return sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if err := cmp.Or(sps.spaceToEdit(user, was), sps.listedRefused(user, name)); err != nil {
			return err
		}
		if !sps.inAsRead(user, was).Owns() { // an admin
			return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceListedOwners, was.Title)
		}
		if listed {
			f.Set("", "listed", "yes")
		} else {
			f.Unset("", "listed")
		}
		line.Listed = &listed
		return nil
	})
}

// listedRefused: why user doesn't mark the space name listed, or not
// (SpaceListedOp); nil where they do.
func (sps *Spaces) listedRefused(user access.Asker, name string) error {
	sp, _, err := sps.spaceToManage(user, name)
	switch {
	case err != nil:
		return err
	case name == place.MainSpaceFile:
		return refusal.Refuse(msgSpaceListedMain)
	case !sps.OwnsSpace(user, name):
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceListedOwners, sp.Title)
	case !sps.ListingOn():
		return refusal.Refuse(msgSpaceListingOff)
	}
	return nil
}

// SpaceArchiveOp archives the space name (archived) or brings it back,
// for user, who manages it (ManagesSpace): its file's archived, which its
// member list turns into what its people may do (ListOf), its roles kept
// as they are for Unarchive to give back. Not the main space, which a
// whole wiki writes in (and a personal space has no file to say it).
// One ended meanwhile is no space to change, as for its list.
func (sps *Spaces) SpaceArchiveOp(user access.Asker, name string, archived bool) error {
	sp, _, err := sps.spaceToManage(user, name)
	if err != nil {
		return err
	}
	if name == place.MainSpaceFile {
		return refusal.Refuse(msgSpaceMainStays, sp.Title)
	}
	return sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		if err := sps.spaceToEdit(user, was); err != nil {
			return err
		}
		if archived {
			f.Set("", "archived", "yes")
		} else {
			f.Unset("", "archived")
		}
		line.Archived = &archived
		return nil
	})
}

// editSpaceMembers changes the member list of the space name as change
// says, onto the list its file has under the file's lock (so a change made
// meanwhile isn't lost), by by: change returns the new list, or why not,
// and then nothing is written. An ended space's list stays as it stood
// (ended or gone meanwhile: refused as no space to change, thereAndOpen).
// An emptied file is mended by a list that takes someone in, and by no
// other, unless it may be a deleted space's (mendedByList).
func (sps *Spaces) editSpaceMembers(by, name string, change func(was people.Space) ([]people.SpaceEntry, error)) error {
	return sps.ChangeSpaceFile(by, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		listed := sps.mendedByList(was)
		if err := sps.thereAndOpen(listed); err != nil {
			return err
		}
		entries, err := change(listed)
		if err == nil && len(entries) == 0 {
			err = sps.thereAndOpen(was)
		}
		if err != nil {
			return err
		}
		if !keepsOwner(entries) && keepsOwner(was.Entries) {
			return refusal.Refuse(msgSpaceKeepsOwner)
		}
		words, err := access.MemberWords(entries)
		if err != nil {
			return err
		}
		f.Set("", "members", strings.Join(words, ", "))
		line.Diff(was, entries)
		return nil
	})
}

// mendedByList: the space was, as its file is read under its lock, for a
// change of its list: an emptied file no longer Broken, as the list mends
// it. Left Broken, for thereAndOpen to refuse, where the file may have been a
// deleted space's (MayBeErased): the space has no folder (SpaceFolderThere:
// one without a page yet is one), or it can't be told.
func (sps *Spaces) mendedByList(was people.Space) people.Space {
	if was.MayBeErased {
		there, err := sps.SpaceFolderThere(was.Name)
		if err != nil {
			oplog.Logf("the list of the space %s isn't changed, as its file is empty and its folder can't be told: %v", was.Name, err)
			was.Broken = msgSpaceEmptiedFolderUnread.With(place.SpaceFolder(was.Name)).String()
			return was
		}
		if !there {
			return was
		}
	}
	was.Broken, was.MayBeErased = "", false
	return was
}

// LeaveSpaceOp takes user's own entry out of the space name's list, for
// themselves: whoever the list names by their name, unless theirs is the
// last entry that owns (in a list that has none any more, anyone's goes).
// Who is in it only through a group, everyone or admins leaves by leaving
// that. To anyone not in it there is no such space.
func (sps *Spaces) LeaveSpaceOp(user access.Asker, name string) error {
	p, ok := managedPlace(name)
	_, there := sps.spaceOf(name)
	if !ok || !there || !sps.Sees(p, user) || sps.Settings().Users[user.Name] == nil {
		return refusal.ErrNotFound
	}
	if err := sps.CapRefused(user, p); err != nil {
		return err
	}
	return sps.editSpaceMembers(user.Name, name, func(was people.Space) ([]people.SpaceEntry, error) {
		i := slices.IndexFunc(was.Entries, func(e people.SpaceEntry) bool { return e.Who == user.Name })
		if i < 0 {
			return nil, refusal.Refuse(msgSpaceLeaveNotNamed, was.Title)
		}
		rest := slices.Delete(slices.Clone(was.Entries), i, i+1)
		if was.Entries[i].Role == people.SpaceOwns && !keepsOwner(rest) {
			return nil, refusal.Refuse(msgSpaceLeaveLast, was.Title)
		}
		return rest, nil
	})
}

// MakeSpaceOnHost makes the space nameText for zonewiki space add, by the
// host: with the entries, one of which owns (a space keeps an owner), each
// naming a user or group there is; refused for a name no space can have,
// or one that is taken (SpaceNameTaken), and while the spaces' files can't
// be listed (spaceFilesAwayOnHost). With folderExists the space is
// made on its folder, which lies there without a space's file
// (FoldersNoSpace): what is in it, and its history, become the members';
// refused where there is no such folder or the name is taken otherwise
// (FolderFreeToTake). Without it, such a folder takes the name as any
// does (the command then says how to ask).
func (sps *Spaces) MakeSpaceOnHost(nameText string, entries []people.SpaceEntry, folderExists bool) (string, error) {
	name, err := newSpaceNameOf(nameText)
	if err != nil {
		return "", err
	}
	if err := CheckSpaceEntries(sps.Settings(), entries); err != nil {
		return "", err
	}
	if !keepsOwner(entries) {
		return "", refusal.Refuse(msgSpaceKeepsOwner)
	}
	if err := sps.spaceFilesAwayOnHost(); err != nil {
		return "", err
	}
	switch {
	case folderExists && sps.folderHoldsOthersGit(name):
		return "", refusal.Refuse(msgSpaceFolderHoldsGit, place.SpaceFolder(name), name)
	case folderExists && !sps.spaceFolderHolds(name):
		return "", refusal.Refuse(msgSpaceNoFolderToTake, place.SpaceFolder(name))
	case folderExists && !sps.FolderFreeToTake(name):
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	case !folderExists && sps.SpaceNameTaken(name):
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return name, sps.writeNewSpace("", name, "", entries, nil)
}

// spaceFolderHolds: the space's folder (SpaceFolder: <name>/) lies there as a folder, as
// the store tells: holding something (FolderUse), or empty where a disk
// keeps one, which takes the name (FolderLies, the store's Taken) and so
// is one to take (docs/spec/users.md). Taken folds case, so an empty one
// counts only where nothing the store lists lies at another case of its
// path (spacePathOtherCase). One it couldn't see all of is none to take.
// Where git keeps a store per space (the stores apart: no store "",
// which holds a wiki kept whole, SQLite's) none
// (TakesFolders).
func (sps *Spaces) spaceFolderHolds(name string) bool {
	if !sps.TakesFolders() {
		return false
	}
	rel := place.SpaceFolder(name)
	held, notFolder, err := sps.FolderUse(rel)
	if err != nil || notFolder {
		return false
	}
	return held || sps.FolderLies(rel) && !sps.spacePathOtherCase(rel)
}

// TakesFolders: zonewiki space add --existing-folder can make a space on
// a folder no space's file is of here: where one store keeps the wiki
// whole (KeptWhole), never where git's stores just can't be told. Where
// git keeps a store per space such a folder is one no store keeps, and a
// space made on it would get no repository there, so a store that can't
// be opened; who says what to do with it (the start, Spaces)
// names space adopt there.
func (sps *Spaces) TakesFolders() bool { return sps.KeptWhole() }

// spacePathOtherCase: a folder holding something, or a file, lies at a
// part of the path rel in another case (Barn for barn), as
// the store lists them; a listing that fails is one.
func (sps *Spaces) spacePathOtherCase(rel string) bool {
	ctx, parent := context.Background(), ""
	for _, part := range strings.Split(rel, "/") {
		at := strings.TrimPrefix(parent+"/"+part, "/")
		names, err := sps.PageStore().Folders(ctx, parent)
		if err == nil {
			err = sps.FileStore().Entries(ctx, storage.In(parent), func(e storage.Entry) bool {
				names = append(names, e.Rel)
				return true
			})
		}
		if err != nil || slices.ContainsFunc(names, func(n string) bool { return n != at && strings.EqualFold(n, at) }) {
			return true
		}
		parent = at
	}
	return false
}

// FolderFreeToTake: the space's folder (SpaceFolder: <name>/) lies there, exactly so, and
// nothing but it and its history takes the name (nameFreeButFolder).
func (sps *Spaces) FolderFreeToTake(name string) bool {
	return sps.spaceFolderHolds(name) && sps.nameFreeButFolder(name) == nil
}

// nameFreeButFolder: why something besides its folder and the folder's
// history takes the space name (SpaceNameTaken), nil where nothing does:
// what is under the name already (nameUnused), a space's deletion left open
// or a line on .zone/repos (keyHeld).
func (sps *Spaces) nameFreeButFolder(name string) error {
	if err := sps.nameUnused(name); err != nil {
		return err
	}
	return sps.keyHeld(name)
}

// nameUnused: why the space name is in use: a space's file (an ended one's
// too), a connection's limit or a watch that names it; nil where none does.
// Each is read from the spaces' files and the wiki's state files, none from
// the stores, so it holds for a key that has no store (check F4:
// AdoptSpaceChecks).
func (sps *Spaces) nameUnused(name string) error {
	if _, ok := sps.Space(name); ok {
		return fmt.Errorf("the space %s is there (or was, ended): its file names its members", name)
	}
	if there, err := sps.SpaceFileThere(name); there { // not taken up yet, or can't be looked at
		return fmt.Errorf("the space %s has a file (%s), or it can't be looked at (%v)", name, people.SpaceFileName(name), err)
	}
	if sps.grantsName(name) {
		return fmt.Errorf("a connection's limit names the space %s, or the connections can't be read: it would reach the new space", name)
	}
	if sps.watchesName(name) {
		return fmt.Errorf("a watch names a page of %s, or a watch can't be read: it would tell the space's news to its user", name)
	}
	return nil
}

// SpaceMembersOnHost changes the member list of the space name (main: the
// main space) for zonewiki space members, by the host, onto the list its
// file has: each entry of add added or given its role, each name of
// remove taken out. The rules are the page's: entries that name someone,
// writes or owns, and a list that had an owner keeps one.
func (sps *Spaces) SpaceMembersOnHost(name string, add []people.SpaceEntry, remove []string) error {
	if sp, ok := sps.spaceOf(name); !ok || sp.Ended {
		return refusal.ErrNotFound
	}
	if err := CheckSpaceEntries(sps.Settings(), add); err != nil {
		return err
	}
	return sps.editSpaceMembers("", name, func(was people.Space) ([]people.SpaceEntry, error) {
		if err := sps.namedInFile("", add); err != nil { // add alone: an entry left over naming no one is in no one's way
			return nil, err
		}
		out := slices.DeleteFunc(slices.Clone(was.Entries), func(e people.SpaceEntry) bool {
			return slices.Contains(remove, e.Who) || slices.ContainsFunc(add, func(a people.SpaceEntry) bool { return a.Who == e.Who })
		})
		return append(out, add...), nil
	})
}

// SpaceTitleOnHost gives the space name (main: the main space) the title,
// for zonewiki space title, by the host; one gone or ended meanwhile is no
// space to change (thereAndOpen).
func (sps *Spaces) SpaceTitleOnHost(name, title string) error {
	if sp, ok := sps.spaceOf(name); !ok || sp.Ended {
		return refusal.ErrNotFound
	}
	return sps.SetSpaceTitle("", name, title, sps.thereAndOpen)
}

// SpaceOnHost: the space name's file as read (main: the main space's),
// for the commands on the host.
func (sps *Spaces) SpaceOnHost(name string) (people.Space, bool) { return sps.spaceOf(name) }

// SpacePeople: the users the space name takes in (main: the main space),
// A–Z, for the commands on the host.
func (sps *Spaces) SpacePeople(name string) []string {
	p, ok := managedPlace(name)
	if !ok {
		return nil
	}
	return sps.PlaceSeers(p)
}
