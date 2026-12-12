// Making, managing, leaving and ending a space (docs/spec/users.md, Making
// and managing a space): the operations the Spaces page (/spaces, spacesweb.go) and the
// command zonewiki space ask, each with the place it changes. Whoever may
// write makes a space and owns it; its owners, and an admin who isn't in
// it, change its member list and title and end it; its owners alone mark
// it listed (SpaceListedOp); whoever its list names leaves it. Every one of these is a write, so a viewer who owns, or a
// connection that only reads, changes nothing. A space keeps an owner: no
// change leaves its list without an entry that owns. A change that takes
// the space from anyone, or shows it to anyone new, is asked first
// (AskError), and so is an end.
//
// A space's name is its folder and the path its history is read under, so
// it is taken for good (SpaceNameTaken): an ended space keeps its file,
// with ended = yes, its list as it stood, closed (ListOf): its members read
// its history and nobody changes anything in it, until an owner of it or
// an admin restores it (RestoreSpaceOp). The file is written first and
// the folder after, so a stop in between leaves a space without pages,
// never pages without their space. To anyone who isn't in a space and
// isn't an admin it is not there: every refusal about one reads as for a
// space that isn't.
//
// The file itself, its lookups and the log are access/spacefile.go's; who an
// entry takes in access/membership.go's; what is done to the folder when a space
// ends spacefolders.go's and access/placefolders.go's.

package spaces

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/content"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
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
		return content.MsgPeopleCount.With(len(names))
	}
	return tasksyntax.NameList(strings.Join(names, ", "))
}

// managedPlace: the place of the space name as managing it asks: the main
// space's for main (the wiki outside spaces/), a made space's for a name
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
func SpaceNameOf(text string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(text))
	if !place.SpaceName(name) {
		return "", refusal.Refuse(msgSpaceName, strings.TrimSpace(text), people.MsgGroupNameRule.With())
	}
	return name, nil
}

// SpaceNameTaken: no new space may have the name, for good: a space has it
// or had it (its file, which an end keeps), a folder lies under it in
// spaces/, or git's history holds anything under spaces/<name>/. What the
// history holds there is read by who is in the space of that name
// (HistoryPlaceOf), so a new space on such a name would be shown a
// stranger's past. Folders are
// judged in any case, as PlaceOf and HistoryPlaceOf read a path. A user's
// or a group's name is no space's, so neither takes it.
func (sps *Spaces) SpaceNameTaken(name string) bool {
	if _, ok := sps.Space(name); ok {
		return true
	}
	if _, err := os.Lstat(sps.StatePath(people.SpaceFilesDir, name)); !errors.Is(err, os.ErrNotExist) {
		return true // a file the settings in effect haven't taken up yet, or one that can't be looked at
	}
	return sps.FolderLies(place.SpaceFolder(name)) || sps.FolderHasHistory(place.SpaceFolder(name)) ||
		sps.grantsName(name) || sps.watchesName(name)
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
// name would tell a stranger's news. Read from disk, every file; one that
// can't be read names every name.
func (sps *Spaces) watchesName(name string) bool {
	folder, list := place.SpaceFolder(name), taskmodel.SpaceOwner(name).String()+"#"
	inside := func(key string) bool {
		key = strings.Trim(key, "/")
		return len(key) >= len(folder) && strings.EqualFold(key[:len(folder)], folder) && (len(key) == len(folder) || key[len(folder)] == '/')
	}
	entries, err := os.ReadDir(sps.WatchDir())
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(sps.WatchDir(), e.Name()))
		var w content.Watched
		if err != nil || json.Unmarshal(raw, &w) != nil {
			return true
		}
		keys := append(append(tasksyntax.SortedKeys(w.Watch), tasksyntax.SortedKeys(w.Seen)...), tasksyntax.SortedKeys(w.Mentions)...)
		if slices.ContainsFunc(keys, inside) || slices.ContainsFunc(tasksyntax.SortedKeys(w.Lists), func(k string) bool { return strings.HasPrefix(k, list) }) {
			return true
		}
	}
	return false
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

// ParseSpaceEntries: the entries text writes, commas or spaces between
// them ("@family, bob:owns"; writes where no role is said), checked
// (CheckSpaceEntries) against the settings s.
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
// visitor, and nobody in a wiki not named yet. The same as for a group.
func (sps *Spaces) MayMakeSpace(user access.Asker) bool {
	return sps.MayMakeGroup(sps.LatestSettings(), user)
}

// MakeSpaceOp makes the space nameText for user, who owns it: its file,
// with the title (its name where empty) and the entries besides theirs
// (user's own, if named, made to own). Refused for who may not write, for
// a name no space can have (SpaceNameOf) and one taken (SpaceNameTaken:
// "taken" is all that is said), and for entries that can't be a list.
// The file is all: the folder and its home come after, at the first visit
// of someone in the space who writes (SpaceHomeText), since a change of a
// space's file is taken up between requests. Returns the name.
func (sps *Spaces) MakeSpaceOp(user access.Asker, nameText, title string, entries []people.SpaceEntry) (string, error) {
	if !sps.MayMakeSpace(user) {
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := SpaceNameOf(nameText)
	if err != nil {
		return "", err
	}
	title = strings.TrimSpace(title)
	if people.SpaceTitleBad(title) {
		return "", refusal.Refuse(msgSpaceTitleBad)
	}
	entries = withOwner(entries, user.Name)
	if err := CheckSpaceEntries(sps.LatestSettings(), entries); err != nil {
		return "", err
	}
	// Taken whoever asks: an ended space's members, whom its place refuses
	// every write, are told "taken" too. No one is in a space not made
	// yet, so its place is asked nothing: who makes it owns it.
	if sps.SpaceNameTaken(name) {
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return name, sps.writeNewSpace(user.Name, name, title, entries)
}

// writeNewSpace writes the file of the new space name, by by: its title
// (unless it is the name) and its entries. Refused as taken when, under
// the file's lock, a file is found there after all (made meanwhile, or
// one that can't be read).
func (sps *Spaces) writeNewSpace(by, name, title string, entries []people.SpaceEntry) error {
	words, err := access.MemberWords(entries)
	if err != nil {
		return err
	}
	taken := false
	err = sps.ChangeSpaceFile(by, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
		if strings.TrimSpace(f.Text()) != "" {
			taken = true
			return
		}
		f.Set("", "members", strings.Join(words, ", "))
		if title != "" && title != name {
			f.Set("", "title", title)
			line.Title = &title
		}
		line.Diff(was, entries)
	})
	if _, broken := refusal.RefusalOf(err); broken || taken {
		return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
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
// yet; one there is left as it is (EnsureHomeOp). The caller holds PagesMu,
// as for every page write, so two first visits make it once. Who may not
// write there is refused as for any page.
func (sps *Spaces) MakeGroupHomeOp(user access.Asker, group string) error {
	slug := access.GroupHomeSlug(group)
	file := ""
	if sps.CanWrite(user, slug) {
		file = sps.SafePath(slug)
	}
	if file == "" {
		return sps.RefuseNotWritable(user, slug, access.MsgNoPage.With(slug))
	}
	return sps.EnsureHomeOp(user, slug, sps.SpaceHomeText(group))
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
// list stays as it stood until it is restored (RestoreSpaceOp), and one
// a change waiting ends is managed by no one from then on (UnderBoth).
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
// changes nothing, the refusal says so: of an ended space, to its members
// and an admin whose connection reaches it (AdminAt), that it has ended.
func (sps *Spaces) spaceToManage(user access.Asker, name string) (people.Space, place.Place, error) {
	p, _ := managedPlace(name)
	if !sps.ManagesSpace(user, name) {
		sp, there := sps.spaceOf(name)
		switch s := sps.Settings(); {
		case !there || s.Users[user.Name] == nil:
		case sp.Ended && (sps.Sees(p, user) || sps.AdminAt(user, p)):
			return people.Space{}, place.Place{}, content.ErrOrElse(madePrivateRefused(sp), refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndedClosed, sp.Title))
		case sps.Sees(p, user):
			return people.Space{}, place.Place{}, refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceOwnersOnly, sp.Title)
		}
		return people.Space{}, place.Place{}, refusal.ErrNotFound
	}
	if err := sps.CapRefused(user, p); err != nil {
		return people.Space{}, place.Place{}, err
	}
	sp, _ := sps.spaceOf(name)
	return sp, p, nil
}

// guidePulledPages: how many pages of the main space's folder the wiki's
// guide pulls in (WikiGuidePulls), its own files at the top aside: the
// guide's, which every user reads however the main space is narrowed, as
// a line the guide holds already stays.
func (sps *Spaces) guidePulledPages() int {
	root, n := sps.WikiRoot(), 0
	for slug := range sps.WikiGuidePulls() {
		if !strings.Contains(slug, "/") && access.GuideAtTop(slug+".md") {
			continue
		}
		if pagefiles.Exists(filepath.Join(root, filepath.FromSlash(slug)+".md")) {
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
func (sps *Spaces) sightSaid(sp people.Space, lose, gain []string) (sight said, ok bool) {
	main := sp.Name == place.MainSpaceFile
	pulled := 0 // the main space's pages the wiki's guide pulls in, which stay read
	if main && len(lose) > 0 {
		pulled = sps.guidePulledPages()
	}
	switch {
	case len(lose) > 0 && main && len(gain) > 0 && pulled > 0:
		return msgMainTakesShowsGuide.With(peopleSaid(lose), sp.Title, pagesSaid(sps.spacePages(nil)[place.MainSpaceFile]), peopleSaid(gain), pulled), true
	case len(lose) > 0 && main && len(gain) > 0:
		return msgMainTakesShows.With(peopleSaid(lose), sp.Title, pagesSaid(sps.spacePages(nil)[place.MainSpaceFile]), peopleSaid(gain)), true
	case len(lose) > 0 && main && pulled > 0:
		return msgMainTakesFromGuide.With(peopleSaid(lose), sp.Title, pagesSaid(sps.spacePages(nil)[place.MainSpaceFile]), pulled), true
	case len(lose) > 0 && main:
		return msgMainTakesFrom.With(peopleSaid(lose), sp.Title, pagesSaid(sps.spacePages(nil)[place.MainSpaceFile])), true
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
// user, who manages it. A space keeps an owner: a list without an entry
// that owns is refused. A change that takes the space from anyone, or
// shows it to anyone new, is asked first (AskError) unless confirmed is the
// Digest of the question it returns (membersAsked), asked from the list it
// has now: a yes to
// one list is none to another, nor to the same list once another owner
// has changed it meanwhile, nor once the people it named have changed.
// The question is asked, and its yes checked, on the list in the space's
// file under its lock, the lock the write is made under: another owner's
// change written meanwhile, taken up yet or not, is never undone unasked.
// It holds at the people's next request.
func (sps *Spaces) SpaceMembersOp(user access.Asker, name string, entries []people.SpaceEntry, confirmed string) error {
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return err
	}
	if err := CheckSpaceEntries(sps.Settings(), entries); err != nil {
		return err
	}
	if !keepsOwner(entries) {
		return refusal.Refuse(msgSpaceKeepsOwner)
	}
	return sps.editSpaceMembers(user.Name, name, func(was people.Space) ([]people.SpaceEntry, error) {
		if asked := sps.membersAsked(was, entries); asked != nil && confirmed != asked.Digest() {
			return nil, asked
		}
		return entries, nil
	})
}

// membersAsked: the question of changing the space was's member list to
// now (membersAsk), nil where it asks nothing, with what its yes is to
// besides its words: the space's name, both lists and the people the
// question named, so a yes to one change is none to another, nor to the
// same change of another space, nor to the same list from another one (a
// change by another owner in between, which the question didn't say), nor
// to other people (a group it names changed).
func (sps *Spaces) membersAsked(was people.Space, now []people.SpaceEntry) *content.AskError {
	ask, facts := sps.membersAsk(was, now)
	if ask == nil {
		return nil
	}
	return &content.AskError{Said: *ask, Facts: fmt.Sprintf("members of %q\nwas %q\nnow %q\n", was.Name, SpaceEntriesText(was.Entries), SpaceEntriesText(now)) + facts}
}

// SpaceTitleOp gives the space name the title (its name where empty), for
// user, who manages it.
func (sps *Spaces) SpaceTitleOp(user access.Asker, name, title string) error {
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return err
	}
	return sps.SetSpaceTitle(user.Name, name, title)
}

// OwnsSpace: user is one of the owners of the made space name (OwnedBy),
// under the settings in effect and a change waiting too (UnderBoth), and
// it isn't ended: who marks it listed. An admin outside it doesn't.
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
// (listed-spaces), under the settings in effect and the newest: an
// admin's off holds at once.
func (sps *Spaces) ListingOn() bool {
	now, latest := sps.Settings(), sps.LatestSettings()
	return now != nil && latest != nil && now.ListedSpaces && latest.ListedSpaces
}

// SpaceListedOp marks the space name listed, or not, for user, one of its
// owners (OwnsSpace), while the wiki lists spaces (ListingOn). To anyone
// else it is refused as managing it is (spaceToManage), and to an admin
// outside it as for owners only.
func (sps *Spaces) SpaceListedOp(user access.Asker, name string, listed bool) error {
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
	var refused error
	err = sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
		if _, there := f.Top["members"]; was.Ended || !there { // ended, or gone, meanwhile
			refused = refusal.ErrNotFound
			return
		}
		if listed {
			f.Set("", "listed", "yes")
		} else {
			f.Unset("", "listed")
		}
		line.Listed = &listed
	})
	return content.ErrOrElse(refused, err)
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
	var refused error
	err = sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
		if was.Ended {
			refused = refusal.ErrNotFound
			return
		}
		if archived {
			f.Set("", "archived", "yes")
		} else {
			f.Unset("", "archived")
		}
		line.Archived = &archived
	})
	return content.ErrOrElse(refused, err)
}

// editSpaceMembers changes the member list of the space name as change
// says, onto the list its file has under the file's lock (so a change made
// meanwhile isn't lost), by by: change returns the new list, or why not,
// and then nothing is written. An ended space's list stays as it stood
// (ended meanwhile: refused as no space to change).
func (sps *Spaces) editSpaceMembers(by, name string, change func(was people.Space) ([]people.SpaceEntry, error)) error {
	var refused error
	err := sps.ChangeSpaceFile(by, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
		if was.Ended {
			refused = refusal.ErrNotFound
			return
		}
		entries, err := change(was)
		if err == nil && !keepsOwner(entries) && keepsOwner(was.Entries) {
			err = refusal.Refuse(msgSpaceKeepsOwner)
		}
		var words []string
		if err == nil {
			words, err = access.MemberWords(entries)
		}
		if refused = err; err != nil {
			return
		}
		f.Set("", "members", strings.Join(words, ", "))
		line.Diff(was, entries)
	})
	return content.ErrOrElse(refused, err)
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

// The answers to what becomes of an ended space's pages.
const (
	SpacePagesDelete = "delete"
	SpacePagesMove   = "move"
)

// spaceEnd: an end of a space as it was asked for: what becomes of its
// pages (paths, the files of its pages), and where they go when they move
// (folder, in the place to, called toTitle).
type spaceEnd struct {
	name, from string
	paths      []string
	holds      bool
	others     []string // what else its folder holds (FolderHolds)
	pages      string
	to         place.Place
	toTitle    string
	folder     string
	space      people.Space
	place      place.Place
	// alone: the asker is the one person in it, and makePrivate: Make
	// private is offered to them (endAlone, not in sharing mode): what the
	// question adds says so.
	alone, makePrivate bool
	// held: what its task folder holds, its lists closing with it; named
	// to who is in it, counted to an admin who isn't (namesLists).
	held       access.OwnerHeld
	namesLists bool
	// files: its uploads stay closed with it (UploadsKept), which its
	// question says.
	files bool
}

// EndSpaceOp ends the space name for user, who manages it (not the main
// space): its pages are deleted (pages "delete": they stay in git) or moved
// to the folder folderText (which must be said) of the space to, one
// user writes in (pages "move"; the main space is main), with the links
// on that space's pages re-pointed and the files they show (on the pages
// of every other space a link to them keeps the old name), in a commit
// that says nothing of the space they came from nor of the folder; a
// space with nothing in it needs neither. An admin who isn't in it ends it
// only by deleting its pages. Its task lists and its tasks in no list
// close with it: their files stay in its folder's _tasks/, which no
// delete or move takes, nobody
// sees them while it is ended (SeesTasksAt), and Restore brings them back
// as they were; a task folder that can't be read refuses the end, naming
// the file. Asked first (AskError), an end of a space with nothing in
// it too, unless confirmed is the yes to that question (endAsked: of the
// space, the pages, the lists and the people it named too). Then its name leaves every connection's limit, and
// its file is kept with ended = yes: the name stays taken, and the space
// is closed, read by its members as its list stands. Returns the folder its pages are in now ("" when none moved).
// sharing: the browser is in sharing mode, where the question to one alone
// in the space names no Make private, which isn't offered there.
// The caller holds PagesMu; the space's file is locked from the plan,
// whose lists and tasks are counted under the task lock, to ended
// written, so the yes is checked against what closes as counted; the
// task lock isn't held on to ended (spaceTasks).
func (sps *Spaces) EndSpaceOp(user access.Asker, name, pages, to, folderText, confirmed string, sharing bool) (string, error) {
	if _, _, err := sps.spaceToManage(user, name); err != nil {
		return "", err // no lock taken for a space that isn't there to manage
	}
	path, unlock, err := sps.LockSpaceFile(name)
	if err != nil {
		return "", err
	}
	defer sps.TakeSpacesNow() // once the lock is let go
	defer unlock()
	end, err := sps.planSpaceEnd(user, name, pages, to, folderText)
	if err != nil {
		return "", err
	}
	end.makePrivate = end.makePrivate && !sharing // sharing mode offers none
	if asked := sps.endAsked(end, to); confirmed != asked.Digest() {
		return "", asked
	}
	return sps.endSpace(user, end, func(edit people.SpaceEdit) error { return sps.EditHeldSpaceFile(path, user.Name, name, edit) })
}

// endSpace makes the end of the space end.name said yes to (EndSpaceOp):
// its pages deleted or moved, its name out of every connection's limit,
// then ended written to its file by markEnded (from edit).
func (sps *Spaces) endSpace(user access.Asker, end spaceEnd, markEnded func(edit people.SpaceEdit) error) (string, error) {
	name := end.name
	var err, uncommitted error
	switch end.pages {
	case SpacePagesDelete:
		uncommitted, err = sps.deletePlaceFolder(user, end.from, end.paths, commitwords.SpacePagesDeleted.Say(name), true)
	case SpacePagesMove:
		uncommitted, err = sps.moveFolderInto(user, end.from, end.folder, end.paths, commitwords.SpacePagesMovedIn.Say(),
			commitwords.SpaceLeftRemoved.Say(name), "removing the space "+name)
	}
	if err != nil {
		return "", err
	}
	// Its name leaves every connection's limit before the space is ended:
	// a connection given only this space then reaches no space, never all.
	if err := sps.RegroupGrants([]string{name}, ""); err != nil {
		return end.folder, pagefiles.WriteFailed("The space isn't ended: the connections given only some spaces can't be changed", err)
	}
	if err := markEnded(func(f *settingsfile.File, _ people.Space, line *people.SpaceLogLine) {
		f.Set("", "ended", "yes")
		line.Ended = true
	}); err != nil {
		return end.folder, err
	}
	if end.pages != SpacePagesMove {
		return "", uncommitted
	}
	return end.folder, uncommitted
}

// EndSpaceChoice: what a yes to an end is a yes to, as its form sends it
// back (confirmed): what becomes of the pages, where they go, and for a
// space with nothing in it (pages "") that it holds nothing: a yes to one
// is none to another, and never the empty text a form without a yes sends.
func EndSpaceChoice(pages, to, folder string) string {
	switch pages {
	case "":
		return "empty"
	case SpacePagesMove:
		return pages + " " + to + " " + folder
	}
	return pages
}

// endAsked: the end's question (endAsk), with what its yes is to besides
// its words: as its facts the space's name, the choice (EndSpaceChoice), the pages it
// deletes or moves and the people its question is of (who loses them, or
// who sees them where they go), as its Digest: a yes to it is none to
// another space of the same title, and holds no longer once another page
// is there or another person would read them.
func (sps *Spaces) endAsked(end spaceEnd, to string) *content.AskError {
	who := end.place
	if end.pages == SpacePagesMove {
		who = end.to
	}
	return &content.AskError{Said: sps.endAsk(end), Facts: fmt.Sprintf("end %q\nchoice %q\npaths %q\nseers %q",
		end.name, EndSpaceChoice(end.pages, to, end.folder), end.paths, sps.PlaceSeers(who))}
}

// planSpaceEnd: the end of the space name as user asked for it, checked:
// they manage it, it is no main space, what its task folder holds is
// known (spaceTasks), and its pages go where they may; pages to delete
// are all listed (folderListed), else none is: the question would count
// what the listing could read and the delete go past the rest, an edit
// not yet committed among them; and pages deleted or moved leave nothing
// else in the folder that git doesn't keep (endUnkeptRefused), which
// either loses with the folder.
func (sps *Spaces) planSpaceEnd(user access.Asker, name, pages, to, folderText string) (spaceEnd, error) {
	sp, p, err := sps.spaceToManage(user, name)
	if err != nil {
		return spaceEnd{}, err
	}
	if name == place.MainSpaceFile {
		return spaceEnd{}, refusal.Refuse(msgSpaceMainEnds)
	}
	held, err := sps.spaceTasks(sp, sps.Sees(p, user))
	if err != nil {
		return spaceEnd{}, err
	}
	end := spaceEnd{name: name, from: p.Folder(), space: sp, place: p, held: held, namesLists: sps.Sees(p, user)}
	end.alone, end.makePrivate = sps.endAlone(user, name, p)
	end.paths, end.holds, end.others = sps.FolderHolds(end.from)
	end.files = sps.UploadsKept(end.from)
	switch {
	case !end.holds:
		end.pages = ""
	case pages == SpacePagesDelete:
		end.pages = pages
		if !sps.folderListed(end.from, func(string) {}) {
			return spaceEnd{}, refusal.Refuse(content.MsgFolderDeleteUnread, end.from)
		}
		if err := sps.endUnkeptRefused(user, end.from, end.others); err != nil {
			return spaceEnd{}, err
		}
	case pages == SpacePagesMove:
		end.pages = pages
		if err := sps.endUnkeptRefused(user, end.from, end.others); err != nil {
			return spaceEnd{}, err
		}
		return end, sps.endTarget(user, &end, to, folderText)
	default:
		return spaceEnd{}, refusal.Refuse(msgSpaceEndHow)
	}
	return end, nil
}

// endUnkeptRefused: the refusal of an end of a space, or Make private,
// whose delete or move of its pages would lose what else its folder holds
// (others: FolderHolds), which their questions don't count, the folder
// being removed after them (RemovePlaceFolder): nil where git keeps each
// as it is (unkeptFiles). Asked before anything moves; the files go to
// the log only, and who is told to move them is user if an admin, else an
// admin (the words only: no one gets to do more).
func (sps *Spaces) endUnkeptRefused(user access.Asker, folder string, others []string) error {
	switch {
	case !sps.unkeptLogged(folder, sps.unkeptFiles(folder, others), true):
		return nil
	case sps.AdminWrites(user):
		return refusal.Refuse(msgSpaceEndUnkeptAdmin, folder)
	}
	return refusal.Refuse(msgSpaceEndUnkept, folder)
}

// makePrivateUnkept: endUnkeptRefused for Make private of mk, whose end
// deletes the space's uploads too (UploadFiles), unasked, so git must
// keep them as well; moved: its pages are in Private already (the end's
// recheck), said as a conflict that Make private again finishes, never
// that nothing was changed. The files are logged where mk.logs.
func (sps *Spaces) makePrivateUnkept(user access.Asker, mk makePrivate, others []string, moved bool) error {
	files := sps.unkeptFiles(mk.from, append(others, sps.UploadFiles(mk.from)...))
	admin := sps.AdminWrites(user)
	switch {
	case !sps.unkeptLogged(mk.from, files, mk.logs):
		return nil
	case !moved && admin:
		return refusal.Refuse(msgSpaceEndUnkeptAdmin, mk.from)
	case !moved:
		return refusal.Refuse(msgSpaceEndUnkept, mk.from)
	case admin:
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateUnkeptAdmin, mk.to, mk.from)
	}
	return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateUnkept, mk.to, mk.from)
}

// unkeptLogged: files of folder aren't kept by git (unkeptFiles), named
// in the log where logs (once a refusal).
func (sps *Spaces) unkeptLogged(folder string, files []string, logs bool) bool {
	if len(files) > 0 && logs {
		oplog.Logf("ending: %s/ holds what isn't its pages and git doesn't keep as it is: %q", folder, files)
	}
	return len(files) > 0
}

// unkeptFiles: those of the files others (by paths in the wiki) of the
// folder that git doesn't keep as it is (tracked, unchanged); all of them
// where git can't say, or there is none, why logged (never told: the
// answer names no path but the folder).
func (sps *Spaces) unkeptFiles(folder string, others []string) []string {
	if len(others) == 0 {
		return nil
	}
	tracked, err := sps.TrackedFiles(others)
	if err != nil {
		oplog.Logf("ending: git can't say which files of %s/ it keeps: %v", folder, err)
		return others
	}
	if all, ok := sps.AllCommitted(others...); !all || !ok {
		return others // not all committed as they are, or git can't say (off)
	}
	var files []string
	for _, rel := range others {
		if !tracked[rel] {
			files = append(files, rel)
		}
	}
	return files
}

// spaceTasks: what the task folder of the space sp holds (OwnerHolds),
// its lists and its tasks in no list, which close with it and come back
// with Restore as its lists do, read strictly under the task lock: a task
// file that can't be read refuses, naming the file to who names the
// space's lists (sees: in it), to anyone else (an admin outside it) only
// its task folder. The lock is let go after the count (an end's move of
// pages takes it again), so a task or list written before ended closes
// with the space uncounted, and Restore's question counts it (EndSpaceOp).
func (sps *Spaces) spaceTasks(sp people.Space, sees bool) (access.OwnerHeld, error) {
	owner := taskmodel.SpaceOwner(sp.Name)
	sps.TaskFiles.Lock()
	held, err := sps.OwnerHolds(owner)
	sps.TaskFiles.Unlock()
	var unread access.UnreadableTasks
	folder := path.Join(filepath.ToSlash(sps.TaskFiles.Folder(owner)), taskfiles.DirName) + "/"
	switch {
	case errors.As(err, &unread) && !sees && strings.HasPrefix(string(unread), folder):
		return held, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, sp.Title, folder)
	case errors.As(err, &unread):
		return held, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, sp.Title, string(unread))
	case err != nil:
		return held, err
	}
	return held, nil
}

// endTarget: where the pages of the ended space go, into end: the folder
// folderText of the space to, which user sees and writes in and which is
// another than the one ending; refused for an admin who isn't in the space
// ending, for a space user doesn't write in, said as for one that isn't
// there, and without a folder: none is made up from the space's name,
// which the people of the space they go to, who may never have been in
// it, would read; and where the uploads its pages show can't go along
// (UploadsRefused), before the end's question, as a move's checks refuse.
func (sps *Spaces) endTarget(user access.Asker, end *spaceEnd, to, folderText string) error {
	if !sps.Sees(end.place, user) {
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndOutside)
	}
	tp, ok := managedPlace(to)
	tsp, there := sps.spaceOf(to)
	if !ok || !there || tsp.Ended || to == end.name || !sps.Sees(tp, user) || !sps.Writes(tp, user) {
		return refusal.Refuse(msgSpaceEndNoTarget, to)
	}
	folder := strings.TrimSpace(strings.Trim(strings.ToLower(strings.TrimSpace(folderText)), "/"))
	if folder == "" {
		return refusal.Refuse(msgSpaceEndNoFolder)
	}
	if base := tp.Folder(); base != "" {
		folder = path.Join(base, folder)
	}
	if sps.PlaceOf(folder+"/page") != tp {
		return refusal.Refuse(msgSpaceEndNoTarget, to)
	}
	if err := sps.FolderMoveRefused(user, end.from, folder); err != nil {
		return err
	}
	moved, err := sps.folderMoves(end.from, folder)
	if err != nil {
		return err
	}
	if err := sps.UploadsRefused(moved); err != nil {
		return err
	}
	end.to, end.toTitle, end.folder = tp, tsp.Title, folder
	return nil
}

// endAsk: what an end asks first: what becomes of the pages, and who
// loses them (endQuestion); to one alone in the space, that its pages'
// past stays, and its files where it keeps some (endAlone).
func (sps *Spaces) endAsk(end spaceEnd) said {
	ask := sps.endQuestion(end)
	switch {
	case end.pages == "" && !end.files:
		return ask
	case end.makePrivate && end.files:
		return msgSpaceEndAloneFilesMakePrivate.With(ask)
	case end.alone && end.files:
		return msgSpaceEndAloneFiles.With(ask)
	case end.makePrivate:
		return msgSpaceEndAloneMakePrivate.With(ask)
	case end.alone:
		return msgSpaceEndAlone.With(ask)
	}
	return ask
}

// endQuestion: End's question without what endAsk adds for one alone in
// the space, which follows from the people it names.
func (sps *Spaces) endQuestion(end spaceEnd) said {
	var ask said
	switch {
	case end.pages == SpacePagesDelete:
		ask = msgSpaceEndDeleteAsk.With(end.space.Title, pagesSaid(len(end.paths)), peopleSaid(sps.PlaceSeers(end.place)))
	case end.pages == SpacePagesMove:
		ask = msgSpaceEndMoveAsk.With(end.space.Title, pagesSaid(len(end.paths)), end.folder, end.toTitle, sps.WhoSees(end.to))
	case end.files:
		ask = msgSpaceEndFilesAsk.With(end.space.Title)
	case end.held.Any():
		ask = msgSpaceEndNoPagesAsk.With(end.space.Title)
	default:
		return msgSpaceEndEmptyAsk.With(end.space.Title)
	}
	if end.files && end.pages != "" {
		ask = msgSpaceEndFilesStay.With(ask)
	}
	if !end.held.Any() {
		return ask
	}
	if end.held.OneLoose() {
		return msgSpaceEndTaskCloses.With(ask, listsSaid(end.held, end.namesLists))
	}
	return msgSpaceEndListsClose.With(ask, listsSaid(end.held, end.namesLists))
}

// listsSaid: the task lists held, named (names) or counted, and the
// tasks in no list counted, with their open tasks counted, as End's,
// Restore's and a private space's Remove's questions say them.
func listsSaid(held access.OwnerHeld, names bool) said {
	open := history.Counted(held.Open, "open task", "open tasks")
	loose := msgTasksInNoList.With(history.Counted(held.Loose, "task", "tasks"))
	switch {
	case len(held.Lists) == 0:
		return msgTasksInNoListOpen.With(loose, open)
	case held.Loose > 0 && !names:
		return msgTaskListsAndLooseCounted.With(history.Counted(len(held.Lists), "task list", "task lists"), loose, open)
	case held.Loose > 0:
		return msgTaskListsAndLooseNamed.With(hashNames(held.Lists), loose, open)
	case !names:
		return msgTaskListsCounted.With(history.Counted(len(held.Lists), "task list", "task lists"), open)
	}
	return msgTaskListsNamed.With(hashNames(held.Lists), open)
}

// endAlone: what End's question adds where user is the one person in the
// space name (at p): the space is kept, and an admin may restore it with
// members added, who would read its pages' past; Make private, named where
// it would ask (MakePrivateYes; not in sharing mode, EndSpaceOp),
// takes them along for good: whether
// user is alone in it, and whether Make private is offered to them.
func (sps *Spaces) endAlone(user access.Asker, name string, p place.Place) (alone, makePrivate bool) {
	if seers := sps.PlaceSeers(p); len(seers) != 1 || seers[0] != user.Name {
		return false, false
	}
	return true, sps.MakePrivateYes(user, name) != ""
}

// RestoresSpace: user brings back the ended space name: an owner of it as
// its list stands (RestoredBy: a group's people as they are now), or an
// admin, who manages every space without being in it; never who changes
// nothing (a viewer who owns it, a connection that only reads), and no one
// a space Make private ended (EndedPrivate).
func (sps *Spaces) RestoresSpace(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	sp, there := sps.spaceOf(name)
	return ok && there && sp.Ended && !sp.EndedPrivate && sps.MayRestore(user, p)
}

// madePrivateRefused: the refusal of restoring or changing the space sp
// where Make private ended it (EndedPrivate), nil where it didn't.
func madePrivateRefused(sp people.Space) error {
	if !sp.EndedPrivate {
		return nil
	}
	return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceEndedPrivate, sp.Title)
}

// RestoreSpaceOp brings back the ended space name for user, who restores
// it (RestoresSpace): ended goes from its file, which takes it up at once,
// and its members, as its list stood, see it listed and write in it again.
// It shows the space to people again, so it is asked first (AskError):
// who will see it, and that it brings back no page (its Deleted Pages
// restore them) and no connection's limit its end took its name out of;
// confirmed is the yes to that question (its Digest), checked under
// the file's lock. To who isn't in it and isn't an admin whose connection
// reaches it (AdminAt) there is no such space; a member who doesn't restore it is told why.
func (sps *Spaces) RestoreSpaceOp(user access.Asker, name, confirmed string) error {
	if !sps.RestoresSpace(user, name) {
		p, _ := managedPlace(name)
		sp, there := sps.spaceOf(name)
		switch {
		case there && sp.EndedPrivate && sps.Settings().Users[user.Name] != nil && (sps.Sees(p, user) || sps.AdminAt(user, p)):
			return madePrivateRefused(sp)
		case !there || !sp.Ended || sps.Settings().Users[user.Name] == nil || !sps.Sees(p, user):
			return refusal.ErrNotFound
		case sps.RestoredBy(p, user):
			return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
		}
		return refusal.RefuseAs(refusal.RefusedReadOnly, msgSpaceRestoreOwners, sp.Title)
	}
	var refused error
	err := sps.ChangeSpaceFile(user.Name, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
		if refused = sps.restoreRefused(user, was, confirmed); refused == nil && was.Ended {
			f.Unset("", "ended")
			line.Restored = true
		}
	})
	return content.ErrOrElse(refused, err)
}

// restoreRefused: why the restore of the space as its file has it (was),
// said yes to with confirmed, is refused or asked first (restoreAsk); nil
// where it goes ahead, or where it isn't ended (restored meanwhile:
// nothing to do).
func (sps *Spaces) restoreRefused(user access.Asker, was people.Space, confirmed string) error {
	if was.EndedPrivate {
		return madePrivateRefused(was)
	}
	if !was.Ended {
		return nil
	}
	ask, err := sps.restoreAsk(user, was)
	switch {
	case err != nil:
		return err
	case confirmed != ask.Digest():
		return ask
	}
	return nil
}

// restoreAsk: what restoring the ended space sp asks first, of user: whom
// it shows the space to again (its list's people, more than eight by
// their number) and its lists coming back as they were (spaceTasks: one
// that can't be read refuses, naming it), named to who is in it, counted
// to an admin who isn't, and its files where it keeps some (UploadsKept),
// with the space's name and the list as its facts: its Digest is the yes
// to it, so a yes is none to another space of the same title and holds
// no longer once the list, its people, its lists or its files are other.
// One that was archived comes back archived, and its
// question says so.
func (sps *Spaces) restoreAsk(user access.Asker, sp people.Space) (*content.AskError, error) {
	ask := msgSpaceRestoreAsk.With(sp.Title, peopleSaid(sps.ListPeople(sp.Name, sp.Entries).In()))
	if sp.Archived {
		ask = msgSpaceRestoreArchivedAsk.With(sp.Title, peopleSaid(sps.ListPeople(sp.Name, sp.Entries).In()))
	}
	p, _ := managedPlace(sp.Name)
	held, err := sps.spaceTasks(sp, sps.Sees(p, user))
	if err != nil {
		return nil, err
	}
	switch {
	case held.OneLoose():
		ask = msgSpaceRestoreTask.With(ask, listsSaid(held, sps.Sees(p, user)))
	case held.Any():
		ask = msgSpaceRestoreLists.With(ask, listsSaid(held, sps.Sees(p, user)))
	}
	if sps.UploadsKept(p.Folder()) {
		ask = msgSpaceRestoreFiles.With(ask)
	}
	return &content.AskError{Said: ask, Facts: fmt.Sprintf("restore %q\nentries %q", sp.Name, SpaceEntriesText(sp.Entries))}, nil
}

// MakeSpaceOnHost makes the space nameText for zonewiki space add, by the
// host: with the entries, one of which owns (a space keeps an owner), each
// naming a user or group there is; refused for a name no space can have,
// or one that is taken (SpaceNameTaken). With folderExists the space is
// made on its folder in spaces/, which lies there without a space's file
// (FoldersNoSpace): what is in it, and its history, become the members';
// refused where there is no such folder or the name is taken otherwise
// (FolderFreeToTake). Without it, such a folder takes the name as any
// does (the command then says how to ask).
func (sps *Spaces) MakeSpaceOnHost(nameText string, entries []people.SpaceEntry, folderExists bool) (string, error) {
	name, err := SpaceNameOf(nameText)
	if err != nil {
		return "", err
	}
	if err := CheckSpaceEntries(sps.LatestSettings(), entries); err != nil {
		return "", err
	}
	if !keepsOwner(entries) {
		return "", refusal.Refuse(msgSpaceKeepsOwner)
	}
	switch {
	case folderExists && !pagefiles.IsDir(filepath.Join(sps.Cfg.Data, filepath.FromSlash(place.SpaceFolder(name)))):
		return "", refusal.Refuse(msgSpaceNoFolderToTake, place.SpaceFolder(name))
	case folderExists && !sps.FolderFreeToTake(name):
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	case !folderExists && sps.SpaceNameTaken(name):
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return name, sps.writeNewSpace("", name, "", entries)
}

// FolderFreeToTake: the folder spaces/<name> lies there, exactly so, and
// nothing but it and its history takes the name (SpaceNameTaken): no
// space's file (an ended one's neither), and no connection's limit nor
// watch that names it.
func (sps *Spaces) FolderFreeToTake(name string) bool {
	if !pagefiles.IsDir(filepath.Join(sps.Cfg.Data, filepath.FromSlash(place.SpaceFolder(name)))) {
		return false
	}
	if _, ok := sps.Space(name); ok {
		return false
	}
	if _, err := os.Lstat(sps.StatePath(people.SpaceFilesDir, name)); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	return !sps.grantsName(name) && !sps.watchesName(name)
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
	if err := CheckSpaceEntries(sps.LatestSettings(), add); err != nil {
		return err
	}
	return sps.editSpaceMembers("", name, func(was people.Space) ([]people.SpaceEntry, error) {
		out := slices.DeleteFunc(slices.Clone(was.Entries), func(e people.SpaceEntry) bool {
			return slices.Contains(remove, e.Who) || slices.ContainsFunc(add, func(a people.SpaceEntry) bool { return a.Who == e.Who })
		})
		return append(out, add...), nil
	})
}

// SpaceTitleOnHost gives the space name (main: the main space) the title,
// for zonewiki space title, by the host.
func (sps *Spaces) SpaceTitleOnHost(name, title string) error {
	if sp, ok := sps.spaceOf(name); !ok || sp.Ended {
		return refusal.ErrNotFound
	}
	return sps.SetSpaceTitle("", name, title)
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

// MayMakePrivateSpace: user may make private spaces of their own: a user
// of the wiki who writes in their personal space (not a viewer, not a
// visitor, nobody in a wiki not named yet, no connection not given
// Private). No setting forbids it: MayMakeSpace, which an admin narrows
// for made spaces, isn't asked.
func (sps *Spaces) MayMakePrivateSpace(user access.Asker) bool {
	home := sps.PrivateHomeSlug(user)
	return home != "" && sps.Writes(sps.PlaceOf(home), user)
}

// privateSpaceFile: the file of user's private space name as
// WriteSpaceFile and LockSpaceFile name it, ~<user>/<name>.
func privateSpaceFile(user, name string) string { return place.UserMark + user + "/" + name }

// ownPrivateSpace: user has the private space name, its file read, and
// may make private spaces (MayMakePrivateSpace): what changing or removing
// it asks. By the space book in effect, so another user's is none.
func (sps *Spaces) ownPrivateSpace(user access.Asker, name string) bool {
	return sps.MayMakePrivateSpace(user) && sps.Settings().Spaces().PrivateSpace(user.Name, name)
}

// MakePrivateSpaceOp makes the private space nameText of user, for user
// alone (MayMakePrivateSpace): its file, .zone/spaces/~<user>/<name>,
// with the title (its name where empty). The name is a space's name, not
// index (its home's), and checked against user's own private spaces
// alone, never a made space's or another user's, so nothing said tells
// of another's. A folder of Private of the name becomes the space as it
// is, nothing moved, and its home is made at the first visit
// (EnsurePrivateHome); only its pages' plain list names that named
// user's personal lists are first written as addresses (keepPlainLists).
// No line in .zone/spaces.log: the file is its user's. Returns the name.
// The caller holds PagesMu.
func (sps *Spaces) MakePrivateSpaceOp(user access.Asker, nameText, title string) (string, error) {
	if !sps.MayMakePrivateSpace(user) {
		return "", refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := SpaceNameOf(nameText)
	if err == nil && !place.PrivateSpaceName(name) {
		err = refusal.Refuse(msgPrivateSpaceIndex)
	}
	if err != nil {
		return "", err
	}
	have := false
	write := func(f *settingsfile.File) bool {
		have = strings.TrimSpace(f.Text()) != ""
		return !have
	}
	// First what writing the file would refuse, writing nothing (the
	// title, a file in the way), then the pages, then the file.
	err = sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File) bool { write(f); return false })
	if err == nil && !have {
		err = sps.keepPlainLists(user, name)
	}
	if err == nil && !have {
		err = sps.setPrivateTitle(user.Name, name, title, write)
	}
	if have {
		return "", refusal.RefuseAs(refusal.RefusedExists, msgPrivateSpaceHave, name)
	}
	return name, err
}

// keepPlainLists: before user's folder of Private name becomes their
// private space name, where a plain list name means the space's own list,
// each embed's plain name on its pages that names one of user's personal
// lists, and none of the folder's own _tasks/ (the space's lists, kept
// from before a Remove, which the name meant then), is written as
// private/<list>, which names the same list in both (tasksyntax.RewriteListRefs, as
// a page's move keeps its lists: listsKept). An address, a name of no
// list, a link and code stay. One commit by user; none where nothing
// changes. Under the task files' lock, so the registries stay as read; a
// page or registry that can't be read refuses, naming it, with nothing
// written. A write that fails stops it, what was written committed: those
// pages mean what they meant, and the space isn't made.
func (sps *Spaces) keepPlainLists(user access.Asker, name string) error {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	files, paths, err := sps.keepPlainListsFind(user, name, func(string) {})
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return nil
	}
	first := func() error {
		_, err := sps.KeepPendingPages(paths, "pages before making the private space "+name)
		return err
	}
	written, failed, err := sps.WriteFiles(user, content.FileWrites{Files: files, First: first})
	if err == nil && len(written) > 0 {
		_, err = sps.Land(store.Landing{User: user.Name, Message: commitwords.PrivateListsPointed.Say(name), Paths: written})
		err = pagefiles.NotCommitted(err)
	}
	return errors.Join(err, failed)
}

// keepPlainListsFind: what keepPlainLists would write, nothing written:
// the pages of user's folder of Private name with a plain list name of
// theirs (not of the folder's own _tasks/), each with its text with those
// written as private/<list>, found told each such name as it is met. A
// page or registry that can't be read refuses, naming it (never "none").
// The caller holds the task files' lock.
func (sps *Spaces) keepPlainListsFind(user access.Asker, name string, found func(list string)) ([]pagefiles.FileWrite, []string, error) {
	mine, space := taskmodel.UserOwner(user.Name), taskmodel.PrivateSpaceOwner(user.Name, name)
	folder := place.UserFolder(user.Name) + "/" + name
	var regs [2]*taskfiles.Registry
	for i, o := range []access.Owner{mine, space} {
		rel := path.Join(filepath.ToSlash(sps.TaskFiles.Folder(o)), taskfiles.DirName)
		reg, err := access.StrictRegistry(sps.TaskFiles.ListsPath(o), rel)
		if err != nil {
			return nil, nil, sps.privateListsUnread(folder, err)
		}
		regs[i] = reg
	}
	keep := func(ref string, _ access.Owner, link bool) string {
		a := tasksyntax.ParseListAddress(ref)
		if link || a.Space != "" || regs[0].Find(a.Name) == nil || regs[1].Find(a.Name) != nil {
			return ref
		}
		found(a.Name)
		return tasksyntax.ListRefOn(mine, a.Name, space)
	}
	pages, err := sps.privateFolderPages(folder)
	if err != nil {
		return nil, nil, err
	}
	var files []pagefiles.FileWrite
	var paths []string
	for _, page := range pages {
		if sps.ListsHome(page.Slug) != mine {
			continue
		}
		text, err := pagefiles.ReadText(page.Path)
		if err != nil {
			return nil, nil, sps.privateListsUnread(folder, access.UnreadableTasks(page.Slug+".md"))
		}
		if n := tasksyntax.RewriteListRefs(text, mine, keep); n != text {
			files, paths = append(files, pagefiles.FileWrite{Path: page.Path, Text: &n}), append(paths, page.Path)
		}
	}
	return files, paths, nil
}

// privateFolderPages: the pages of folder, a folder of a user's Private
// (spaces/~/<user>/<name>), in any case of its name, as PlaceOf reads a
// path, every one of them by the store's listing of the Private (Names).
// A listing that isn't whole refuses Only me with nothing written, logged
// with what it skipped: a page left out would keep a plain list name
// that the space then reads as its own; but for one that skipped only
// folders of other names (privateSkipsElsewhere), whose pages none moves.
func (sps *Spaces) privateFolderPages(folder string) ([]pagefiles.PageFile, error) {
	top, name := path.Dir(folder), path.Base(folder)
	var pages []pagefiles.PageFile
	err := sps.PageStore().Names(context.Background(), storage.Under(top), func(slug string) bool {
		rest, _ := strings.CutPrefix(slug, top+"/")
		if first, _, below := strings.Cut(rest, "/"); below && strings.EqualFold(first, name) {
			pages = append(pages, pagefiles.PageFile{Path: filepath.Join(sps.Cfg.Data, filepath.FromSlash(slug)+".md"), Slug: slug})
		}
		return true
	})
	if err != nil {
		oplog.Logf("only me of %s: %v", folder, err)
	}
	if err != nil && !privateSkipsElsewhere(err, top, name) {
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgPrivatePagesUnlisted, folder)
	}
	return pagefiles.SortPages(pages), nil
}

// privateSkipsElsewhere: err, the listing of the folder top, skipped
// folders only (a skipped page's place isn't known), each below a folder
// of top not called name in any case.
func privateSkipsElsewhere(err error, top, name string) bool {
	var sk *storage.Skipped
	if !errors.As(err, &sk) || len(sk.Entries) != len(sk.Folders) {
		return false
	}
	for _, f := range sk.Folders {
		rest, in := strings.CutPrefix(f, top+"/")
		if first, _, _ := strings.Cut(rest, "/"); !in || first == "" || strings.EqualFold(first, name) {
			return false
		}
	}
	return true
}

// privateListsUnread: Only me of folder refused, nothing written, for the
// file err names (UnreadableTasks), which can't be read.
func (sps *Spaces) privateListsUnread(folder string, err error) error {
	var unread access.UnreadableTasks
	if !errors.As(err, &unread) {
		return err
	}
	oplog.Logf("only me of %s: %v", folder, err)
	return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, folder, string(unread))
}

// setPrivateTitle: the title (its name where empty) written into the file
// of user's private space name where write says so of the file as it is
// (empty where there is none), and taken up. Refused: a title that is no
// space's (SpaceTitleBad), a file there that can't be read.
func (sps *Spaces) setPrivateTitle(user, name, title string, write func(f *settingsfile.File) bool) error {
	if title = strings.TrimSpace(title); title == "" {
		title = name
	}
	if people.SpaceTitleBad(title) {
		return refusal.Refuse(msgSpaceTitleBad)
	}
	defer sps.TakeSpacesNow()
	read := func(path string) people.Space { return people.ReadPrivateSpace(path, user, name) }
	return sps.WriteSpaceFile(privateSpaceFile(user, name), read, func(f *settingsfile.File, _ people.Space) {
		if write(f) {
			f.Set("", "title", title)
		}
	}, nil)
}

// PrivateSpaceTitleOp gives user's private space name the title (its name
// where empty), for user alone: another user's, or one taken away
// meanwhile, is a space that isn't there (ErrNotFound).
func (sps *Spaces) PrivateSpaceTitleOp(user access.Asker, name, title string) error {
	if !sps.ownPrivateSpace(user, name) {
		return refusal.ErrNotFound
	}
	gone := false
	err := sps.setPrivateTitle(user.Name, name, title, func(f *settingsfile.File) bool {
		gone = strings.TrimSpace(f.Text()) == ""
		return !gone
	})
	if gone {
		return refusal.ErrNotFound
	}
	return err
}

// SharePrivateOp moves user's private space space out into the made space
// nameText (Share…), for its user alone and only if they may make a made
// space (another user's, or one they may not share, is a space that isn't
// there or refused as Make a space refuses). The made space is asked as
// MakeSpaceOp asks it (its name not taken, the entries a list, title the
// private space's where empty), what can't move is refused (shareRefused),
// and the move is asked as a move to other people, from the list as typed
// (shareAsk), yes the digest of that question. Then, in that order and in
// this one request: the made space's file, user owning it; the folder
// moved as Move folder… moves one (shareMove: links following, uploads
// shown copied); its task lists, each as Make shared… moves one
// (shareLists); the private space's file taken away once it holds no list
// or task (shareEnd). What its task folder holds is read strictly before
// the question (shareTasks), which names the lists and counts their tasks,
// its yes standing for those lists and tasks. The made space is
// taken up only once the request ends (BetweenRequests), so no one sees
// it before its pages and lists are in; the move asks it under the
// settings with it in (shareMove, shareLists). A
// move that wrote nothing takes the made space's file away again
// (UnmakeSpace); a stop after it leaves the private space its lists, and
// the file, with its user alone (Make shared… of each list, then Remove).
// Returns the made space's name.
func (sps *Spaces) SharePrivateOp(user access.Asker, space, nameText, title string, entries []people.SpaceEntry, yes string) (string, error) {
	sp, err := sps.shareSpace(user, space, nameText, title, entries)
	if err != nil {
		return "", err
	}
	if sps.SpaceNameTaken(sp.Name) {
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, sp.Name)
	}
	home := sps.PrivateSpaceHome(user, space)
	folder, to := path.Dir(home), place.SpaceFolder(sp.Name)
	moves, err := sps.folderMoves(folder, to)
	if err != nil {
		return "", err
	}
	if err := sps.shareRefused(user, folder, to, moves); err != nil {
		return "", err
	}
	held, err := sps.shareTasks(user, space, sp.Name)
	if err != nil {
		return "", err
	}
	if ask := sps.shareAsk(user, sps.PlaceOf(folder+"/x"), sp, moves, held); yes != ask.Digest() {
		return "", ask
	}
	was := access.PrivateSpaceHomeText(sps.PrivateSpaceTitle(user, space))
	if err := sps.writeNewSpace(user.Name, sp.Name, sp.Title, sp.Entries); err != nil {
		return "", err
	}
	if err := sps.shareMove(user, folder, to, moves); err != nil {
		if !pagefiles.WrittenAnyway(err) {
			err = errors.Join(err, sps.UnmakeSpace(user.Name, sp.Name))
		}
		return "", err
	}
	sps.shareHome(user, sps.PageStore(), moves[home], was, sp.Title)
	defer sps.TakeSpacesNow() // after shareEnd's task lock (R5: ReloadMu without it)
	stop := sps.shareLists(user, space, sp.Name, held)
	return sp.Name, sps.shareEnd(user, space, sp, stop)
}

// shareTasks: what the task folder of user's private space space holds,
// for Share… to carry into the made space name (SharePrivateOp), as
// carriedTasksLocked reads it, under the task lock.
func (sps *Spaces) shareTasks(user access.Asker, space, name string) (carriedTasks, error) {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	title := sps.PrivateSpaceTitle(user, space)
	refuse := func(l string, named bool) error {
		if !named {
			return refusal.RefuseAs(refusal.RefusedConflict, msgShareListFolder, title, l)
		}
		return nil
	}
	return sps.carriedTasksLocked(user, taskmodel.PrivateSpaceOwner(user.Name, space), taskmodel.SpaceOwner(name), title, refuse)
}

// carriedTasksLocked: what the task folder of from (said as title) holds,
// for a space's move to carry into to (Share…, Make private): its lists
// A–Z, the ids of their tasks, open and closed, A–Z, read strictly
// (OwnerHolds), never "none" for what can't be read; the caller holds the
// task lock. Refused before anything is written: a task file that can't
// be read (naming it), one of user's that a list's move reads
// (listMovesRead, where there are lists), tasks in no list its registry
// names, a list refuse refuses (in the operation's words), which must
// refuse a list folder the registry doesn't name (named false: no list
// would carry it; msgListsChanged where it doesn't), and a task whose
// files can't go with it.
func (sps *Spaces) carriedTasksLocked(user access.Asker, from, to access.Owner, title string, refuse func(list string, named bool) error) (carriedTasks, error) {
	held, err := sps.OwnerHolds(from)
	var unread access.UnreadableTasks
	if errors.As(err, &unread) {
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, string(unread))
	}
	reg, rerr := sps.TaskFiles.ReadListsStrict(from)
	open, closed, terr := sps.TaskFiles.OwnerTasksStrict(from)
	if err = errors.Join(err, rerr, terr, sps.listMovesRead(user, title, held.Lists)); err != nil {
		return carriedTasks{}, err
	}
	ct := carriedTasks{byList: map[string][]string{}}
	for _, l := range held.Lists {
		named := reg.Find(l) != nil
		if err := refuse(l, named); err != nil || !named {
			return carriedTasks{}, cmp.Or(err, refusal.RefuseAs(refusal.RefusedConflict, content.MsgListsChanged))
		}
		ct.lists = append(ct.lists, l)
	}
	for _, t := range slices.Concat(open, closed) {
		if err := sps.MayCarryTaskFiles(t, to, t.List); err != nil {
			return carriedTasks{}, err
		}
		ct.ids = append(ct.ids, t.ID)
		ct.byList[t.List] = append(ct.byList[t.List], t.ID)
	}
	if held.Loose > 0 { // every list held is named here, so loose is what no list of reg carries
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceHasTasks, title, history.Counted(held.Loose, "task", "tasks"))
	}
	slices.Sort(ct.lists)
	slices.Sort(ct.ids)
	return ct, nil
}

// listMovesRead: nil where there are no lists, or where what each list's
// move reads (MoveListTo: every task file user sees, ReadForWriteLocked)
// can be read; else the refusal naming the first task folder of user's
// that can't be (title: the private space's), or the read's own error.
func (sps *Spaces) listMovesRead(user access.Asker, title string, lists []string) error {
	if len(lists) == 0 {
		return nil
	}
	_, _, err := sps.TaskFiles.ReadForWriteLocked(user)
	if err == nil {
		return nil
	}
	for _, o := range sps.TaskFiles.Owners(user) {
		if _, _, oerr := sps.TaskFiles.OwnerTasksStrict(o); oerr != nil {
			return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, path.Join(filepath.ToSlash(sps.TaskFiles.Folder(o)), taskfiles.DirName)+"/")
		}
	}
	return err
}

// carriedTasks: the task lists a space's move carries (Share…, Make
// private) and their tasks' ids, all and by list (carriedTasksLocked).
type carriedTasks struct {
	lists, ids []string
	byList     map[string][]string
}

// shareLists: each of the lists of user's private space space moved into
// the made space name as Make shared… moves one (carryLists: each task
// with its comments and history and shared by user), user its owner, and
// asked under the settings with the made space in (R3), so it is among
// their owners. The first that stops stops the rest, the private space's
// file kept (shareEnd isn't reached).
func (sps *Spaces) shareLists(user access.Asker, space, name string, held carriedTasks) error {
	user.Under = sps.LatestSettings()
	return sps.carryLists(user, taskmodel.PrivateSpaceOwner(user.Name, space), taskmodel.SpaceOwner(name), held)
}

// carryLists: each of held's lists of from moved to to (carryList), in
// order; the first that stops stops the rest: each list is wholly on one
// side.
func (sps *Spaces) carryLists(user access.Asker, from, to access.Owner, held carriedTasks) error {
	for _, n := range held.lists {
		if err := sps.carryList(user, from, to, n, held.byList[n]); err != nil {
			return err
		}
	}
	return nil
}

// listCarrying: nil, but for a test's change before a list's move
// (carryList), under the task lock.
var listCarrying func(list string)

// carryList: the one list n of from moved to to under the task lock, as
// a list's move goes (MoveListTo: what names it follows, its tasks with
// their comments and history, their files along): into a made space as
// Make shared… moves one, user its owner, in Make shared…'s commit, which
// the history tells the space's members (saysListCameTo); into a private
// space with no owners, as a list's move to another place. One no longer there (read leniently: an
// unreadable registry drops it) refuses, as MoveListTo refuses one its
// strict read doesn't find, and so does one whose tasks aren't asked,
// those whose ids the yes stood for (a task added or gone since: the lock
// is let go between lists). A list called general goes as any other, its
// name not asked (generalNameRefused): the sharer owns the space Share…
// makes, and Make private carries into user's own.
func (sps *Spaces) carryList(user access.Asker, from, to access.Owner, n string, asked []string) error {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	if listCarrying != nil {
		listCarrying(n)
	}
	l, ok := sps.TaskLists(user)[tasksyntax.ListRef(from, n)]
	if !ok {
		return refusal.RefuseAs(refusal.RefusedConflict, content.MsgListsChanged)
	}
	open, closed, err := sps.TaskFiles.OwnerTasksStrict(from)
	if err != nil {
		return err
	}
	var ids []string
	for _, t := range slices.Concat(open, closed) {
		if t.List == n {
			ids = append(ids, t.ID)
		}
	}
	slices.Sort(ids)
	if !slices.Equal(ids, slices.Sorted(slices.Values(asked))) { // asked in file order
		return refusal.RefuseAs(refusal.RefusedConflict, msgListChangedSinceYes, n)
	}
	if g, made := to.Group(); made {
		return sps.MoveListTo(user, l, to, commitwords.ListSharedWith.Say(n, g), func(e *taskfiles.List) { e.SetOwners([]string{user.Name}) }, nil)
	}
	return sps.MoveListTo(user, l, to, commitwords.ListMovedTo.Say(n, tasksyntax.PlaceWords(to).String()), func(e *taskfiles.List) { e.SetOwners(nil) }, nil)
}

// shareEnd: the file of user's private space space taken away (its lock
// inside the task lock, R5) once its task folder holds nothing, read
// strictly under the task lock (OwnerHolds); a list or task left, or one
// that can't be read, keeps the file, said with what to do (sp: the made
// space the pages went to), and with why the lists' moves stopped (stop)
// where that is a refusal, whose words are of user's own request; every
// stop is in the log too. The private space is said once where its title
// is the made space's (msgSharePrivateSame). Nothing left after a stop (a commit that
// failed after the last list's move): the file goes, and stop is said.
func (sps *Spaces) shareEnd(user access.Asker, space string, sp people.Space, stop error) error {
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	title := sps.PrivateSpaceTitle(user, space)
	held, err := sps.OwnerHolds(taskmodel.PrivateSpaceOwner(user.Name, space))
	if stop != nil {
		oplog.Logf("Share… of %s stopped after its pages moved: %v", title, stop)
	}
	priv := title
	if priv == sp.Title {
		priv = msgSharePrivateSame.With().String()
	}
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return refusal.RefuseAs(refusal.RefusedConflict, msgShareTasksUnreadable, sp.Title, string(unread), priv, sp.Title, title)
	case err != nil:
		return err
	case held.Any():
		what := history.Counted(held.Tasks, "task", "tasks")
		if len(held.Lists) > 0 {
			what = listsSaid(held, true).String()
		}
		left := msgShareListsLeft.With(sp.Title, priv, what, sp.Title, title)
		if re, ok := refusal.RefusalOf(stop); ok {
			left = msgStoppedWhy.With(left, re.Text())
		}
		return refusal.RefuseSaid(refusal.RefusedConflict, left)
	}
	return errors.Join(stop, sps.RemovePrivateSpaceFile(privateSpaceFile(user.Name, space)))
}

// shareSpace: the made space Share… of user's private space space would
// make, as typed, or why not: not user's (ErrNotFound), not theirs to
// make (MayMakeSpace), a name or title no space can have, entries that
// can't be a list (an unknown name). Its entries take user in as owner.
func (sps *Spaces) shareSpace(user access.Asker, space, nameText, title string, entries []people.SpaceEntry) (people.Space, error) {
	if !sps.ownPrivateSpace(user, space) {
		return people.Space{}, refusal.ErrNotFound
	}
	if !sps.MayMakeSpace(user) {
		return people.Space{}, refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	}
	name, err := SpaceNameOf(nameText)
	if err != nil {
		return people.Space{}, err
	}
	if title = strings.TrimSpace(title); title == "" {
		title = sps.PrivateSpaceTitle(user, space)
	}
	if people.SpaceTitleBad(title) {
		return people.Space{}, refusal.Refuse(msgSpaceTitleBad)
	}
	entries = withOwner(entries, user.Name)
	return people.Space{Name: name, Title: title, Entries: entries}, CheckSpaceEntries(sps.LatestSettings(), entries)
}

// folderMoves: the pages in folder and below, each to its name under to,
// by the store's listing of folder. A listing that isn't whole, one that
// skipped an entry too (storage.Skipped: a page's name on something that
// is no file, a folder below that can't be listed), is an error, logged
// with the entries and refused without them as content refuses a
// folder's move past what it couldn't read: a move, or a question
// about one, that would leave pages behind is none to make (Share…,
// Make private, End's move).
func (sps *Spaces) folderMoves(folder, to string) (map[string]string, error) {
	moves := map[string]string{}
	whole := sps.folderListed(folder, func(slug string) {
		rest, _ := strings.CutPrefix(slug, folder+"/")
		moves[slug] = to + "/" + rest
	})
	if !whole {
		return nil, refusal.Refuse(content.MsgFolderMoveUnread, folder)
	}
	return moves, nil
}

// folderListed hands each page in folder and below to each, by the
// store's listing of folder, and says whether it was whole; one that
// isn't (folderMoves) is logged with its entries, which the caller's
// refusal doesn't name.
func (sps *Spaces) folderListed(folder string, each func(slug string)) (whole bool) {
	err := sps.PageStore().Names(context.Background(), storage.Under(folder), func(slug string) bool {
		each(slug)
		return true
	})
	if err != nil {
		oplog.Logf("listing the pages of %s/: %v", folder, err)
	}
	return err == nil
}

// shareRefused: why Share… can't move the pages (moves: folder's, each to
// its name under to) into the made space it makes, asked before its file
// is written, so a refusal leaves no made space (SharePrivateOp):
// each page user's to write where it is, and user not a connection that
// sees less than its user (ReachesLess), which no new space's name was
// given to (grantsName); no guide (AGENTS.md, CLAUDE.md), which would
// steer every member's assistant there, so moved or deleted first; each
// landing where a page can and no guide where it wasn't one
// (FolderMoveRefused); the guides' pulls
// and the uploads as Move folder… asks them. Where they land is the made
// space user will own, empty: no page there is taken (SpaceNameTaken).
func (sps *Spaces) shareRefused(user access.Asker, folder, to string, moves map[string]string) error {
	for _, o := range tasksyntax.SortedKeys(moves) {
		if !sps.CanWrite(user, o) || sps.ReachesLess(user) {
			return refusal.Refuse(content.MsgFolderMoveNotYours, folder)
		}
		if access.GuideFiles[strings.ToLower(path.Base(o))+".md"] {
			return refusal.Refuse(msgShareGuide, o)
		}
	}
	if err := sps.FolderMoveRefused(user, folder, to); err != nil {
		return err
	}
	if err := sps.MovePullsRefused(user, moves); err != nil {
		return err
	}
	return sps.UploadsRefused(moves)
}

// shareAsk: what Share… asks before the made space sp is written: a move's
// question (crossingQuestion's words) of the pages moved, from user's
// private space from, its people worked out from sp's list as typed
// (ListPeople), "everyone" too; and the task lists that go along, named,
// their tasks counted (held, shareTasks). Its facts name who sees the
// pages then besides user, A–Z, and the lists and their tasks' ids, so a
// yes is to them.
func (sps *Spaces) shareAsk(user access.Asker, from place.Place, sp people.Space, moves map[string]string, held carriedTasks) *content.AskError {
	var gain []string
	for _, n := range sps.ListPeople(sp.Name, sp.Entries).In() {
		if n != user.Name {
			gain = append(gain, n)
		}
	}
	pages := tasksyntax.SortedKeys(moves)
	list, sees := access.ListWords(people.ListOf(sp))
	left, _, now := sps.SpaceWords(from)
	var what said
	switch len(pages) {
	case 0:
		what = tasklogic.MsgQuoted.With(sps.PrivateSpaceTitle(user, from.Space))
	case 1:
		what = tasklogic.MsgQuoted.With(pages[0])
	default:
		what = content.MsgMovePages.With(len(pages), pages[0])
	}
	ask := content.MsgMoveAskSame.With(what, tasksyntax.NameList(sp.Title), sees, now)
	if len(gain) > 0 {
		ask = content.MsgMoveAskGain.With(what, list, tasksyntax.NameList(sp.Title), now, content.PeopleNamed(slices.Clone(gain)))
	}
	switch {
	case len(pages) == 1:
		ask = content.MsgMoveAskKept.With(ask, left)
	case len(pages) > 1:
		ask = content.MsgMoveAskKeptMany.With(ask, left)
	}
	if len(held.lists) > 0 {
		ask = msgShareListsGo.With(ask, hashNames(held.lists), sps.PrivateSpaceTitle(user, from.Space), history.Counted(len(held.ids), "task", "tasks"))
	}
	return &content.AskError{Said: ask, Facts: fmt.Sprintf("share %q %q %q\nentries %q\ngain %q\nlists %q\ntasks %q\n",
		from.Space, sp.Name, sp.Title, sp.Entries, gain, held.lists, held.ids)}
}

// shareMove: the pages of Share… (moves: folder's under to) moved as Move
// folder… moves them (MoveFolderPages), its checks asked before
// (shareRefused): links following, uploads shown copied. user is asked
// under the settings with the made space in (LatestSettings, put in
// effect only once the request ends), so its links follow as they would
// into that space made before.
func (sps *Spaces) shareMove(user access.Asker, folder, to string, moves map[string]string) error {
	if len(moves) == 0 {
		return nil
	}
	user.Under = sps.LatestSettings()
	paths, _, _ := sps.FolderHolds(folder)
	_, _, _, err := sps.MoveFolderPages(user, folder, to, "", paths)
	_, err = content.Partly(err)
	return err
}

// shareHome: the home Share… moved (slug), where it still holds what
// Zonewiki wrote for the private space (was), made a made space's home
// titled title, so it doesn't say its user alone sees it; else as it is.
// The home is read from pages (the wiki's PageStore; another only in a
// test) and written resting on that read (PageWrite.At): one changed by
// hand since is left as it is. user is asked under the settings with the
// made space in, as shareMove asks.
func (sps *Spaces) shareHome(user access.Asker, pages storage.Pages, slug, was, title string) {
	user.Under = sps.LatestSettings()
	text, at, err := pages.Read(context.Background(), path.Clean(slug))
	if err != nil {
		oplog.Logf("Share… left the home %s as it was: it couldn't be read: %v", slug, err)
		return
	}
	if text != was {
		return
	}
	_, err = sps.WritePagesOp(user, content.PagesWrite{Message: commitwords.PageUpdated.Say(slug), What: slug,
		Pages: []content.PageWrite{{Slug: slug, Text: spaceHomeText(title), At: at}}})
	if err != nil {
		oplog.Logf("Share… left the home %s as it was: %v", slug, err)
	}
}

// RemovePrivateSpaceOp takes user's private space name away, for user
// alone: its file and nothing else, so its folder and pages stay, a folder
// of their Private, theirs alone as before, and its task lists close with
// it (SeesTasksAt: no one's while it has no file), their files left in its
// folder for Only me of the name to bring back. Asked first (AskError),
// with confirmed the yes to that question (its Digest, of the space's
// name too, so a yes to another space of the same title is none), which
// names the lists and counts their open tasks, read strictly under the
// task files' lock and the file removed under it: the door holds PagesMu,
// as every one that makes a list does, so none is made in between, and
// none after (MayWriteTasksAt asks the book waiting too). Another user's
// is a space that isn't there (ErrNotFound).
func (sps *Spaces) RemovePrivateSpaceOp(user access.Asker, name, confirmed string) error {
	if !sps.ownPrivateSpace(user, name) {
		return refusal.ErrNotFound
	}
	removed := false
	defer func() {
		if removed {
			sps.TakeSpacesNow() // ReloadMu: never under the task files' lock
		}
	}()
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	ask, err := sps.privateRemoveAsk(user, name)
	if err != nil {
		return err
	}
	if asked := (&content.AskError{Said: ask, Facts: name}); confirmed != asked.Digest() {
		return asked
	}
	removed = true
	return sps.RemovePrivateSpaceFile(privateSpaceFile(user.Name, name))
}

// privateRemoveAsk: what removing user's private space name asks first,
// with the task lists that close with it and their open tasks, read
// strictly (OwnerHolds) with the task files' lock held: what can't be read
// refuses, naming it, never "no lists".
func (sps *Spaces) privateRemoveAsk(user access.Asker, name string) (said, error) {
	title := sps.PrivateSpaceTitle(user, name)
	ask := msgPrivateSpaceAsk.With(title)
	held, err := sps.OwnerHolds(taskmodel.PrivateSpaceOwner(user.Name, name))
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return ask, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, title, string(unread))
	case err != nil:
		return ask, err
	case held.OneLoose(): // a task in no list written past Zonewiki
		return msgPrivateSpaceTaskCloses.With(ask, listsSaid(held, true), name), nil
	case held.Any():
		return msgPrivateSpaceListsClose.With(ask, listsSaid(held, true), name), nil
	}
	return ask, nil
}

// makePrivate: a made space's making private as it was asked for
// (planMakePrivate): the space, its folder from, the folder in its
// owner's Private it goes to, the files of its pages and what a yes to it
// is a yes to.
type makePrivate struct {
	space    people.Space
	from, to string
	paths    []string
	tasks    carriedTasks
	ask      said
	asked    *content.AskError // ask, with what its yes is to besides its words
	// again: it finishes a Make private that stopped (makePrivateAgain);
	// there: the private space's file is there, so it isn't written.
	again, there bool
	// moves: the space's pages, each to its name in Private, as the plan
	// listed them (folderMoves), whole: what its question's yes is to.
	moves map[string]string
	// logs: a refusal for files git doesn't keep names them in the log
	// (makePrivateUnkept); not where only the offer is asked.
	logs bool
}

// OffersMakePrivate: Manage… of the made space name offers user Make
// private: to an owner of it (through a group too) who may make a private
// space, for any made space but the main one or one named index, which
// never can be one. It is offered where MakePrivateOp refuses it too (one
// more in the space, a private space of the name), so its refusal says
// what is in the way; MakePrivateYes tells whether it would ask.
func (sps *Spaces) OffersMakePrivate(user access.Asker, name string) bool {
	p, ok := managedPlace(name)
	return ok && name != place.MainSpaceFile && place.PrivateSpaceName(name) && sps.ManagesSpace(user, name) &&
		sps.OwnedBy(p, user) && sps.MayMakePrivateSpace(user)
}

// MakePrivateOp makes the made space name a private space of user's:
// offered while its member list is one entry, user by name, owning (a
// group, everyone or admins, even one that takes in only user, refuse it;
// so does the main space, an archived one, what would stop its task
// lists' move (makePrivateTasks), a file in its folder that is no page
// and git doesn't keep as it is, which its end would delete
// (endUnkeptRefused), and a private space of the name or anything where
// its folder would land). Asked first (AskError) unless
// confirmed is the yes to that question (MakePrivateYes), which names its
// lists and stands for their tasks. Then, under the space's file's lock
// and from its list as stored, which must still be that one entry (an
// owner who added someone meanwhile refuses it, nothing moved), its pages
// move to spaces/~/<user>/<name> by the folder move (MoveFolderOp); the
// private space's file is written with its title; its lists move there,
// their tasks no one's to do or follow (movePrivateLists); then, once
// its task folder holds nothing, the space ends as one with nothing in it
// does (endMadePrivate). A stop after any step leaves everything where
// user alone sees it, as before, and never ends a space with lists in it;
// Make private again then takes the steps not yet taken (makePrivateAgain:
// what is on disk tells which), asked anew. The caller holds PagesMu.
func (sps *Spaces) MakePrivateOp(user access.Asker, name, confirmed string) error {
	mk, err := sps.planMakePrivate(user, name, true)
	if err != nil {
		return err
	}
	if confirmed != mk.asked.Digest() {
		return mk.asked
	}
	return sps.moveIntoPrivate(user, mk)
}

// MakePrivateYes: what a yes to making the made space name private is
// for user (MakePrivateOp); "" where it is refused.
func (sps *Spaces) MakePrivateYes(user access.Asker, name string) string {
	mk, err := sps.planMakePrivate(user, name, false) // a question's offer: no refusal to log
	if err != nil {
		return ""
	}
	return mk.asked.Digest()
}

// planMakePrivate: the making private of the space name as user asks for
// it, checked by the settings in effect (MakePrivateOp says what refuses
// it), with its question and yes: the question's Digest with the space's
// name, the pages, the member list and the lists and their tasks' ids as
// its facts, so a yes is none to another space of the same title and
// holds no longer once another page, entry or task is there. One that finishes a
// Make private that stopped (makePrivateAgain) asks its own question,
// saying what is there already, so the first one's yes doesn't answer it.
// logs: a refusal for unkept files names them in the log (not for
// MakePrivateYes, which End's question asks each time).
func (sps *Spaces) planMakePrivate(user access.Asker, name string, logs bool) (makePrivate, error) {
	sp, p, err := sps.spaceToManage(user, name)
	mk := makePrivate{space: sp, from: p.Folder(), to: place.PrivateSpaceFolder(user.Name, name), logs: logs}
	switch {
	case err == nil && !sps.Sees(p, user):
		err = refusal.ErrNotFound // an admin who isn't in it: no space of theirs
	case err == nil:
		mk.again, mk.there, mk.moves, err = sps.makePrivateAgain(user, sp, p)
		if err == nil {
			err = sps.makePrivateRefused(user, sp, p, mk.again)
		}
	}
	if err != nil {
		return makePrivate{}, err
	}
	mk.tasks, err = sps.makePrivateTasks(user, sp, mk.there)
	if err == nil {
		err = sps.makePrivateResumeHers(user, mk)
	}
	if err != nil {
		return makePrivate{}, err
	}
	var others []string
	mk.paths, _, others = sps.FolderHolds(mk.from)
	if err := sps.makePrivateUnkept(user, mk, others, false); err != nil {
		return makePrivate{}, err // its end would refuse it, after the pages moved
	}
	yes := sps.moveYes(mk.moves) // a listing that isn't whole refused in makePrivateAgain, pages or none
	if len(mk.paths) > 0 {
		if _, err := sps.CheckFolderPages(user, mk.from, mk.to, yes); err != nil {
			return makePrivate{}, err
		}
	}
	mk.ask = msgMakePrivateAsk.With(sp.Title, pagesSaid(len(mk.paths)), mk.to)
	if mk.again {
		mk.ask = sps.makePrivateAgainAsk(user, mk)
	} else if len(mk.tasks.lists) > 0 {
		mk.ask = msgMakePrivateListsGo.With(mk.ask, hashNames(mk.tasks.lists), history.Counted(len(mk.tasks.ids), "task", "tasks"))
	}
	mk.asked = &content.AskError{Said: mk.ask, Facts: fmt.Sprintf("make private %q\npaths %q\nentries %q\nlists %q\ntasks %q",
		sp.Name, mk.paths, SpaceEntriesText(sp.Entries), mk.tasks.lists, mk.tasks.ids)}
	return mk, nil
}

// makePrivateRefused: why user can't make the space sp (at p), which they
// manage, private, nil when they can: not the main space, one they don't
// write in (an archived one), one whose list is other than user alone by
// name, owning; not without a Private to
// make it in, nor where a private space of
// the name, its file (one that can't be read too) or its folder (a link
// or anything that can't be looked at too) is there, unless it finishes a
// Make private that stopped (again: makePrivateAgain).
func (sps *Spaces) makePrivateRefused(user access.Asker, sp people.Space, p place.Place, again bool) error {
	switch {
	case !sps.MayMakePrivateSpace(user):
		return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, place.Place{}))
	case sp.Name == place.MainSpaceFile:
		return refusal.Refuse(msgMakePrivateMain)
	case !sps.Writes(p, user):
		return refusal.RefuseSaid(refusal.RefusedReadOnly, sps.WriteRefused(user, p))
	case !soleOwner(sp, user.Name):
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateNotAlone, sp.Title, user.Name)
	case !place.PrivateSpaceName(sp.Name):
		return refusal.Refuse(msgPrivateSpaceIndex)
	case again:
		return nil
	}
	if _, err := os.Lstat(sps.StatePath(people.SpaceFilesDir, privateSpaceFile(user.Name, sp.Name))); !errors.Is(err, os.ErrNotExist) {
		return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateSpaceThere, sp.Name, sp.Title)
	}
	return sps.folderInTheWay(user, sp, p)
}

// folderInTheWay: the refusal of making the space sp (at p) private where
// a folder of its name holding pages is in user's Private, or a link, a
// file or a folder that can't be looked at to the end; nil where none is,
// or the folder holds no page: the uploads Share… left there, which
// become the private space's own again (a page or upload of the same name
// as one moved is refused or numbered by the move, never written over).
// A folder holding pages where the space holds none is Make private
// again's (makePrivateAgain), asked before this.
func (sps *Spaces) folderInTheWay(user access.Asker, sp people.Space, p place.Place) error {
	to := place.PrivateSpaceFolder(user.Name, sp.Name)
	dir := filepath.Join(sps.Cfg.Data, filepath.FromSlash(to))
	if access.Missing(dir) {
		return nil
	}
	if st, err := os.Lstat(dir); err == nil && st.IsDir() && lookedAt(dir) {
		if pages, err := sps.folderMoves(to, to); err != nil || len(pages) == 0 {
			return err
		}
	}
	return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateFolderThere, to)
}

// makePrivateAgain: Make private of the space sp (at p) finishes one that
// stopped (again: the steps not yet taken, by what is there): sp holds no
// pages, and user's Private holds the private space of its name, its file
// there and read (there: its lists, those moved already, are its own), or
// a folder of its name holding pages and no file at all (the pages moved,
// the file not yet written). Nothing tells a stop from a private space of
// hers of the name beside an empty made space: the question says the lists
// go into the private space there (makePrivateAgainAsk). Never where that
// folder is a link, a file or a folder that can't be looked at to the end,
// nor where the file is there but isn't read: refused as before. The
// pages are counted by the store's listing of each folder, and only for a
// space user alone owns; a listing that isn't whole (folderMoves) is the
// error, as no count tells there whether pages were left. moves: the
// space's pages, each to its name in Private (folderMoves: the one
// listing of them the plan makes), nil where it isn't user's alone.
func (sps *Spaces) makePrivateAgain(user access.Asker, sp people.Space, p place.Place) (again, there bool, moves map[string]string, err error) {
	if !soleOwner(sp, user.Name) || !place.PrivateSpaceName(sp.Name) {
		return false, false, nil, nil
	}
	from, to := p.Folder(), place.PrivateSpaceFolder(user.Name, sp.Name)
	inFrom, err := sps.folderMoves(from, to)
	if err != nil || len(inFrom) > 0 {
		return false, false, inFrom, err
	}
	dir := filepath.Join(sps.Cfg.Data, filepath.FromSlash(to))
	if !access.Missing(dir) {
		if st, err := os.Lstat(dir); err != nil || !st.IsDir() || !lookedAt(dir) {
			return false, false, inFrom, nil
		}
	}
	if sps.ownPrivateSpace(user, sp.Name) {
		return true, true, inFrom, nil
	}
	inTo, err := sps.folderMoves(to, to)
	if err != nil {
		return false, false, nil, err
	}
	return len(inTo) > 0 && access.Missing(sps.StatePath(people.SpaceFilesDir, privateSpaceFile(user.Name, sp.Name))), false, inFrom, nil
}

// makePrivateResumeHers: the refusal of Make private again into user's
// folder of the space's name that has no file (mk.again, not mk.there),
// nil for any other, where a plain list name on its pages names a personal
// list of user's and no list carried in (keepPlainListsFind). The folder
// may be the pages of a Make private that stopped, where such a name meant
// a list of the made space, or a folder of hers, where it means her own:
// nothing on disk tells, so it is left to her, nothing written. A page
// that can't be read refuses, naming it.
func (sps *Spaces) makePrivateResumeHers(user access.Asker, mk makePrivate) error {
	if !mk.again || mk.there {
		return nil
	}
	var hers []string
	sps.TaskFiles.Lock()
	_, _, err := sps.keepPlainListsFind(user, mk.space.Name, func(l string) {
		if !slices.Contains(mk.tasks.lists, l) && !slices.Contains(hers, l) {
			hers = append(hers, l)
		}
	})
	sps.TaskFiles.Unlock()
	if err != nil || len(hers) == 0 {
		return err
	}
	slices.Sort(hers)
	return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateResumeHers, mk.to, hashNames(hers), hers[0], mk.to)
}

// makePrivateAgainAsk: the question of Make private again (mk.again): the
// space holds no pages, its folder or the private space of its name is in
// Private already (the folder becoming the private space where its file
// isn't there), the lists still to go into it, and the end.
func (sps *Spaces) makePrivateAgainAsk(user access.Asker, mk makePrivate) said {
	ask := msgMakePrivateAgainFolder.With(mk.space.Title, mk.to, mk.space.Title)
	if mk.there {
		ask = msgMakePrivateAgainSpace.With(mk.space.Title, sps.PrivateSpaceTitle(user, mk.space.Name))
	}
	if len(mk.tasks.lists) > 0 {
		ask = msgMakePrivateAgainLists.With(ask, hashNames(mk.tasks.lists), history.Counted(len(mk.tasks.ids), "task", "tasks"))
	}
	return msgMakePrivateAgainEnd.With(ask)
}

// lookedAt: every folder in dir, dir too, can be read, so what it holds
// is known.
func lookedAt(dir string) bool {
	return filepath.WalkDir(dir, func(_ string, _ fs.DirEntry, err error) error { return err }) == nil
}

// soleOwner: the space sp's list, as read, is one entry, the user name by
// name, owning, and it is no ended space nor one whose file can't be read.
func soleOwner(sp people.Space, name string) bool {
	return sp.Broken == "" && !sp.Ended && len(sp.Unread) == 0 && len(sp.Entries) == 1 &&
		sp.Entries[0] == people.SpaceEntry{Who: name, Role: people.SpaceOwns}
}

// privateMoveYes: the yes to the folder move's own question
// (CheckFolderPages) of mk's pages as they are listed now (moveYes), which
// the question of making the space private stands for: nobody gains or
// loses them. A listing that isn't whole is the error.
func (sps *Spaces) privateMoveYes(mk makePrivate) (string, error) {
	moved, err := sps.folderMoves(mk.from, mk.to)
	if err != nil {
		return "", err
	}
	return sps.moveYes(moved), nil
}

// moveYes: the yes to the folder move's own question (MoveQuestion) of
// the pages moved, each to its new name; "" where it asks none.
func (sps *Spaces) moveYes(moved map[string]string) string {
	if ask := sps.MoveQuestion(moved); ask != nil {
		return ask.Digest()
	}
	return ""
}

// moveIntoPrivate moves mk's pages into their owner's Private
// (MoveFolderPages), writes the private space's file (setPrivateTitle),
// moves the space's lists there (movePrivateLists) and ends the space
// once it holds nothing (endMadePrivate), under the lock of the space's
// file, which every change of its list takes, held from the check that
// its list as stored is still user alone, owning, to its end: refused
// otherwise, nothing moved; nobody added in between. Moved but not all
// committed goes on (it shows in Uncommitted). A file that can't be
// written moves no list: the space ends where it holds none, as before.
func (sps *Spaces) moveIntoPrivate(user access.Asker, mk makePrivate) error {
	path, unlock, err := sps.LockSpaceFile(mk.space.Name)
	if err != nil {
		return err
	}
	defer sps.TakeSpacesNow() // once the lock is let go
	defer unlock()
	if !soleOwner(people.ReadSpace(path, mk.space.Name), user.Name) {
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateNotAlone, mk.space.Title, user.Name)
	}
	yes, err := sps.privateMoveYes(mk)
	if err != nil {
		return err
	}
	if len(mk.paths) > 0 {
		// The steps under Move folder…, which itself refuses a space's own folder.
		paths, err := sps.CheckFolderPages(user, mk.from, mk.to, yes)
		if err != nil {
			return err
		}
		_, _, _, err = sps.MoveFolderPages(user, mk.from, mk.to, "", paths)
		if _, linksOnly := err.(*content.LinksLeft); err != nil && !linksOnly && !pagefiles.WrittenAnyway(err) {
			return err
		}
	}
	var noFile error // there already for Make private again (mk.there)
	if !mk.there {
		// Its lock inside the space's, then its TakeSpacesNow without the task lock (R5).
		noFile = sps.setPrivateTitle(user.Name, mk.space.Name, mk.space.Title, func(f *settingsfile.File) bool { return strings.TrimSpace(f.Text()) == "" })
	}
	stop := noFile
	if noFile == nil {
		user.Under = sps.LatestSettings() // its private space among user's owners (R3)
		stop = sps.movePrivateLists(user, mk)
	}
	return sps.endMadePrivate(user, mk, path, stop, noFile != nil)
}

// makePrivateTasks: what the task folder of the space sp holds, for Make
// private to carry into user's private space of its name, as
// carriedTasksLocked reads it, under the task lock. That private space's
// task folder is read strictly too (OwnerHolds), what can't be read
// refusing it, naming it. Where its file isn't there (not there), it must
// hold nothing: a removed private space's lists and tasks stay there,
// which a list's move would fail on or merge with after the pages moved.
// Where it is (there: Make private again), its lists are its own, those
// moved already too, and a list of a name sp has too refuses it: a list's
// move never merges two.
func (sps *Spaces) makePrivateTasks(user access.Asker, sp people.Space, there bool) (carriedTasks, error) {
	to := taskmodel.PrivateSpaceOwner(user.Name, sp.Name)
	sps.TaskFiles.Lock()
	defer sps.TaskFiles.Unlock()
	held, err := sps.OwnerHolds(to)
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceTasksUnreadable, sp.Title, string(unread))
	case err != nil:
		return carriedTasks{}, err
	case !there && held.Any():
		return carriedTasks{}, refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateListsKept, sp.Name, sp.Name)
	}
	reg, err := sps.TaskFiles.ReadListsStrict(to) // read by OwnerHolds already: names a folder from a list
	if err != nil {
		return carriedTasks{}, err
	}
	refuse := func(l string, named bool) error {
		title := sps.PrivateSpaceTitle(user, sp.Name)
		switch {
		case !named:
			return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateListFolder, sp.Title, l)
		case slices.Contains(held.Lists, l) && reg.Find(l) == nil:
			return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateListFolderThere, title, l)
		case slices.Contains(held.Lists, l):
			return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateListOnBoth, title, commitwords.ListMark+l)
		}
		return nil
	}
	return sps.carriedTasksLocked(user, taskmodel.SpaceOwner(sp.Name), to, sp.Title, refuse)
}

// movePrivateLists: each of mk's lists moved from the made space into
// user's private space of its name (carryLists), user asked under the
// settings with the private space in (R3, set by the caller): no one is
// assigned to their tasks or follows them there (moveListTasks), and a
// list of a private space has no owners.
func (sps *Spaces) movePrivateLists(user access.Asker, mk makePrivate) error {
	return sps.carryLists(user, taskmodel.SpaceOwner(mk.space.Name), taskmodel.PrivateSpaceOwner(user.Name, mk.space.Name), mk.tasks)
}

// endMadePrivate: mk's made space ended as one with nothing in it
// (endEmptyMadePrivate), under its file's lock (path) held by the caller,
// once its task folder holds nothing, read strictly under the task lock
// (OwnerHolds). A list or task left, or one that can't be read, keeps it,
// said with the lists left and with why the lists' moves stopped (stop)
// where that is a refusal; every stop is in the log too. noFile: the
// private space's file wasn't written (stop says why).
func (sps *Spaces) endMadePrivate(user access.Asker, mk makePrivate, path string, stop error, noFile bool) error {
	if stop != nil {
		oplog.Logf("Make private of %s stopped after its pages moved: %v", mk.space.Title, stop)
	}
	sps.TaskFiles.Lock()
	held, err := sps.OwnerHolds(taskmodel.SpaceOwner(mk.space.Name))
	sps.TaskFiles.Unlock()
	var unread access.UnreadableTasks
	switch {
	case errors.As(err, &unread):
		return refusal.RefuseAs(refusal.RefusedConflict, msgMakePrivateTasksUnreadable, mk.to, string(unread), mk.space.Title)
	case err != nil:
		return err
	case held.Any():
		return madePrivateLeft(mk, held, stop)
	}
	left, err := sps.endEmptyMadePrivate(user, mk, path, stop)
	re, refused := refusal.RefusalOf(err)
	switch {
	case left != nil:
		return left
	case refused && !pagefiles.WrittenAnyway(err):
		// The pages moved: said with that, and as a conflict, a Not Found too.
		said := msgMakePrivateEmptyNotEnded.With(mk.to, mk.space.Title)
		if noFile {
			said = msgMakePrivateNotEnded.With(mk.to)
		}
		return refusal.RefuseSaid(refusal.RefusedConflict, msgStoppedWhy.With(said, re.Text()))
	case err != nil && !pagefiles.WrittenAnyway(err) && noFile:
		return pagefiles.WriteFailed(msgMakePrivateNotEnded.With(mk.to).String(), err)
	case err != nil && !pagefiles.WrittenAnyway(err):
		return pagefiles.WriteFailed(msgMakePrivateEmptyNotEnded.With(mk.to, mk.space.Title).String(), err)
	case noFile:
		return pagefiles.WriteFailed(msgMakePrivateNoFile.With(mk.to, mk.space.Name).String(), stop)
	}
	return stop // what didn't commit after the last list moved
}

// endEmptyMadePrivate: mk's made space, found empty of tasks (endMadePrivate),
// ended (endSpace) once its checks pass (planSpaceEnd): what no page took
// along is deleted with it, its uploads too (kept in git), which nothing
// restores, its _tasks/ kept; its name stays taken, its file saying
// ended = private, so it is never restored (EndedPrivate). left: nothing
// is written or deleted, since the end's own count finds a list or task
// after all (one written in since the task lock was let go), which it
// would close for good (madePrivateLeft), or its folder holds a file, an
// upload too, that git doesn't keep as it is (makePrivateUnkept); err:
// the end's refusal or failure. The checks and that count come before
// the sweep: a refusal deletes nothing.
func (sps *Spaces) endEmptyMadePrivate(user access.Asker, mk makePrivate, path string, stop error) (left, err error) {
	_, _, others := sps.FolderHolds(mk.from)
	if unkept := sps.makePrivateUnkept(user, mk, others, true); unkept != nil {
		return unkeptStopped(unkept, stop), nil
	}
	end, err := sps.planSpaceEnd(user, mk.space.Name, SpacePagesDelete, "", "")
	if err != nil {
		return nil, err
	}
	if end.held.Any() {
		return madePrivateLeft(mk, end.held, stop), nil
	}
	swept, err := sps.deletePlaceFolder(user, mk.from, end.paths, commitwords.SpacePagesDeleted.Say(mk.space.Name), false)
	if err != nil {
		return nil, err
	}
	end.pages = "" // deleted above
	_, err = sps.endSpace(user, end, func(edit people.SpaceEdit) error {
		return sps.EditHeldSpaceFile(path, user.Name, mk.space.Name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
			edit(f, was, line)
			f.Set("", "ended", people.EndedPrivate) // never restored: its past stays user's (EndedPrivate)
		})
	})
	return nil, content.ErrOrElse(err, swept)
}

// unkeptStopped: the refusal unkept of ending mk's made space after its
// pages moved (makePrivateUnkept), with why the lists' moves stopped
// (stop) as the other answers then say it: a refusal's words with it,
// else what failed (a list's move not committed, the private space's
// file not written) after it.
func unkeptStopped(unkept, stop error) error {
	re, _ := refusal.RefusalOf(unkept)
	if why, ok := refusal.RefusalOf(stop); ok {
		return refusal.RefuseSaid(refusal.RefusedConflict, msgStoppedWhy.With(re.Said, why.Text()))
	}
	if stop != nil {
		return pagefiles.WriteFailed(re.Text(), stop)
	}
	return unkept
}

// madePrivateLeft: the refusal of ending mk's made space while its task
// folder holds lists or tasks (held), naming the lists (else counting the
// tasks), with why the lists' moves stopped (stop) where that is a refusal.
func madePrivateLeft(mk makePrivate, held access.OwnerHeld, stop error) error {
	what := history.Counted(held.Tasks, "task", "tasks")
	if len(held.Lists) > 0 {
		what = hashNames(slices.Sorted(slices.Values(held.Lists))).String()
	}
	left := msgMakePrivateListsLeft.With(mk.to, mk.space.Title, what)
	if re, ok := refusal.RefusalOf(stop); ok {
		left = msgStoppedWhy.With(left, re.Text())
	}
	return refusal.RefuseSaid(refusal.RefusedConflict, left)
}

// hashNames: list names in a row, each with its mark ("#a, #b"), as
// questions and stops name the lists a space holds or carries.
func hashNames(names []string) tasksyntax.NameList {
	var refs []string
	for _, n := range names {
		refs = append(refs, commitwords.ListMark+n)
	}
	return tasksyntax.NameList(strings.Join(refs, ", "))
}
