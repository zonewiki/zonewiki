// The name of a made space: which names it can have (SpaceNameOf,
// newSpaceNameOf), and which are taken, for good (SpaceNameTaken): what is
// asked before one is made (spacemake.go) or adopted (spaceadopt.go).
// Whatever can't be read takes the name. Why a name is never given out
// again is said in spaceops.go.

package spaces

import (
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
)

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
