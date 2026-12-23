// Which place a path is, with the wiki's users and spaces (docs/spec/users.md):
// each space is a folder (place.StoreOf's stores): main/ is everyone's,
// <name>/ a made space's (which whoever its file's member list takes in
// sees: a group's folder is the space of its name), ~/<user>/home/ one
// user's, which only that user sees, and ~/<user>/<name>/ their private
// space of that name. A path is read as spelled, and what is in no store's
// folder, or in one of no user or space there is, is no one's, never the
// main space's. A wiki not named yet has no users: what is in ~/ is no
// one's there. What a place is, its kinds and where it keeps
// what is its, which doesn't depend on the wiki, are package place's (Place,
// StoreLayout.Folder, UserFolder, SpaceFolder …; Place and PlaceKind under the
// wiki's names in placealias.go); here a place is found for a path, an
// owner or a folder (PlaceOf, PlaceAt, OwnerPlace, HistoryPlaceOf), with
// what the wiki's settings and its folders on disk say. Nothing in this
// file takes an asker (TestAPlaceIsWhatItIsWhoeverAsks): who is in a place
// is membership.go's, who may see and change what is kept there access.go's.
//
// Where a place is kept is said here and in package place and nowhere
// else: in the server's Go code no place's folder is put together outside
// them, and a path into one starts from the folder they give (the
// templates' texts and the browser's code spell the names themselves).
// Elsewhere code asks for a place's folder (Layout().Folder, UserFolder,
// SpaceFolder, OwnerFolder for the task store; PrivateFolder in
// membership.go for an asker's own), whether a path is in a user's or a
// group's folder (InUserFolder, InSpaceFolder), and for the name of the
// folder of them all where it lists it or names it in a message
// (SpacesFolder); the patterns that spell such a path in a text are there
// and here. The routes are spelled where they are registered (/private,
// /groups/{group}, the uploads'), not built from these.
//
// This file, package place, membership.go and placewords.go are where a
// place's kind and name are read, and a place is made with its fields only
// in the first three: access.go and the rest of the server's Go code ask
// the place what they want to know, get a place from PlaceOf, PlaceAt,
// OwnerPlace, PlaceOfTask or Everyone() (HistoryPlaceOf for what the
// history holds), and say a place in words or marks with a function of
// placewords.go (access_guard_test.go).

package access

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// SpacesFolderKey: the watch key is spaces/ itself (in any case) or
// spaces/~/: no one's place, whose watch lists only what its user sees
// below it. A watch key is spelled as an address is (spaces/…), not as
// the folders lie.
func SpacesFolderKey(key string) bool {
	folder, ok := strings.CutSuffix(key, "/")
	dir, rest, below := strings.Cut(folder, "/")
	return ok && strings.EqualFold(dir, place.SpacesDir) && (!below || rest == place.UserMark)
}

// mainPagesScope: the store's scope of the main space's pages
// (WalkMainPages): main's folder (MainFolder), nothing beside it.
func (ac *Access) mainPagesScope() storage.Scope { return storage.Under(ac.Layout().MainFolder()) }

// holdsFolders: rel (slash-separated) is a folder that holds places'
// folders and is no place itself, where what is put straight in it is no
// one's, so no folder a page may be put in, but walked, watched and listed
// for the places below it: as spelled, the wiki's top (""), ~ and
// ~/<user>, a name UserNameRE takes ("~/Alice" holds no store StoreOf
// reads, so it is no such folder).
func (ac *Access) holdsFolders(rel string) bool {
	user, mine := strings.CutPrefix(rel, place.UserMark+"/")
	return rel == "" || rel == place.UserMark || mine && place.UserNameRE.MatchString(user)
}

// SpaceTopByName: folder is a space's own folder or one above it by its
// names alone, as spelled: a folder that holds stores (holdsFolders: "",
// ~, ~/<user>) or a store's own folder (main, dev, ~/alice/home,
// ~/alice/journal: a key place.StoreOf reads back). Not by PlaceOf, which
// takes a folder of no user for no one's: so what a door answers of it
// (Move folder…'s refusal, SpaceTop) is alike whether the space or user is
// there or not.
func (ac *Access) SpaceTopByName(folder string) bool {
	key, _, ok := place.StoreOf(ac.Layout(), folder+"/x")
	return ac.holdsFolders(folder) || ok && key == folder
}

// privateTop: folder is a private space's own folder as PlaceOf finds
// the space (PlaceAt): ~/<user>/<name> exactly as spelled.
func (ac *Access) privateTop(folder string) bool {
	p := ac.PlaceOf(folder + "/x")
	return p.Space != "" && ac.Layout().LinkedFolder(p) == folder
}

// taskFilesOwner: whose folder the files of the task id are kept in: the
// task's owner; for an id no task has, its dialog's uploader's own space
// (ClaimUnsaved), where the files a new task's dialog sends wait for the
// task and are committed as theirs alone; else the main space's (a task
// deleted for good there). ok false while a task file can't be read
// (FindStrict's error) and none that can has the task: it may be in the
// one that can't, so whose they are can't be told, and they are no one's;
// nor while the uploads' records can't be (UnsavedBy); nor while the task
// store keeps some owner's files elsewhere than the layout's folder of
// that owner (taskStoreOnLayout): an absent task there would read as a
// free id, its files main's.
func (ac *Access) taskFilesOwner(id string) (owner Owner, ok bool) {
	if !ac.taskStoreOnLayout() {
		return Owner{}, false
	}
	t, err := ac.TaskFiles.FindStrict(id)
	switch {
	case err != nil:
		return Owner{}, false
	case t != nil && t.ID == id:
		return ac.taskOwnerOnLayout(t.Owner)
	}
	by, err := ac.UnsavedBy(id)
	if err != nil {
		return Owner{}, false
	}
	if by != "" {
		return ac.taskOwnerOnLayout(taskmodel.UserOwner(by))
	}
	return taskmodel.SharedOwner(), true
}

// taskStoreOnLayout: the task store's folder of every owner it reads
// (EveryOwner) is the layout's (OwnerFolder), so a task missing from its
// files is missing from the wiki.
func (ac *Access) taskStoreOnLayout() bool {
	l := ac.Layout()
	for _, o := range ac.TaskFiles.EveryOwner() {
		if ac.TaskFiles.Folder(o) != l.OwnerFolder(o) {
			return false
		}
	}
	return true
}

// taskOwnerOnLayout: owner, ok false where the task store's folder of it
// is not the layout's.
func (ac *Access) taskOwnerOnLayout(owner Owner) (Owner, bool) {
	if ac.TaskFiles.Folder(owner) != ac.Layout().OwnerFolder(owner) {
		return Owner{}, false
	}
	return owner, true
}

// KeptFolder: where the uploads of p are on disk, relative to the wiki:
// a page's place's as uploads says; a task's (PlaceOfTask) in the
// folder of the task's space (taskFilesOwner), whose address uploads
// keeps. ok false for no one's, which keeps none, for a task whose id is
// no folder's name (place.TaskFolderRE: "../lists" would name a list's
// folder, whose task files the file rule takes), and while whose a task's
// files are can't be told (taskFilesOwner).
func (ac *Access) KeptFolder(p place.Place) (string, bool) {
	l := ac.Layout()
	if p.Kind == place.OfTask {
		if !place.TaskFolderRE.MatchString(p.Name) {
			return "", false
		}
		owner, ok := ac.taskFilesOwner(p.Name)
		folder, kept := taskFilesKept(l, owner, p.Name)
		return folder, ok && kept
	}
	return l.Uploads(p)
}

// taskFilesKept: the folder of the uploads of the task id of owner under
// l (TaskFilesFolder's _assets); ok false for an id that is no folder's
// name, and for an owner no store keeps (OwnerFolder's NoOwnersFolder: the
// visitor's, a private space home's), which keeps none: never
// spaces/~/_tasks/files/<id>.
func taskFilesKept(l place.StoreLayout, owner Owner, id string) (string, bool) {
	folder, named := l.TaskFilesFolder(owner, id)
	if l.OwnerFolder(owner) == place.NoOwnersFolder {
		return "", false
	}
	return folder + "/_assets", named
}

// TaskFolderAnywhere: some space's folder holds files of the task id's
// (anything at all under _tasks/files/<id> in a store's folder, not
// only the uploads in its _assets the store serves: a file beside
// _assets, in a folder in it, a dot file), as the file system spells it:
// an id whose files are there, a deleted task's among them; and where the
// folders can't be listed (TaskFilesFolders' error), where what is under
// one can't all be seen or is a link (the store's Entries: any entry, a
// link among them, or an error, a Skipped too) and where <id> itself is
// reached through a link (Entries leaves out its scope's own folder; the
// store's List of its _assets fails there): anything but "nothing there".
// So does a store that the table loses while its folders are asked, back
// again or not: its files may have moved with their space. Not told: a
// folder being renamed that the table still has when the walk ends (the
// moment before DropSpaceRepo).
func (ac *Access) TaskFolderAnywhere(id string) bool {
	held, err := ac.TaskFolderHolds(id)
	return err != nil || held
}

// TaskFolderHolds: TaskFolderAnywhere, with what can't be told apart: an
// error where a folder couldn't be looked into before one was found that
// holds something.
func (ac *Access) TaskFolderHolds(id string) (bool, error) {
	return ac.taskFolderHolds(ac.FileStore(), id)
}

// taskFolderHolds: TaskFolderHolds, asked of files, the wiki's. All
// of it is asked within one walk over the stores, which fails where one
// that was listed as it began isn't as it ends (router.ErrGone): files
// alone answers "nothing there" for a folder in no store.
func (ac *Access) taskFolderHolds(files storage.Files, id string) (held bool, err error) {
	asked := false
	err = ac.HistoriesIn(storage.LogAsk{In: storage.Whole()}, func(storage.History) error {
		if asked {
			return nil
		}
		asked = true
		var err error
		held, err = ac.taskFolderHeld(files, id)
		return err
	})
	return held, err
}

// taskFolderHeld: one of the folders of tasks' files holds something of
// the task id's; an error where one can't say (TaskFolderHolds).
func (ac *Access) taskFolderHeld(files storage.Files, id string) (bool, error) {
	folders, err := ac.TaskFilesFolders()
	if err != nil {
		return false, err
	}
	for _, folder := range folders {
		held := false
		err := files.Entries(context.Background(), storage.Under(folder+"/"+id), func(storage.Entry) bool {
			held = true
			return false
		})
		if err != nil || held {
			return held, err
		}
		if _, err := files.List(context.Background(), folder+"/"+id+"/_assets"); err != nil {
			return false, err
		}
	}
	return false, nil
}

// TaskFilesFolders: every space's folder of tasks' files there may be,
// relative to the wiki: <key>/_tasks/files of each store's folder that
// holds something (foldersOnDisk: main, dev, ~/alice/home,
// ~/alice/journal), main's whether or not it holds a file (a link alone in
// it is none, and hides nothing), none at the top. With an error where
// those can't be listed (those found so far then). A store a rescan
// dropped from the table (a space without its file, a user removed) is not
// among them, nor its task files.
func (ac *Access) TaskFilesFolders() ([]string, error) {
	folders, err := ac.foldersOnDisk()
	if !slices.Contains(folders, place.MainSpaceName) {
		folders = append(folders, place.MainSpaceName)
		slices.Sort(folders)
	}
	var out []string
	for _, folder := range folders {
		out = append(out, folder+"/"+place.TaskFilesDir)
	}
	return out, err
}

// foldersOnDisk: the folders of the stores that hold a file (a folder
// holding nothing holds no task's files), relative to the wiki, whoever's
// they are or not, through the router's Folders alone, never the disk
// (StrayPrivate's StoreFoldersOnDisk): main and the made spaces' at the
// top, and in ~ each user's folder's spaces (~/alice/home,
// ~/alice/journal), A–Z, as spelled. A name there that is no store's
// folder (StoreOf's key) is left out; a store a rescan dropped from the
// table is not seen, and could not be read through the router anyway. Any
// listing's error is the error, with what was found: never "none".
func (ac *Access) foldersOnDisk() ([]string, error) {
	var out []string
	err := ac.listFolders("", func(folder string) error {
		if folder != place.UserMark {
			out = appendStoreFolder(out, folder)
			return nil
		}
		return ac.listFolders(folder, func(user string) error {
			return ac.listFolders(user, func(space string) error {
				out = appendStoreFolder(out, space)
				return nil
			})
		})
	})
	slices.Sort(out)
	return out, err
}

// errNoLayout: a listing of places' folders under a layout that is
// neither OneStore nor SpaceStores, which knows none: never "none"
// (StraySpaces).
var errNoLayout = errors.New("the wiki's layout of stores is none known: its folders can't be listed")

// appendStoreFolder: out with folder where it is a store's folder
// (StoreOf reads it back as its key).
func appendStoreFolder(out []string, folder string) []string {
	if key, _, ok := place.StoreOf(place.SpaceStores, folder+"/x"); ok && key == folder {
		return append(out, folder)
	}
	return out
}

// listFolders: each folder the router's Folders lists directly in
// under handed to each, A–Z; the listing's error, or the first each
// returns, ends it and is the error (with "under/ can't be listed").
func (ac *Access) listFolders(under string, each func(string) error) error {
	folders, err := ac.wikiPages().Folders(context.Background(), under)
	if err != nil {
		return fmt.Errorf("%s can't be listed: %w", cmp.Or(under, "the wiki's top"), err)
	}
	slices.Sort(folders)
	for _, f := range folders {
		if err := each(f); err != nil {
			return err
		}
	}
	return nil
}

// PlaceOf: the place of the page slug, or of the file rel (slash-separated,
// relative to the wiki), as SpaceStoresPlaceOf reads it with the settings
// of the time, the wiki's guide (AGENTS.md and what it pulls in) apart
// (OfGuide). A made space's folder is its space's whether or not its list
// takes anyone in, or there is a file of it: so what is shared never
// depends on who is in which space, and emptying a list publishes nothing.
// The users' folders are in ~/, a name no space has, so alice/ is the
// space alice's, never the user's. No rel is cleaned and no case folded:
// "Main/x" and "main//x" are no one's.
func (ac *Access) PlaceOf(rel string) place.Place { return ac.placeOf(rel, true) }

// placeApart: the place of the page slug as PlaceOf says it but for the
// wiki's guide's pulls (WikiGuidePulls): where the page is kept by its
// path, a page of the main space's folder the main space's whether or not
// a line "@page.md" of the guide pulls it in (GuidePullsRefused).
func (ac *Access) placeApart(slug string) place.Place { return ac.placeOf(slug, false) }

// PlaceIn: the place of what is kept in folder ("" the wiki's top), a part
// of the wiki (EveryPart) or a folder in one: what is asked of a folder,
// never PlaceOf of a page made up in it, as the wiki's guide may pull in
// the page of that very name, which every user reads, the folder not.
func (ac *Access) PlaceIn(folder string) place.Place {
	if folder == "" {
		return ac.placeApart("page")
	}
	return ac.placeApart(folder + "/page") // not cleaned: an unclean one is no one's
}

// placeOf: PlaceOf, the wiki's guide's pulls counted or not (pulls).
func (ac *Access) placeOf(rel string, pulls bool) place.Place {
	return ac.placeOfSpaced(ac.Settings(), rel, pulls)
}

// placeOfSpaced: placeOf (design-R7 section 2): SpaceStoresPlaceOf's
// reading under the settings s, but for a page of
// main's that is the wiki's guide's (wikiGuide, its pulls counted or not).
// s: the settings of the time (placeOf), or those a judgement was put
// under (storePlace).
func (ac *Access) placeOfSpaced(s *people.Settings, rel string, pulls bool) place.Place {
	p := SpaceStoresPlaceOf(s, rel)
	if p.Kind != place.OfEveryone {
		return p
	}
	_, inner, _ := place.SpacedStore(rel)
	dir, _, found := strings.Cut(inner, "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md")
	}
	if ac.wikiGuide(rel, dir, found, pulls) { // the pulls by their paths from the wiki (pulledSlugs)
		return place.Place{Kind: place.OfGuide}
	}
	return p
}

// SpaceStoresPlaceOf: the place of rel as PlaceOf reads it with the
// settings s, but for the wiki's guide, which it reads as the main space's
// (Everyone): the rel read as spelled, somebody's only where it is clean and in a store
// (spacedStore), the place then the store's owner's (FolderOwner of its
// key): main's everyone's, a made space's that space's, ~/<user>/home a
// user's personal space, ~/<user>/<name> a private space where the book
// has its file and it isn't closed. Every failed step answers no one's, never main's:
// settings nil (not loaded), an unclean rel ("main//x", "dev/../main/x"),
// one at the top or in no store's folder ("x", "main", "spaces/…",
// "_tasks/…"), a folded case ("Dev/x", "MAIN/x", "~/Alice/…": no case is
// folded, the router opens no store for Dev), a user s doesn't have, a
// private space without its file, closed, or with a file that can't be
// read. Free of
// an Access, so that the format (internal/reformat) reads the new layout
// with the very reading of a running wiki.
func SpaceStoresPlaceOf(s *people.Settings, rel string) place.Place {
	key, _, ok := place.SpacedStore(rel)
	if s == nil || !ok {
		return place.Place{Kind: place.OfNoOne}
	}
	owner, ok := place.SpaceStores.FolderOwner(key)
	if !ok { // no owner's key: no one's, never main's
		return place.Place{Kind: place.OfNoOne}
	}
	u, user := owner.User()
	space, private := owner.Space()
	g, group := owner.Group()
	switch {
	case owner.Shared():
		return place.Everyone()
	case group:
		return SpacePlace(g)
	case user && s.Users[u] != nil && !private:
		return place.Place{Kind: place.OfUser, Name: u}
	case user && s.Users[u] != nil && s.Spaces().PrivateSpace(u, space):
		return place.Place{Kind: place.OfUser, Name: u, Space: space}
	}
	return place.Place{Kind: place.OfNoOne}
}

// mayBeMains: the page file (slash-separated, from the wiki, with .md),
// in its place p, may be one the wiki's guide pulls in, as far as a
// failed reading of it refuses a write (writesUnread): where it may pull
// one in (guidePullable), and every file not shown to lie in a someone's
// store: unclean (main/a/../notes.md, main//notes.md), or of no one's
// place (Main/notes.md, which a volume that folds reads as main's). So it
// fails closed by itself, never only because PlaceOf reads such a file as
// no one's.
func mayBeMains(l place.StoreLayout, file string, p place.Place) bool {
	_, _, ok := place.SpacedStore(file)
	return !ok || p.Kind == place.OfNoOne || guidePullable(l, file)
}

// SpacesKept: the spaces the settings s keep, whatever lies on disk: the
// main space, each user's personal space, each made space with a file
// (one that can't be read too) and each private space of a user s has
// whose file s's space book reads, a closed one too (PrivateKeptNames); A–Z within each. A made
// space's folder without a file is that space's too (SpacePlace), which
// only the tree tells. None for nil settings.
func SpacesKept(s *people.Settings) []place.Place {
	if s == nil {
		return nil
	}
	out := []place.Place{place.Everyone()}
	users := slices.Sorted(maps.Keys(s.Users))
	for _, u := range users {
		out = append(out, place.Place{Kind: place.OfUser, Name: u})
	}
	for _, name := range s.Spaces().Names() {
		out = append(out, SpacePlace(name))
	}
	for _, u := range users {
		for _, name := range s.Spaces().PrivateKeptNames(u) {
			out = append(out, place.Place{Kind: place.OfUser, Name: u, Space: name})
		}
	}
	return out
}

// SpaceFilesUnread: the spaces' files and folders s's space book holds as
// there but couldn't read (relative to the wiki, A–Z), where a reader that
// may not guess (the format) refuses, never reading such a space as none.
func SpaceFilesUnread(s *people.Settings) []string {
	if s == nil {
		return nil
	}
	return s.Spaces().Unreadable()
}

// wikiGuide: the path clean (its path from the wiki, as spelled and clean;
// dir its first name in
// the main space's folder, without .md where it is all of it, found: there
// is more) in the main space's folder is the wiki's guide: the page wiki-guide or a guide's file (AGENTS.md,
// CLAUDE.md) at the top, in any case, as guidePage takes them, or a page
// they pull in (WikiGuidePulls) as it is spelled, where pulls.
func (ac *Access) wikiGuide(clean, dir string, found, pulls bool) bool {
	if !found && (strings.EqualFold(dir, GuideSlug) || GuideFiles[strings.ToLower(dir)+".md"]) {
		return true
	}
	return pulls && ac.Cfg != nil && ac.WikiGuidePulls()[strings.TrimSuffix(clean, ".md")]
}

// inMainFolder: rel (slash-separated, cleaned, relative to the wiki) lies
// in the main space's folder, by its names alone: not in spaces/ (any
// case, as PlaceOf reads it), not in or
// below a folder of Zonewiki's own (_…, .…). Where the wiki's guide may
// pull a page in from (WikiGuidePulls), which can't ask PlaceOf.
func inMainFolder(rel string) bool {
	return place.OneStore.MainHolds(rel) && pullableIn(rel)
}

// pullableIn: rel (slash-separated, relative to the main space's folder)
// is not in or below a folder of Zonewiki's own (_…, .…), nor "..", nor
// empty or absolute: what inMainFolder and guidePullable ask beside the
// folder.
func pullableIn(rel string) bool {
	parts := strings.Split(rel, "/")
	for _, part := range parts[:len(parts)-1] {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") || part == ".." {
			return false
		}
	}
	return rel != "" && !strings.HasPrefix(rel, "/")
}

// SpacePlace: the place of the made space name, whose folder is
// <name>/: who is in it is what its file says, and with no file no
// one; no one's for a name no space can have (SpaceName).
func SpacePlace(name string) place.Place {
	if place.SpaceName(name) {
		return place.Place{Kind: place.OfSpace, Name: name}
	}
	return place.Place{Kind: place.OfNoOne}
}

// KeptNowhere: what nothing can be kept at rel (slash-separated,
// relative to the wiki), by its name alone, whoever asks and whoever the
// users are: every rel no store holds as spelled (place.SpacedStore: at
// the top, in no store's folder, unclean, a folded case). Not one that is
// no one's in a store's folder (~/ghost/home/x): whether that is a user's
// depends on who the users are, which a refusal doesn't tell.
func (ac *Access) KeptNowhere(rel string) bool {
	_, _, ok := place.SpacedStore(rel)
	return ac.Settings() != nil && !ok
}

// HistoryPlaceOf: the place whose people read what the history holds at
// rel (a file as git names it, or a slug): as PlaceOf reads the rel (as
// spelled, a failed step no one's), but in a user's store
// (~/<user>/home, ~/<user>/<name>) the user's place without its Space: the
// past of a private space is its user's only while its file is there and
// it is open (PrivateSpace), and keeps its Space only while the home
// itself is going (SpaceGoneIn), which no one sees then; without its file,
// closed, or where that can't be told, it is no one's, as its pages are. A
// user the settings don't have, no one's. For the doors that read the past
// alone (CanSeeInHistory).
func (ac *Access) HistoryPlaceOf(rel string) place.Place {
	s := ac.Settings()
	key, _, ok := place.SpacedStore(rel)
	if s == nil || !ok {
		return place.Place{Kind: place.OfNoOne}
	}
	owner, ok := ac.Layout().FolderOwner(key)
	if u, user := owner.User(); ok && user {
		space, private := owner.Space()
		if s.Users[u] == nil || private && !s.Spaces().PrivateSpace(u, space) {
			return place.Place{Kind: place.OfNoOne}
		}
		home := place.Place{Kind: place.OfUser, Name: u}
		if s.SpaceGoneIn(home) {
			return place.Place{Kind: place.OfUser, Name: u, Space: space}
		}
		return home
	}
	return ac.PlaceOf(rel)
}

// OnePast: files at a and at b (as git names them) are in one place as
// the history reads it (HistoryPlaceOf), the wiki's guide counted as the
// main space's (whose people find it, and each version is still asked of
// its own path), and in one store (equal keys, as spelled): a rename
// between them is one a page's history follows, one between two places a
// move to another space, where its history starts (GitLog).
// ~/alice/home and ~/alice/journal are both alice's to the history, but
// two stores, two histories; a rel no store holds is in no one past with
// anything (false: the history starts there, never followed across).
func (ac *Access) OnePast(a, b string) bool {
	ka, _, oka := place.SpacedStore(a)
	kb, _, okb := place.SpacedStore(b)
	return oka && okb && ka == kb && ac.HistoryPlaceOf(a).SpaceOfPast() == ac.HistoryPlaceOf(b).SpaceOfPast()
}

// PlaceAt: the place whose folder (StoreLayout.LinkedFolder) is folder, exactly as it
// is spelled: a user's ("~/alice/home", of a user there is) or a group's
// ("dev", a name a group can have), as a route or a link names it.
// ok false for any other folder (one that only folds to a place's,
// "~/Alice/home"; of no user; everyone's; no one's), and the place then
// no one's: what it gives is PlaceOf's answer, never a place PlaceOf
// wouldn't give.
func (ac *Access) PlaceAt(folder string) (place.Place, bool) {
	l := ac.Layout()
	if p := ac.PlaceOf(folder + "/x"); l.LinkedFolder(p) != "" && l.LinkedFolder(p) == folder {
		return p, true
	}
	return place.Place{}, false
}

// storePlace: the place whose store's folder (place.StoreFolder) is key,
// read under the settings s as PlaceOf reads it
// (placeOfSpaced), exactly as spelled: the main space's "main", a made
// space's "dev", a user's "~/alice/home", a private space's
// "~/alice/journal" while s has its file. ok false for any other key (one
// that only folds to a place's, "Dev"; a path into a store; of no user;
// no one's), and the place then no one's. Whether
// key is a store at all is the store's table's to say (Repositories), not
// this.
func (ac *Access) storePlace(s *people.Settings, key storage.StoreKey) (place.Place, bool) {
	l, folder := ac.Layout(), place.StoreFolder(string(key))
	if folder == "" {
		return place.Place{}, false
	}
	p := ac.placeOfSpaced(s, folder+"/x", false) // the store's, no page's of it (PlaceIn)
	if got, ok := l.Folder(p); ok && got == folder {
		return p, true
	}
	return place.Place{}, false
}

// UploadAt: the place and file an address of an upload names, in any form
// it is served under (place.ParseUploadPath of a decoded URL path): the
// main space's ("/uploads/main/x", "/_assets/x"), a task's, or a user's,
// a private space's or a made space's by PlaceAt of its addressed folder,
// exactly as spelled. ok false for any other path, and for a space that is
// no place's ("~Alice", a private space she doesn't have, "_x"): the
// place then no one's, never the main space's. Who may read it is the
// caller's question (Sees, Theirs); whether the file's name is one an
// upload can have, UploadPath's.
func (ac *Access) UploadAt(urlPath string) (p place.Place, file string, ok bool) {
	at, ok := place.ParseUploadPath(urlPath)
	switch {
	case !ok:
		return place.Place{}, "", false
	case at.Main:
		return place.Everyone(), at.File, true
	case at.Task != "":
		return place.PlaceOfTask(at.Task), at.File, true
	}
	// PlaceAt answers ok for a user's or a made space's place alone (the
	// kinds with a LinkedFolder), else no one's.
	folder, ok := ac.addressedFolder(at.Space)
	if !ok {
		return place.Place{}, "", false
	}
	if p, ok = ac.PlaceAt(folder); !ok {
		return place.Place{}, "", false
	}
	return p, at.File, true
}

// addressedFolder: the folder of the space an address names (the
// layout's AddressedFolder): false where it is no space's store ("main",
// "~alice/home", "Dev"), and for a name ending in "/" ("~alice/" would
// read as ~/alice/home), never taken for another address.
func (ac *Access) addressedFolder(name string) (string, bool) {
	if strings.HasSuffix(name, "/") {
		return "", false
	}
	return ac.Layout().AddressedFolder(name)
}

// GroupPlace: the place of the group named group, as a route, a form or a
// tool names it: its folder's (PlaceAt of SpaceFolder), when that is a
// group's place. ok false for any other name, and the place no one's: a
// name no group can have, and above all a personal space's ("~alice",
// which has no SpaceFolder), which is never a group's.
func (ac *Access) GroupPlace(group string) (place.Place, bool) {
	if p, ok := ac.PlaceAt(ac.Layout().SpaceFolder(group)); ok && p.Kind == place.OfSpace {
		return p, true
	}
	return place.Place{}, false
}

// ListsOwnerAt: whose lists a plain list name means on the page at path:
// its place's (ListsOwner). A path of no one's names no one's lists (the
// zero Owner, which the task store refuses), never the shared ones: a
// private space whose file is gone or can't be read is no one's
// (PlaceOf), and so are its lists, never its user's own.
func (ac *Access) ListsOwnerAt(path string) Owner {
	p := ac.PlaceOf(path)
	if p.Kind == place.OfNoOne {
		return Owner{}
	}
	return p.ListsOwner()
}

// AddressedPlace: the place whose folder an address names as folder
// (AddressFolder the other way: "spaces/~alice", "spaces/~alice/journal",
// "spaces/dev", "" for the main space's); ok false, the place no one's,
// for a folder that is no place's.
func (ac *Access) AddressedPlace(folder string) (place.Place, bool) {
	if folder == "" {
		return place.Everyone(), true
	}
	name, ok := strings.CutPrefix(folder, place.SpacesDir+"/")
	if !ok {
		return place.Place{}, false
	}
	if folder, ok = ac.addressedFolder(name); !ok {
		return place.Place{}, false
	}
	return ac.PlaceAt(folder)
}

// OwnerPlace: the place of the tasks and lists of owner, as the task store
// files them (Store.Dir): the shared owner's everyone's, a user's
// (Owner.User) their private place, a private space's (Owner.Space, asked
// first) that space's, by the names alone (SeesTasksAt denies one without
// its file; one OwnerFolder can't file no one's), a group's (Owner.Group)
// the group's: where a task is kept is who sees it, as for a page
// (PlaceOf). The zero Owner's is no one's (OwnerFolder files it so). A
// user's is labelled by the name alone, a user's or not; so
// one of a name no user has is seen only by an asker of that very name
// (Sees), as a removed user's folder isn't (PlaceOf).
func (ac *Access) OwnerPlace(owner Owner) place.Place {
	if owner.Shared() {
		return place.Everyone()
	}
	if g, ok := owner.Group(); ok {
		return SpacePlace(g)
	}
	// The layout's OwnerFolder: also the visitor's ("_visitor"), an "@" name and a private space home, which no store
	// keeps, are no one's (the zero Place), never a user's.
	if ac.Layout().OwnerFolder(owner) == place.NoOwnersFolder {
		return place.Place{}
	}
	u, _ := owner.User()
	space, _ := owner.Space()
	return place.Place{Kind: place.OfUser, Name: u, Space: space}
}

// StrayPrivate: what lies in ~/ outside every user's folder (seen by no
// one), for a warning at start: the folder of a name that is no user's
// (~/ghost: one who was removed, one spelled as no user's is). Read from
// what lies in ~ (strayEntries; never the router's table, which a rescan
// leaves the strays out of), as spelled. A wiki not named yet has no
// users: every folder in ~/ is listed. A user's spaces are never listed, a
// private space's store without its file neither: an admin is told no
// user's private space names, and no read of the space book is asked (none
// can fail into "nothing there"). A listing's error is the error, never
// "none stray". What else lies there that no one sees is StraySpaces'.
func (ac *Access) StrayPrivate() ([]string, error) {
	entries, err := ac.strayEntries(place.UserMark)
	if err != nil {
		return nil, err
	}
	var stray []string
	for _, e := range entries {
		if ac.Settings().Users[e.name] == nil { // on disk a user's name: storeFolders skips any other in ~ (logged)
			stray = append(stray, path.Join(place.UserMark, e.name))
		}
	}
	return stray, nil
}

// strayEntry: a name lying directly in a folder (strayEntries), and
// whether it is a folder.
type strayEntry struct {
	name   string
	folder bool
}

// strayEntries: what lies directly in the folder dir ("" the wiki's top,
// ~), by name, A–Z, for StraySpaces and StrayPrivate. Where the wiki is
// kept as files, the stores' folders on disk alone, listed in the settings
// or not (strayFolders): what lies outside every store's folder is no
// store's to list. In another store (store.OpenerInUse()), the folders it
// holds something in (Folders: none the rules refuse, which it never
// lands) and the files lying directly there (Files' Entries, whatever the
// rules say: a page as its file). A folder that isn't there is none; any
// other error, a store that can't be opened among them, is the error:
// never "none stray".
func (ac *Access) strayEntries(dir string) ([]strayEntry, error) {
	if store.OpenerInUse() == nil {
		return ac.strayFolders(dir)
	}
	var out []strayEntry
	ctx := context.Background()
	folders, err := ac.wikiPages().Folders(ctx, dir)
	if err != nil {
		return nil, err
	}
	for _, f := range folders {
		out = append(out, strayEntry{path.Base(f), true})
	}
	err = ac.wikiPages().Files().Entries(ctx, storage.In(dir), func(e storage.Entry) bool {
		out = append(out, strayEntry{path.Base(e.Rel), false})
		return true
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b strayEntry) int { return strings.Compare(a.name, b.name) })
	return out, nil
}

// strayFolders: strayEntries on disk, from the stores' folders there (store's StoreFoldersOnDisk, listed or not): the first
// name below dir of each, a folder where something
// lies below it, once each. A listing that fails is the error.
func (ac *Access) strayFolders(dir string) ([]strayEntry, error) {
	found, err := ac.StoreFoldersOnDisk()
	if err != nil {
		return nil, err
	}
	var out []strayEntry
	for _, f := range found {
		rest, ok := f.Key, true
		if dir != "" {
			rest, ok = strings.CutPrefix(f.Key, dir+"/")
		}
		if name, below, _ := strings.Cut(rest, "/"); ok {
			out = append(out, strayEntry{name, f.Folder || below != ""})
		}
	}
	slices.SortStableFunc(out, func(a, b strayEntry) int { return strings.Compare(a.name, b.name) })
	return slices.CompactFunc(out, func(a, b strayEntry) bool { return a.name == b.name }), nil
}

// madeSpaces: the names of the made spaces' stores at the top that the
// router lists (InSpaceFolder: not main, not ~), as spelled, A–Z, whatever
// the spaces' files say and whatever keeps the wiki: a folder with no file
// is a space, no one's. A top that can't be listed, or a store that can't
// be opened, is the error, never none.
func (ac *Access) madeSpaces() ([]string, error) {
	folders, err := ac.wikiPages().Folders(context.Background(), "")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range folders {
		if place.SpaceName(f) && ac.Layout().InSpaceFolder(f) {
			names = append(names, f)
		}
	}
	slices.Sort(names)
	return names, nil
}

// privateNameRE: a page's or file's path in a user's or a group's folder
// as a commit message names it ("Move spaces/~/alice/2026-…_idea into the
// wiki as ideas/x"), at the start of a path, not inside one
// ("notspaces/x", "notes/spaces/x"): group 2, after group 1. Its letters
// are any script's ("Gehälter"), "~" among them. A task's files likewise
// ("Upload _tasks/files/<id>/_assets/scan.png": the task's id and the
// file's name). In any case:
// PlaceOf judges a path in lower case, so "Spaces/~Alice/x" (a folder made
// by hand) is alice's too, and is named to no one else either.
var privateNameRE = regexp.MustCompile(`(?i)(^|[^` + place.PathNameClass + `./~-])((?:` + place.SpacesDir + `|` + place.TaskFilesDir + `)/[` + place.PathNameClass + `./~-]*[` + place.PathNameClass + `/])`)

// taskFileIn: the id of the task whose file rel is:
// <key>/_tasks/files/<id>/… in any store, as spelled (SpacedTaskFile).
// ok false for any other path.
func (ac *Access) taskFileIn(rel string) (id string, ok bool) {
	_, id, ok = place.SpacedTaskFile(rel)
	return id, ok
}

// isTaskFile: rel is a task's file (taskFileIn).
func (ac *Access) isTaskFile(rel string) bool {
	_, ok := ac.taskFileIn(rel)
	return ok
}

// isMainTaskFile: rel is a task's file in the main space's folder, as
// spelled.
func (ac *Access) isMainTaskFile(rel string) bool {
	key, _, ok := place.SpacedTaskFile(rel)
	return ok && key == ac.Layout().MainFolder()
}

// inTasksFolder: rel is in a tasks' folder (<key>/_tasks/… as spelled),
// which no visitor sees. Fail-closed: a rel no store holds
// (place.SpacedStore) counts as in one, so a visitor is refused it.
func (ac *Access) inTasksFolder(rel string) bool {
	_, inner, ok := place.SpacedStore(rel)
	dir, _, found := strings.Cut(inner, "/")
	tasks, _, _ := strings.Cut(place.TaskFilesDir, "/")
	return !ok || found && dir == tasks
}

// strayMarksShown: how many of StrayMarks a line names, the rest counted.
const strayMarksShown = 20

// StrayMarks: the pages' files, and the folders that hold pages, whose
// name holds a "~" where no page's name may (UserMarkPlaced), by their
// paths as on disk, sorted, a folder's with "/": named or not,
// what Zonewiki lists, opens, searches and re-points links on none of, for
// a warning at start (StrayMarksLine). IterPages' walk,
// what it skips handed back (StartWalk's).
func (ac *Access) StrayMarks() []string {
	marks, _ := ac.StartWalk()
	return marks
}

// StrayMarksLine: what a start says of StrayMarks (paths,
// each as given, the first strayMarksShown of them), and what to do; ""
// for none.
func (ac *Access) StrayMarksLine(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	shown := paths
	if n := len(paths); n > strayMarksShown {
		shown = append(slices.Clone(paths[:strayMarksShown]), fmt.Sprintf("and %d more", n-strayMarksShown))
	}
	return fmt.Sprintf(`%s: a "~" in the name, where only a user's folder may start with one (%s/), so Zonewiki doesn't `+
		"list, open or search these pages, nor re-point the links on them when a page moves. "+
		`Rename each without the "~"; the links to it then need re-pointing by hand.`,
		strings.Join(shown, ", "), ac.Layout().UserFolder("<name>"))
}

// userFolderWord: a user's folder a message names alone (Rel "~/bob"),
// its place, and whether the settings have its user.
type userFolderWord struct {
	word  place.StoreWord
	of    place.Place
	known bool
}

// userFoldersIn: the users' folders msg names alone
// (place.UserFolderWords), each with its place and whether the settings
// have its user (userFolderPlace).
func (ac *Access) userFoldersIn(msg string) []userFolderWord {
	var out []userFolderWord
	for _, w := range place.UserFolderWords(msg) {
		of, known := ac.userFolderPlace(strings.TrimPrefix(w.Rel, place.UserMark+"/"))
		out = append(out, userFolderWord{w, of, known})
	}
	return out
}

// userFolderPlace: the place of the user name's folder, and whether the
// settings have the user (userFoldersIn, urlAddressHidden).
func (ac *Access) userFolderPlace(name string) (place.Place, bool) {
	return place.Place{Kind: place.OfUser, Name: name}, ac.Settings().Names(place.UserMark + "/" + name)
}
