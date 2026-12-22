// Package reformat: the format step's pure parts (design-6c): the plan
// that says where each path of a wiki in the old layout (place.OneStore)
// goes in the new one (place.SpaceStores), and the rewrites of texts and
// state files made by it. It reads no tree itself: the command
// (go/format.go) hands it the settings and the old head's files.
package reformat

import (
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// Refusal: one reason the format refuses a wiki before it writes: Word,
// stable for a caller (design-6c section 9: reserved, collision,
// no-users, space, rename), and the text that names what refuses.
type Refusal struct {
	Word, Text string
}

// Error: the refusal as the command prints it after "refused: ", its
// word first.
func (r Refusal) Error() string { return r.Word + ": " + r.Text }

// Refused: every reason a plan refuses, in the order found; its error
// is one reason a line.
type Refused []Refusal

// Error: every refusal, one a line, as Refusal.Error says it.
func (rs Refused) Error() string {
	lines := make([]string, len(rs))
	for i, r := range rs {
		lines[i] = r.Error()
	}
	return strings.Join(lines, "\n")
}

// Space: a row of the spaces table: a space of the wiki, its folder in
// the old layout as Zonewiki spells it ("" the main space's,
// spaces/dev, spaces/~/alice, spaces/~/alice/journal), whose it is as
// the old layout reads it (before any rename) and its store's key in
// the new one (main, dev, ~/alice/home, ~/alice/journal), and whether
// the run renames it (its Key then the new name's).
type Space struct {
	Old     string
	Place   place.Place
	Key     string
	Renamed bool
}

// Plan: where each path of the wiki goes: the spaces table (by Key,
// A–Z), the old head's files no space keeps (Orphans: kept in the
// archive alone), and 0.7's top folders laid out under main (Former,
// for the report). Made by NewPlan, never changed.
type Plan struct {
	Spaces   []Space
	Orphans  []string
	Former   []string
	old      map[string]bool // the old head's files, as NewPlan was handed them (OldFile)
	new      map[string]bool // where Moved lays out each of them (newFile)
	dirs     map[string]bool // the folders of the old head's files ("" the top; oldDir)
	settings *people.Settings
	renames  map[string]string
}

// NewPlan: the plan for the wiki with the settings s (store.SettingsIn,
// with its spaces' files), the old head's files rels (slash-separated,
// relative to the wiki, as git ls-files names them) and the run's
// renames (a made space's name, or ~<user>/<name> for a private space,
// to its new name). Refused, with every reason, for a wiki with no
// users (O7: until 6e), a space's file or folder that can't be read
// (never read as no space), a space whose name the new layout keeps
// (place.ReservedSpaceNames) without a rename, a rename of no space or
// to a name no space may have, and two old folders or spaces that give
// one key (spaces/Dev and spaces/dev; a rename onto a space).
func NewPlan(s *people.Settings, rels []string, renames map[string]string) (*Plan, error) {
	if s == nil || len(s.Users) == 0 {
		return nil, Refused{{"no-users", "the wiki has no users, and it can't be formatted without one: restore its settings file (" + people.ConfigName() + ") from a backup"}}
	}
	pl := &Plan{settings: s, renames: renames, old: map[string]bool{}, new: map[string]bool{}, dirs: map[string]bool{"": true}}
	for _, rel := range rels {
		pl.old[rel] = true
		for dir := path.Dir(rel); dir != "." && !pl.dirs[dir]; dir = path.Dir(dir) {
			pl.dirs[dir] = true
		}
	}
	var refused Refused
	for _, file := range access.SpaceFilesUnread(s) {
		refused = append(refused, Refusal{"space", file + " can't be read: fix it by hand first, so that nothing it says is lost and no space is read as none"})
	}
	places := pl.spacesOf(rels)
	refused = append(refused, pl.checkRenames(places)...)
	refused = append(refused, pl.table(places)...)
	refused = append(refused, pl.layOut(rels)...)
	if len(refused) > 0 {
		return nil, refused
	}
	return pl, nil
}

// spacesOf: every space of the wiki: those the settings keep
// (access.SpacesKept) and each made space only a folder of rels names
// (one without its file is that space's, as the old layout reads it),
// each once.
func (pl *Plan) spacesOf(rels []string) []place.Place {
	places := access.SpacesKept(pl.settings)
	for _, rel := range rels {
		if p := access.OneStorePlaceOf(pl.settings, rel); p.Kind == place.OfSpace && !slices.Contains(places, p) {
			places = append(places, p)
		}
	}
	return places
}

// checkRenames: what is wrong with the run's renames: one that names no
// space of places, or a new name no such space may have (a reserved
// one among them).
func (pl *Plan) checkRenames(places []place.Place) Refused {
	var refused Refused
	for _, old := range slices.Sorted(maps.Keys(pl.renames)) {
		i := slices.IndexFunc(places, func(p place.Place) bool { return renameKey(p) == old })
		switch {
		case pl.renames[old] == "":
			refused = append(refused, Refusal{"rename", "--rename " + old + "=: no new name"})
		case i < 0:
			refused = append(refused, Refusal{"rename", "--rename " + old + "=" + pl.renames[old] + ": the wiki has no such space"})
		case reserved(pl.renamed(places[i])) || !nameable(pl.renamed(places[i])):
			refused = append(refused, Refusal{"rename", "--rename " + old + "=" + pl.renames[old] + ": no space may be called so"})
		}
	}
	return refused
}

// table: the spaces table of places, and what refuses it: a space
// whose name is reserved and not renamed, and a key, renamed or not, that
// is another's, case folded: the stores' folders sit side by side at the
// root (the main space's main among them), and a file system that folds
// case would take two such for one. What else the new root holds (.zone,
// .zone-format) no key can be: SpaceStores has no folder for a name
// with a dot or a capital (key). The main space's folders and the rest
// the switch moves into the archive are gone from the root by then: no
// key is held against them.
func (pl *Plan) table(places []place.Place) Refused {
	var refused Refused
	byKey := map[string]Space{} // by the key, case folded
	for _, p := range places {
		old := place.OneStore.LinkedFolder(p)        // "" for everyone's: the old layout's main folder
		if old == "" && p.Kind != place.OfEveryone { // a kind SpacesKept doesn't yield today: never read as the main space's folder
			refused = append(refused, Refusal{"space", "a space of kind " + strconv.Itoa(int(p.Kind)) + " (" + p.Name + ") has no folder of the old layout: the format can't tell what it holds"})
			continue
		}
		if reserved(p) && pl.renames[renameKey(p)] == "" {
			refused = append(refused, Refusal{"reserved", old + ": the new layout keeps its name; name a new one: --rename " + renameKey(p) + "=<name>"})
			continue
		}
		key, ok := pl.key(p)
		if !ok {
			continue // a rename checkRenames refused
		}
		if was, taken := byKey[strings.ToLower(key)]; taken {
			refused = append(refused, Refusal{"collision", was.Old + " and " + old + " would both be " + key})
			continue
		}
		byKey[strings.ToLower(key)] = Space{Old: old, Place: p, Key: key, Renamed: pl.renames[renameKey(p)] != ""}
	}
	for _, key := range slices.Sorted(maps.Keys(byKey)) {
		pl.Spaces = append(pl.Spaces, byKey[key])
	}
	return refused
}

// layOut: the orphans and 0.7's folders of rels, and what refuses: two
// spellings of one space's folder (spaces/Dev/x and spaces/dev/y, which
// the old layout reads as one folder in any case), each pair once.
func (pl *Plan) layOut(rels []string) Refused {
	var refused Refused
	spelled := map[string]string{} // a key → the first spelling of its old folder met
	told := map[string]bool{}
	for _, rel := range slices.Sorted(slices.Values(rels)) {
		key, folder, rest, ok := pl.moved(rel)
		if !ok {
			pl.Orphans = append(pl.Orphans, rel)
			continue
		}
		pl.new[key+"/"+rest] = true
		top, _, _ := strings.Cut(rel, "/")
		if folder == "" && strings.Contains(rel, "/") && (top == place.FormerUsersFolder() || top == place.FormerGroupsFolder()) && !slices.Contains(pl.Former, top) {
			pl.Former = append(pl.Former, top)
		}
		was, met := spelled[key]
		switch {
		case !met:
			spelled[key] = folder
		case was != folder && !told[was+"\x00"+folder]:
			told[was+"\x00"+folder] = true
			refused = append(refused, Refusal{"collision", was + " and " + folder + " are one folder in the old layout and would both be " + key})
		}
	}
	return refused
}

// OldFile: rel (slash-separated, relative to the wiki, as spelled) is a
// file of the old head the plan was made from: what a link's old side is
// resolved against (6c2) before it is rewritten.
func (pl *Plan) OldFile(rel string) bool { return pl.old[rel] }

// holdsSpace: the old folder (cleaned) holds another space's folder
// below it (spaces/~/alice holds spaces/~/alice/journal), its names
// folded as the old layout reads them: no one folder of the new layout.
func (pl *Plan) holdsSpace(folder string) bool {
	if folder == "" {
		return len(pl.Spaces) > 1 // the top holds spaces/
	}
	for _, sp := range pl.Spaces {
		if sp.Old != "" && strings.HasPrefix(strings.ToLower(sp.Old), strings.ToLower(folder)+"/") {
			return true
		}
	}
	return false
}

// oldDir: folder (cleaned, "" the top) holds a file of the old head, as
// spelled.
func (pl *Plan) oldDir(folder string) bool { return pl.dirs[folder] }

// newFile: rel (as the new layout spells it) is where Moved lays out a
// file of the old head: what a link's new side is resolved against.
func (pl *Plan) newFile(rel string) bool { return pl.new[rel] }

// Moved: where the old rel (slash-separated, relative to the wiki) goes
// in the new layout: the store's key of the space the old layout reads
// it in (access.OneStorePlaceOf: cleaned, its folders' names folded,
// renamed as the run says) and the rest of the rel as it is; false for
// an orphan (no one's: in spaces/ in no space's folder, a removed
// user's, spaces itself, a space not in the table: one ended, with
// neither its file nor a folder left) and for a rel that leaves the wiki or is none.
// Any rel, there or not.
func (pl *Plan) Moved(oldRel string) (string, bool) {
	key, _, rest, ok := pl.moved(oldRel)
	if !ok {
		return "", false
	}
	return key + "/" + rest, true
}

// moved: Moved's key and rest, and the old folder as rel spells it
// (cleaned, its case as written).
func (pl *Plan) moved(rel string) (key, folder, rest string, ok bool) {
	clean := path.Clean(rel)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", "", "", false
	}
	p := access.OneStorePlaceOf(pl.settings, clean)
	depth := 0 // how many names of the rel its space's old folder has
	switch {
	case p.Kind == place.OfSpace:
		depth = 2
	case p.Kind == place.OfUser && p.Space == "":
		depth = 3
	case p.Kind == place.OfUser:
		depth = 4
	case p.Kind != place.OfEveryone:
		return "", "", "", false
	}
	if key, ok = pl.key(p); !ok || !slices.ContainsFunc(pl.Spaces, func(s Space) bool { return s.Key == key }) {
		return "", "", "", false // no store, or a space the table doesn't have (one ended, its file and folder gone)
	}
	names := strings.SplitN(clean, "/", depth+1)
	if len(names) <= depth {
		return "", "", "", false
	}
	return key, strings.Join(names[:depth], "/"), names[depth], true
}

// key: the store's key of the space p under the new layout, renamed as
// the run says; false where SpaceStores has no folder for it (a space
// spaces, a private space home). Not what stops a reserved name: groups
// and home have keys; table refuses those not renamed.
func (pl *Plan) key(p place.Place) (string, bool) {
	return place.SpaceStores.Folder(pl.renamed(p))
}

// renamed: p with the new name the run gives it, else as it is (an
// empty new name is none: checkRenames refuses it).
func (pl *Plan) renamed(p place.Place) place.Place {
	to := pl.renames[renameKey(p)]
	switch {
	case renameKey(p) == "" || to == "":
	case p.Kind == place.OfSpace:
		p.Name = to
	default:
		p.Space = to
	}
	return p
}

// renamedNames: how a run's rename names the space sp, as its file's
// name in .zone/spaces/ (renameKey), before the run and after; whether
// it is a made space (a connection's limit names it).
func (pl *Plan) renamedNames(sp Space) (from, to string, made bool) {
	return renameKey(sp.Place), renameKey(pl.renamed(sp.Place)), sp.Place.Kind == place.OfSpace
}

// renameKey: how a run's rename names the space p, as its file's name
// in .zone/spaces/ does: dev, ~alice/journal; "" for any other place.
func renameKey(p place.Place) string {
	switch {
	case p.Kind == place.OfSpace:
		return p.Name
	case p.Kind == place.OfUser && p.Space != "":
		return place.UserMark + p.Name + "/" + p.Space
	}
	return ""
}

// reserved: p is a space whose name the new layout keeps for itself.
func reserved(p place.Place) bool {
	switch {
	case p.Kind == place.OfSpace:
		return slices.Contains(place.ReservedSpaceNames, p.Name)
	case p.Kind == place.OfUser && p.Space != "":
		return slices.Contains(place.ReservedPrivateSpaceNames, p.Space)
	}
	return false
}

// nameable: p's name is one a space of its kind may have.
func nameable(p place.Place) bool {
	if p.Kind == place.OfSpace {
		return place.SpaceName(p.Name)
	}
	return place.PrivateSpaceName(p.Space)
}
