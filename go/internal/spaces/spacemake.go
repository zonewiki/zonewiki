// Making a space (docs/spec/users.md, Making and managing a space), by a
// user (MakeSpaceOp) and by the host for zonewiki space add
// (MakeSpaceOnHost): its file, checked and written under the file's lock
// (writeNewSpace), and the home a space or a group gets later, at a first
// visit. Which names it can have is spacename.go's, what its list may hold
// spacemembers.go's. What holds for every space operation is said in
// spaceops.go.

package spaces

import (
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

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

// MakeSpaceOnHost makes the space nameText for zonewiki space add, by the
// host: with the entries, one of which owns (a space keeps an owner), each
// naming a user or group there is; refused for a name no space can have,
// or one that is taken (SpaceNameTaken), and while the spaces' files can't
// be listed (spaceFilesAwayOnHost).
func (sps *Spaces) MakeSpaceOnHost(nameText string, entries []people.SpaceEntry) (string, error) {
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
	if sps.SpaceNameTaken(name) {
		return "", refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, name)
	}
	return name, sps.writeNewSpace("", name, "", entries, nil)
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
