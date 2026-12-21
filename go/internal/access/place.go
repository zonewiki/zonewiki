// Which place a path is, with the wiki's users and spaces (docs/spec/users.md):
// a folder in spaces/ is one user's (spaces/~/<user>/, which
// only that user sees) or a made space's (spaces/<name>/, which whoever its
// file's member list takes in sees: a group's folder is the space of its
// name), and anything outside spaces/ is everyone's; what else lies under
// spaces/ (a page in spaces/ itself, a folder of no user, of no space's
// name) is no one's; private/ and groups/ at the top, where Zonewiki 0.7
// kept a user's and a group's pages, are main-space folders as any other.
// A wiki not named yet has no users: what is in spaces/ is no one's there,
// as a folder of no user is. What a place is, its kinds and where it keeps
// what is its, which doesn't depend on the wiki, are package place's (Place,
// Place.Folder, UserFolder, SpaceFolder …; Place and PlaceKind under the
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
// Elsewhere code asks for a place's folder (Place.Folder, UserFolder,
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
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// SpacesFolderKey: the watch key is spaces/ itself or spaces/~/ (holdsFolders):
// no one's place, whose watch lists only what its user sees below it.
// The watch keys are today's layout's (6e moves them), so it asks today's
// reading (holdsFoldersOneStore), not the wiki's layout.
func SpacesFolderKey(key string) bool {
	folder, ok := strings.CutSuffix(key, "/")
	return ok && holdsFoldersOneStore(folder)
}

// mainPagesScope: the store's scope of the main space's pages
// (WalkMainPages) under the wiki's layout: under OneStore the whole wiki
// but spaces/, which it doesn't go into (one spelled in another case is
// left out by its pages, holdsFolders); under SpaceStores main's folder
// (MainFolder), nothing beside it. A layout that is neither: the zero
// Scope, no page.
func (ac *Access) mainPagesScope() storage.Scope {
	switch l := ac.Layout(); l {
	case place.OneStore:
		return storage.Whole().But(place.SpacesDir)
	case place.SpaceStores:
		return storage.Under(l.MainFolder())
	}
	return storage.Scope{}
}

// holdsFolders: rel (slash-separated, cleaned) is a folder that holds
// places' folders and is no place itself, where what is put straight in it
// is no one's, so no folder a page may be put in, but walked, watched and
// listed for the places below it: under OneStore spaces/ itself or the
// users' folder in it, spaces/~, spaces in any case
// (holdsFoldersOneStore); under SpaceStores, as spelled, the wiki's top
// (""), ~ and ~/<user>, a name a user may have (spacedHoldsFolders). A
// layout that is neither holds none.
func (ac *Access) holdsFolders(rel string) bool {
	switch ac.Layout() {
	case place.OneStore:
		return holdsFoldersOneStore(rel)
	case place.SpaceStores:
		return spacedHoldsFolders(rel)
	}
	return false
}

// spacedHoldsFolders: holdsFolders under SpaceStores: "", "~" and
// "~/<user>" as spelled, with a name UserNameRE takes ("~/Alice" holds no
// store StoreOf reads, so it is no such folder).
func spacedHoldsFolders(rel string) bool {
	user, mine := strings.CutPrefix(rel, place.UserMark+"/")
	return rel == "" || rel == place.UserMark || mine && place.UserNameRE.MatchString(user)
}

// holdsFoldersOneStore: holdsFolders under OneStore, its body before the
// layouts.
func holdsFoldersOneStore(rel string) bool {
	dir, rest, found := strings.Cut(rel, "/")
	return strings.EqualFold(dir, place.SpacesDir) && (!found || rest == place.UserMark)
}

// SpaceTopByName: folder is a space's own folder or one above it by its
// names alone: under OneStore the wiki's top, spaces, spaces/<name>,
// spaces/~ and spaces/~/<name>, spelt as PlaceOf reads them (the top
// folder as EqualFold folds it: spaceſ too); under SpaceStores, as
// spelled, a folder that holds stores (holdsFolders: "", ~, ~/<user>) or
// a store's own folder (main, dev, ~/alice/home, ~/alice/journal: a key
// place.StoreOf reads back). Not by PlaceOf, which takes a folder of no
// user for no one's: so what a door answers of it (Move folder…'s
// refusal, SpaceTop) is alike whether the space or user is there or not.
// A layout that is neither: false.
func (ac *Access) SpaceTopByName(folder string) bool {
	switch ac.Layout() {
	case place.OneStore:
		return spaceTopByNameOneStore(folder)
	case place.SpaceStores:
		key, _, ok := place.StoreOf(place.SpaceStores, folder+"/x")
		return spacedHoldsFolders(folder) || ok && key == folder
	}
	return false
}

// spaceTopByNameOneStore: SpaceTopByName under OneStore, its body before
// the layouts.
func spaceTopByNameOneStore(folder string) bool {
	parts := strings.Split(folder, "/")
	if place.OneStore.MainHolds(folder) {
		return folder == place.OneStore.MainFolder()
	}
	if !strings.EqualFold(parts[0], place.SpacesDir) {
		return false
	}
	return len(parts) <= 2 || len(parts) == 3 && parts[1] == place.UserMark
}

// privateTop: folder is a private space's own folder as PlaceOf finds
// the space (PlaceAt): under OneStore spaces/~/<user>/<name>, in any case
// it folds; under SpaceStores ~/<user>/<name> exactly as spelled (PlaceOf
// folds no case there). A layout that is neither: false, as PlaceOf
// answers no one's.
func (ac *Access) privateTop(folder string) bool {
	p := ac.PlaceOf(folder + "/x")
	if l := ac.Layout(); l == place.SpaceStores {
		return p.Space != "" && l.LinkedFolder(p) == folder
	}
	return p.Space != "" && strings.EqualFold(p.LinkedFolder(), folder)
}

// taskFilesOwner: whose folder the files of the task id are kept in: the
// task's owner; for an id no task has, its dialog's uploader's own space
// (ClaimUnsaved), where the files a new task's dialog sends wait for the
// task and are committed as theirs alone; else the main space's (a task
// deleted for good there). ok false while a task file can't be read
// (FindStrict's error): the task may be in it, so whose they are can't be
// told, and they are no one's. Under a layout other than OneStore also
// ok false while the task store keeps some owner's files elsewhere than
// the layout's folder of that owner (taskStoreOnLayout): an absent task
// there would read as a free id, its files main's.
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
	if by := ac.UnsavedBy(id); by != "" {
		return ac.taskOwnerOnLayout(taskmodel.UserOwner(by))
	}
	return taskmodel.SharedOwner(), true
}

// taskStoreOnLayout: under OneStore true; else the task store's folder of
// every owner it reads (EveryOwner) is the layout's (OwnerFolder), so a
// task missing from its files is missing from the wiki.
func (ac *Access) taskStoreOnLayout() bool {
	l := ac.Layout()
	if l == place.OneStore {
		return true
	}
	for _, o := range ac.TaskFiles.EveryOwner() {
		if ac.TaskFiles.Folder(o) != l.OwnerFolder(o) {
			return false
		}
	}
	return true
}

// taskOwnerOnLayout: owner, ok false where under a layout other than
// OneStore the task store's folder of it is not the layout's.
func (ac *Access) taskOwnerOnLayout(owner Owner) (Owner, bool) {
	if l := ac.Layout(); l != place.OneStore && ac.TaskFiles.Folder(owner) != l.OwnerFolder(owner) {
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
// name, and under a layout other than OneStore for an owner no store
// keeps (OwnerFolder's NoOwnersFolder: the visitor's, a private space
// home's), which keeps none: never spaces/~/_tasks/files/<id>.
func taskFilesKept(l place.StoreLayout, owner Owner, id string) (string, bool) {
	folder, named := l.TaskFilesFolder(owner, id)
	if l != place.OneStore && l.OwnerFolder(owner) == place.NoOwnersFolder {
		return "", false
	}
	return folder + "/_assets", named
}

// TaskFolderAnywhere: some space's folder holds files of the task id's
// (anything at all under _tasks/files/<id> at the top or in spaces/*/, not
// only the uploads in its _assets the store serves: a file beside
// _assets, in a folder in it, a dot file), as the file system spells it:
// an id whose files are there, a deleted task's among them; and where the
// folders can't be listed (TaskFilesFolders' error), where what is under
// one can't all be seen or is a link (the store's Entries: any entry, a
// link among them, or an error, a Skipped too) and where <id> itself is
// reached through a link (Entries leaves out its scope's own folder; the
// store's List of its _assets fails there): anything but "nothing there".
func (ac *Access) TaskFolderAnywhere(id string) bool {
	folders, err := ac.TaskFilesFolders()
	if err != nil {
		return true
	}
	files := ac.wikiPages().Files()
	for _, folder := range folders {
		held := false
		err := files.Entries(context.Background(), storage.Under(folder+"/"+id), func(storage.Entry) bool {
			held = true
			return false
		})
		if err != nil || held {
			return true
		}
		if _, err := files.List(context.Background(), folder+"/"+id+"/_assets"); err != nil {
			return true
		}
	}
	return false
}

// TaskFilesFolders: every space's folder of tasks' files there may be,
// relative to the wiki, as the file system spells them: of each folder
// the store holds something in (foldersOnDisk). Under OneStore
// _tasks/files at the top, spaces/<name>/_tasks/files and
// spaces/~/<user>/_tasks/files; under SpaceStores <key>/_tasks/files of
// each store's folder (main, dev, ~/alice/home, ~/alice/journal), none at
// the top. With an error where those can't be listed (those found so far
// then). Under SpaceStores listed from the router (foldersOnDisk): a
// store a rescan dropped from the table (a space without its file, a user
// removed) is not among them, nor its task files.
func (ac *Access) TaskFilesFolders() ([]string, error) {
	var out []string
	if ac.Layout() == place.OneStore {
		out = append(out, place.TaskFilesDir)
	}
	folders, err := ac.foldersOnDisk()
	for _, folder := range folders {
		out = append(out, folder+"/"+place.TaskFilesDir)
	}
	return out, err
}

// foldersOnDisk: the folders of places that hold a file (the store's
// Folders: a folder holding nothing holds no task's files), relative to
// the wiki, whoever's they are or not. Under OneStore those in spaces/
// and in spaces/~/ as the file system spells them (spaces/dev,
// spaces/~/alice), not spaces/~ itself; under SpaceStores the stores'
// folders (spacedStoreFolders). An error where one of the folders listed
// is there and can't be listed: never "none". A layout that is neither:
// none, and the error. Under SpaceStores listed from the router, not the
// disk (StrayPrivate's StoreFoldersOnDisk): a store a rescan dropped from
// the table is not seen, and could not be read through the router anyway.
func (ac *Access) foldersOnDisk() ([]string, error) {
	switch ac.Layout() {
	case place.OneStore:
	case place.SpaceStores:
		return ac.spacedStoreFolders()
	default:
		return nil, errNoLayout
	}
	var out []string
	for _, dir := range []string{place.SpacesDir, place.UsersDir} {
		folders, err := ac.wikiPages().Folders(context.Background(), dir)
		if err != nil {
			return out, fmt.Errorf("%s/ can't be listed: %w", dir, err)
		}
		for _, f := range folders {
			if f != place.UsersDir {
				out = append(out, f)
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

// OwnersOnDisk: the owners whose folder is on disk (place.FolderOwner of
// foldersOnDisk's, and of the folders in each user's, a private space's),
// whoever's the settings say they are or not: where a registry may lie
// that no owner listed has (the step to format 3 takes those too). An
// error where one of those folders can't be listed: never "none". Under
// SpaceStores listed by the router (foldersOnDisk): an unlisted store's
// owner is not among them.
func (ac *Access) OwnersOnDisk() ([]Owner, error) {
	folders, err := ac.foldersOnDisk()
	if err != nil {
		return nil, err
	}
	if l := ac.Layout(); l != place.OneStore {
		var out []Owner
		for _, folder := range folders {
			if owner, ok := l.FolderOwner(folder); ok {
				out = append(out, owner)
			}
		}
		return out, nil
	}
	var out []Owner
	for _, folder := range folders {
		owner, ok := place.OneStore.FolderOwner(folder)
		if !ok {
			continue
		}
		out = append(out, owner)
		if _, user := owner.User(); !user {
			continue
		}
		inner, err := ac.wikiPages().Folders(context.Background(), folder)
		if err != nil {
			return nil, fmt.Errorf("%s/ can't be listed: %w", folder, err)
		}
		for _, f := range inner {
			if o, ok := place.OneStore.FolderOwner(f); ok {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

// errNoLayout: a listing of places' folders under a layout that is
// neither OneStore nor SpaceStores, which knows none: never "none".
var errNoLayout = errors.New("the wiki's layout of stores is none known: its folders can't be listed")

// spacedStoreFolders: foldersOnDisk under SpaceStores: the folders of the
// stores that hold something, through the router's Folders alone (never
// the disk): main and the made spaces' at the top, and in ~ each user's
// folder's spaces (~/alice/home, ~/alice/journal), A–Z, as spelled. A
// name there that is no store's folder (StoreOf's key) is left out. Any
// listing's error is the error, with what was found: never "none".
func (ac *Access) spacedStoreFolders() ([]string, error) {
	var out []string
	err := ac.spacedListFolders("", func(folder string) error {
		if folder != place.UserMark {
			out = appendStoreFolder(out, folder)
			return nil
		}
		return ac.spacedListFolders(folder, func(user string) error {
			return ac.spacedListFolders(user, func(space string) error {
				out = appendStoreFolder(out, space)
				return nil
			})
		})
	})
	slices.Sort(out)
	return out, err
}

// appendStoreFolder: out with folder where it is a store's folder under
// SpaceStores (StoreOf reads it back as its key).
func appendStoreFolder(out []string, folder string) []string {
	if key, _, ok := place.StoreOf(place.SpaceStores, folder+"/x"); ok && key == folder {
		return append(out, folder)
	}
	return out
}

// spacedListFolders: each folder the router's Folders lists directly in
// under handed to each, A–Z; the listing's error, or the first each
// returns, ends it and is the error (with "under/ can't be listed").
func (ac *Access) spacedListFolders(under string, each func(string) error) error {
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
// relative to the wiki): spaces/~/<user>/… is that user's, spaces/<name>/…
// the made space's of that name (SpaceName), anything else in spaces/ no
// one's (spaces/~ and what lies straight in it, a folder of no user, a
// name starting with "~" as spaces/~alice/), and so is spaces itself,
// the rest everyone's (private/ and groups/ too). A space's folder is its space's whether
// or not its list takes anyone in, or there is a file of it: so what is
// shared never depends on who is in which space, and emptying a list
// publishes nothing. The users' folders are in spaces/~/, a name no
// space's starts with, so spaces/alice/ is the space alice's, never the
// user's. It is judged as SafePath
// opens it, cleaned ("spaces/~/bob/../alice/x" is alice's), and in any
// case: where file names don't tell case apart, "Spaces/~/Alice" is
// spaces/~/alice, and so is "SPACES" or "ſpaces" (ſ is an s to a
// case-insensitive volume, which folds case as EqualFold does). The names
// below are folded so too (place.FoldName), as the store's Taken compares
// a name taken: "spaces/Kiln" is kiln's, "spaces/lİft" no one's, never
// lift's, as strings.ToLower would have it.
func (ac *Access) PlaceOf(rel string) place.Place { return ac.placeOf(rel, true) }

// placeApart: the place of the page slug as PlaceOf says it but for the
// wiki's guide's pulls (WikiGuidePulls): where the page is kept by its
// path, a page of the main space's folder the main space's whether or not
// a line "@page.md" of the guide pulls it in (GuidePullsRefused).
func (ac *Access) placeApart(slug string) place.Place { return ac.placeOf(slug, false) }

// placeOf: PlaceOf, the wiki's guide's pulls counted or not (pulls), under
// the wiki's layout of the time (ac.Layout(), read on every call): today's
// reading (placeOfOneStore) or a space's store's (placeOfSpaced). A layout
// that is neither is no one's, never the main space's.
func (ac *Access) placeOf(rel string, pulls bool) place.Place {
	switch ac.Layout() {
	case place.OneStore:
		return ac.placeOfOneStore(rel, pulls)
	case place.SpaceStores:
		return ac.placeOfSpaced(ac.Settings(), rel, pulls)
	}
	return place.Place{Kind: place.OfNoOne}
}

// placeOfSpaced: placeOf under SpaceStores (design-R7 section 2):
// SpaceStoresPlaceOf's reading under the settings s, but for a page of
// main's that is the wiki's guide's (wikiGuide, its pulls counted or not).
// s: the settings of the time (placeOf), or those a judgement was put
// under (storePlace).
func (ac *Access) placeOfSpaced(s *people.Settings, rel string, pulls bool) place.Place {
	p := SpaceStoresPlaceOf(s, rel)
	if p.Kind != place.OfEveryone {
		return p
	}
	_, inner, _ := spacedStore(rel)
	dir, _, found := strings.Cut(inner, "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md")
	}
	if ac.wikiGuide(rel, dir, found, pulls) { // the pulls by their paths from the wiki (pulledSlugs)
		return place.Place{Kind: place.OfGuide}
	}
	return p
}

// SpaceStoresPlaceOf: the place of rel under SpaceStores as PlaceOf reads
// it with the settings s, but for the wiki's guide, which it reads as the
// main space's (Everyone), as OneStorePlaceOf does under OneStore: the rel
// read as spelled, somebody's only where it is clean and in a store
// (spacedStore), the place then the store's owner's (FolderOwner of its
// key): main's everyone's, a made space's that space's, ~/<user>/home a
// user's personal space, ~/<user>/<name> a private space where the book
// has its file. Every failed step answers no one's, never main's:
// settings nil (not loaded), an unclean rel ("main//x", "dev/../main/x"),
// one at the top or in no store's folder ("x", "main", "spaces/…",
// "_tasks/…"), a folded case ("Dev/x", "MAIN/x", "~/Alice/…": no case is
// folded, the router opens no store for Dev), a user s doesn't have, a
// private space without its file or with one that can't be read. Free of
// an Access, so that the format (internal/reformat) reads the new layout
// with the very reading of a running wiki.
func SpaceStoresPlaceOf(s *people.Settings, rel string) place.Place {
	key, _, ok := spacedStore(rel)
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

// spacedStore: the store key of rel under SpaceStores and the rel inside
// it, as spelled (place.StoreOf); false where the rel is no store's or is
// spelled with an empty, "." or ".." name inside it (place.FromPage asks
// that), so that what PlaceOf reads and what the router opens are one
// string. Its false is no one's to every caller, never main's.
func spacedStore(rel string) (key, inner string, ok bool) {
	if _, ok := place.FromPage(place.SpaceStores, rel); !ok {
		return "", "", false
	}
	return place.StoreOf(place.SpaceStores, rel)
}

// mayBeMains: the page file (slash-separated, from the wiki, with .md),
// in its place p, may be one the wiki's guide pulls in, as far as a
// failed reading of it refuses a write (writesUnread): where it may pull
// one in (guidePullable); under any layout but OneStore also every file
// not shown to lie in a someone's store: unclean (main/a/../notes.md,
// main//notes.md), of no one's place (Main/notes.md, which a volume that
// folds reads as main's), and any file under a layout that is neither. So it fails closed by itself, never
// only because PlaceOf reads such a file as no one's.
func mayBeMains(l place.StoreLayout, file string, p place.Place) bool {
	if l == place.OneStore {
		return guidePullable(l, file)
	}
	_, _, ok := spacedStore(file)
	return l != place.SpaceStores || !ok || p.Kind == place.OfNoOne || guidePullable(l, file)
}

// placeOfOneStore: placeOf under OneStore: the wiki's guide where the
// rel is in the main space's folder and the guide (wikiGuide), else
// OneStorePlaceOf's reading with the settings of the time.
func (ac *Access) placeOfOneStore(rel string, pulls bool) place.Place {
	s := ac.Settings()
	clean := path.Clean(rel)
	dir, found := oneStoreTop(clean)
	if s != nil && place.OneStore.MainHolds(dir) && ac.wikiGuide(clean, dir, found, pulls) {
		return place.Place{Kind: place.OfGuide}
	}
	return OneStorePlaceOf(s, rel)
}

// oneStoreTop: the first name of the cleaned rel clean, without .md where
// it is all of it (the page of that name, as git names its file), and
// whether more follows.
func oneStoreTop(clean string) (dir string, found bool) {
	dir, _, found = strings.Cut(clean, "/")
	if !found {
		dir = strings.TrimSuffix(dir, ".md")
	}
	return dir, found
}

// OneStorePlaceOf: the place of rel (slash-separated, relative to the
// wiki) under OneStore as PlaceOf reads it with the settings s, but for
// the wiki's guide, which it reads as the main space's (Everyone): cleaned
// and its folders' names folded (PlaceOf), a user's folder theirs only
// where s has the user, a private space's only where s's space book has
// its file (PrivateIn), else that user's personal space. No one's for nil
// settings, so nothing reads as the main space's before they load. Free of
// an Access, so that the format (internal/reformat) reads a wiki's old
// layout with the very reading of a running wiki.
func OneStorePlaceOf(s *people.Settings, rel string) place.Place {
	if s == nil {
		return place.Place{Kind: place.OfNoOne}
	}
	dir, found := oneStoreTop(path.Clean(rel))
	switch {
	case place.OneStore.MainHolds(dir):
		return place.Everyone()
	case !strings.EqualFold(dir, place.SpacesDir) || !found:
		return place.Place{Kind: place.OfNoOne} // in no space's folder, or spaces itself
	}
	_, rest, _ := strings.Cut(path.Clean(rel), "/")
	name, after, inside := strings.Cut(place.FoldName(rest), "/")
	user, below, in := strings.Cut(after, "/")
	switch {
	case !inside:
		return place.Place{Kind: place.OfNoOne}
	case name == place.UserMark && in && user != "" && s.Users[user] != nil:
		return place.Place{Kind: place.OfUser, Name: user, Space: s.Spaces().PrivateIn(user, below)}
	case !strings.HasPrefix(name, place.UserMark):
		return SpacePlace(name)
	}
	return place.Place{Kind: place.OfNoOne}
}

// SpacesKept: the spaces the settings s keep, whatever lies on disk: the
// main space, each user's personal space, each made space with a file
// (one that can't be read too) and each private space of a user s has
// whose file s's space book reads (PrivateNames); A–Z within each. A made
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
		for _, name := range s.Spaces().PrivateNames(u) {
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

// wikiGuide: the path clean (its path from the wiki: cleaned under
// OneStore, as spelled and clean under SpaceStores; dir its first name in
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
// spaces/<name>/: who is in it is what its file says, and with no file no
// one; no one's for a name no space can have (SpaceName).
func SpacePlace(name string) place.Place {
	if place.SpaceName(name) {
		return place.Place{Kind: place.OfSpace, Name: name}
	}
	return place.Place{Kind: place.OfNoOne}
}

// KeptNowhere: what nothing can be kept at rel (slash-separated,
// relative to the wiki), by its name alone, whoever asks and whoever the
// users are: the name spaces itself (a page or a file of that name at the
// top, never in it), in any case as PlaceOf reads it. Not a path in
// spaces/ that is no one's (spaces/~/ghost/x, spaces/x_y/z): whether that is
// a user's depends on who the users are, which a refusal doesn't tell.
// Under SpaceStores every rel no store holds as spelled (spacedStore: at
// the top, in no store's folder, unclean, a folded case), "~/ghost/home/x"
// not. Under a layout that is neither, every rel.
func (ac *Access) KeptNowhere(rel string) bool {
	if ac.Settings() == nil {
		return false
	}
	switch ac.Layout() {
	case place.OneStore:
	case place.SpaceStores:
		_, _, ok := spacedStore(rel)
		return !ok
	default:
		return true
	}
	dir, _, found := strings.Cut(path.Clean(rel), "/")
	return !found && !place.OneStore.MainHolds(strings.TrimSuffix(dir, ".md"))
}

// HistoryPlaceOf: the place whose people read what the history holds at
// rel (a file as git names it, or a slug): PlaceOf's, but what the history
// holds in spaces/ is read in any ASCII case alone, as git's icase pathspec
// finds a folder for the name checks (FolderHasHistory), a user's (~) and a
// group's folder alike: a letter only Unicode folds to one of theirs (the
// Kelvin sign, ſ) makes the path no one's, so no name check misses what is
// read here, where PlaceOf, for what is on disk, folds every case; spaces/
// itself no one's. A path anywhere else, in private/ and groups/ too, is
// read as any main-space path: PlaceOf's. Cleaned. For the doors that read
// the past alone (CanSeeInHistory). Under SpaceStores read as spelled
// (historyPlaceOfSpaced); under a layout that is neither, no one's.
func (ac *Access) HistoryPlaceOf(rel string) place.Place {
	switch ac.Layout() {
	case place.OneStore:
	case place.SpaceStores:
		return ac.historyPlaceOfSpaced(rel)
	default:
		return place.Place{Kind: place.OfNoOne}
	}
	s := ac.Settings()
	dir, rest, _ := strings.Cut(path.Clean(rel), "/")
	name, after, inside := strings.Cut(place.ASCIILower(rest), "/")
	user, _, in := strings.Cut(after, "/")
	switch {
	case s == nil: // no settings yet: no one's, as PlaceOf says then
		return place.Place{Kind: place.OfNoOne}
	case place.ASCIILower(dir) == place.SpacesDir && !inside:
		return place.Place{Kind: place.OfNoOne}
	case place.ASCIILower(dir) == place.SpacesDir && name == place.UserMark && in && place.UserNameRE.MatchString(user) && s.Users[user] != nil:
		return place.Place{Kind: place.OfUser, Name: user}
	case place.ASCIILower(dir) == place.SpacesDir && place.GroupNameRE.MatchString(name):
		return SpacePlace(name)
	case place.ASCIILower(dir) == place.SpacesDir, strings.EqualFold(dir, place.SpacesDir):
		return place.Place{Kind: place.OfNoOne} // a spelling the name check (:(icase), A–Z alone) can't find
	case place.OneStore.MainHolds(dir):
		return ac.PlaceOf(rel)
	}
	return place.Place{Kind: place.OfNoOne}
}

// OnePast: files at a and at b (as git names them) are in one place as
// the history reads it (HistoryPlaceOf), the wiki's guide counted as the
// main space's (whose people find it, and each version is still asked of
// its own path): a rename between them is one a page's history follows,
// one between two places a move to another space, where its history
// starts (GitLog). Under SpaceStores also only within one store (equal
// StoreOf keys, as spelled): ~/alice/home and ~/alice/journal are both
// alice's to the history, but two stores, two histories; a rel no store
// holds is in no one past with anything (false: the history starts
// there, never followed across).
func (ac *Access) OnePast(a, b string) bool {
	if ac.Layout() == place.SpaceStores {
		ka, _, oka := spacedStore(a)
		kb, _, okb := spacedStore(b)
		if !oka || !okb || ka != kb {
			return false
		}
	}
	return ac.HistoryPlaceOf(a).SpaceOfPast() == ac.HistoryPlaceOf(b).SpaceOfPast()
}

// historyPlaceOfSpaced: HistoryPlaceOf under SpaceStores: as PlaceOf
// reads the rel (placeOfSpaced, as spelled, a failed step no one's), but
// in a user's store (~/<user>/home, ~/<user>/<name>) the user's place
// without its Space, as for OneStore above: the past of a private space
// is its user's whether or not the book has the space's file now. A user
// the settings don't have, no one's.
func (ac *Access) historyPlaceOfSpaced(rel string) place.Place {
	s := ac.Settings()
	key, _, ok := spacedStore(rel)
	if s == nil || !ok {
		return place.Place{Kind: place.OfNoOne}
	}
	owner, ok := place.SpaceStores.FolderOwner(key)
	if u, user := owner.User(); ok && user {
		if s.Users[u] == nil {
			return place.Place{Kind: place.OfNoOne}
		}
		return place.Place{Kind: place.OfUser, Name: u}
	}
	return ac.PlaceOf(rel)
}

// PlaceAt: the place whose folder (Place.LinkedFolder) is folder, exactly as it
// is spelled: a user's ("spaces/~/alice", of a user there is) or a group's
// ("spaces/dev", a name a group can have), as a route or a link names it.
// ok false for any other folder (one that only folds to a place's,
// "spaces/~/Alice"; of no user; everyone's; no one's), and the place then
// no one's: what it gives is PlaceOf's answer, never a place PlaceOf
// wouldn't give. The folder is the layout's (LinkedFolder of
// ac.Layout(): "dev", "~/alice/home" under SpaceStores).
func (ac *Access) PlaceAt(folder string) (place.Place, bool) {
	l := ac.Layout()
	if p := ac.PlaceOf(folder + "/x"); l.LinkedFolder(p) != "" && l.LinkedFolder(p) == folder {
		return p, true
	}
	return place.Place{}, false
}

// storePlace: the place whose store's folder (place.StoreFolder) is key
// under SpaceStores, read under the settings s as PlaceOf reads it
// (placeOfSpaced), exactly as spelled: the main space's "main", a made
// space's "dev", a user's "~/alice/home", a private space's
// "~/alice/journal" while s has its file. ok false for any other key (one
// that only folds to a place's, "Dev"; a path into a store; of no user;
// no one's), under any other layout, and the place then no one's. Whether
// key is a store at all is the store's table's to say (Repositories), not
// this.
func (ac *Access) storePlace(s *people.Settings, key storage.StoreKey) (place.Place, bool) {
	l, folder := ac.Layout(), place.StoreFolder(string(key))
	if l != place.SpaceStores || folder == "" {
		return place.Place{}, false
	}
	p := ac.placeOfSpaced(s, folder+"/x", true)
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
// layout's AddressedFolder): false where it is no space's store under
// SpaceStores ("main", "~alice/home", "Dev"), and there also for a name
// ending in "/" ("~alice/" would read as ~/alice/home): OneStore's PlaceAt
// refuses that spelling (spaces/~/alice/ is no place's folder), so it is
// refused alike, never taken for another address.
func (ac *Access) addressedFolder(name string) (string, bool) {
	l := ac.Layout()
	if l == place.SpaceStores && strings.HasSuffix(name, "/") {
		return "", false
	}
	return l.AddressedFolder(name)
}

// GroupPlace: the place of the group named group, as a route, a form or a
// tool names it: its folder's (PlaceAt of SpaceFolder), when that is a
// group's place. ok false for any other name, and the place no one's: a
// name no group can have, and above all a personal space's ("~alice",
// whose SpaceFolder spaces/~alice is no one's), which is never a group's.
func (ac *Access) GroupPlace(group string) (place.Place, bool) {
	if p, ok := ac.PlaceAt(ac.Layout().SpaceFolder(group)); ok && p.Kind == place.OfSpace {
		return p, true
	}
	return place.Place{}, false
}

// ListsOwnerAt: whose lists a plain list name means on the page at path:
// its place's (ListsOwner), but in a folder of a user's that may be a
// private space the space book can't read (PrivateUnread) that space's,
// whose lists no one reads while it can't (SeesTasksAt): no list, never
// its user's own.
//
// Under SpaceStores a private space is its own store, never a folder of
// the personal one, so the place alone says it; a path of no one's names
// no one's lists (the zero Owner, which the task store refuses), never
// the shared ones: a private space whose file is gone or can't be read is
// no one's there (PlaceOf), and so are its lists.
func (ac *Access) ListsOwnerAt(path string) Owner {
	p := ac.PlaceOf(path)
	if ac.Layout() != place.OneStore { // SpaceStores; under a layout that is neither every path is no one's
		if p.Kind == place.OfNoOne {
			return Owner{}
		}
		return p.ListsOwner()
	}
	if p.Kind != place.OfUser || p.Space != "" {
		return p.ListsOwner()
	}
	below, _ := strings.CutPrefix(place.FoldName(foldTop(path)), place.OneStore.UserFolder(p.Name)+"/")
	if space, unread := ac.Settings().Spaces().PrivateUnread(p.Name, below); unread {
		return taskmodel.PrivateSpaceOwner(p.Name, space)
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
// user's is labelled by the name alone, a user's or not: the visitor's
// tasks (store.Visitor, no user in the settings) are their place's; so
// one of a name no user has is seen only by an asker of that very name
// (Sees), as a removed user's folder isn't (PlaceOf).
func (ac *Access) OwnerPlace(owner Owner) place.Place {
	if owner.Shared() {
		return place.Everyone()
	}
	if g, ok := owner.Group(); ok {
		return SpacePlace(g)
	}
	// The layout's OwnerFolder: under SpaceStores also the visitor's
	// ("_visitor"), an "@" name and a private space home, which no store
	// keeps, are no one's (the zero Place), never a user's.
	if ac.Layout().OwnerFolder(owner) == place.NoOwnersFolder {
		return place.Place{}
	}
	u, _ := owner.User()
	space, _ := owner.Space()
	return place.Place{Kind: place.OfUser, Name: u, Space: space}
}

// StrayPrivate: what lies in spaces/~/ outside every user's folder (seen
// by no one), and in spaces/ under a name starting with "~" but the users'
// folder, for a warning at start: the folder of a user who was removed, a
// file so named, a folder spelled as no user's is (spaces/~alice/), or
// spaces/~ itself as a file. What else lies in spaces/ that no one sees is
// StraySpaces'. A wiki not named yet has no users: every folder in
// spaces/~/ is listed. A folder that can't be listed (but isn't there) is
// the error, with what was read. Under SpaceStores (spacedStrayPrivate)
// what the router's stores hold in ~ and in each user's folder there.
func (ac *Access) StrayPrivate() ([]string, error) {
	switch ac.Layout() {
	case place.OneStore:
	case place.SpaceStores:
		return ac.spacedStrayPrivate()
	default:
		return nil, errNoLayout
	}
	var stray []string
	entries, err := ac.strayEntries(place.SpacesDir)
	if err != nil {
		return stray, err
	}
	for _, e := range entries {
		if strings.HasPrefix(e.name, place.UserMark) && (e.name != place.UserMark || !e.folder) {
			stray = append(stray, place.OneStore.SpaceFolder(e.name))
		}
	}
	entries, err = ac.strayEntries(place.UsersDir)
	for _, e := range entries {
		if !e.folder || ac.Settings().Users[place.FoldName(e.name)] == nil {
			stray = append(stray, place.OneStore.UserFolder(e.name))
		}
	}
	return stray, err
}

// spacedStrayPrivate: StrayPrivate under SpaceStores, as spelled, from
// the stores' folders on disk in ~ (strayEntries; never the router's
// table, which a rescan leaves them out of): the folder of a name that is
// no user's (~/ghost), as OneStore lists only folders of no user. A
// user's spaces are never listed, a private space's store without its
// file neither: an admin is told no user's private space names, and no
// read of the space book is asked (none can fail into "nothing there").
// A listing's error is the error, never "none stray".
func (ac *Access) spacedStrayPrivate() ([]string, error) {
	entries, err := ac.strayEntries(place.UserMark)
	if err != nil {
		return nil, err
	}
	var stray []string
	for _, e := range entries {
		if ac.Settings().Users[e.name] == nil { // a user's name: storeFolders skips any other in ~ (logged)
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

// strayEntries: what lies directly in the folder dir (slash-separated,
// relative to the wiki: spaces, spaces/~), by name, A–Z, for StraySpaces
// and StrayPrivate. Where the wiki is kept as files, os.ReadDir's (an
// empty folder among them); in another store (store.OpenerInUse()), the
// folders it holds something in (Folders: none the rules refuse, which
// it never lands, as spaces/~alice) and the files lying directly there
// (Files' Entries, whatever the rules say: a page as its file,
// spaces/loose.md). A folder that isn't there is none; any other error,
// a store that can't be opened among them, is the error (on disk with
// what was read): never "none stray". Under SpaceStores the stores'
// folders on disk alone, listed in the settings or not, whatever keeps
// the wiki (spacedStrayEntries): what lies outside every store's folder
// is no store's to list.
func (ac *Access) strayEntries(dir string) ([]strayEntry, error) {
	var out []strayEntry
	if ac.Layout() == place.SpaceStores {
		return ac.spacedStrayEntries(dir)
	}
	if store.OpenerInUse() == nil {
		entries, err := readDirThere(filepath.Join(ac.Cfg.Data, filepath.FromSlash(dir)))
		for _, e := range entries {
			out = append(out, strayEntry{e.Name(), e.IsDir()})
		}
		return out, err
	}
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

// spacedStrayEntries: strayEntries under SpaceStores, from the stores'
// folders on disk (store's StoreFoldersOnDisk, listed or not): the first
// name below dir ("" the wiki's top, ~) of each, a folder where something
// lies below it, once each. A listing that fails is the error.
func (ac *Access) spacedStrayEntries(dir string) ([]strayEntry, error) {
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

// readDirThere: os.ReadDir of dir, a folder that isn't there none; any
// other error the error, with what was read.
func readDirThere(dir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return entries, err
}

// madeSpaces: the names of the folders in spaces/ that are made spaces'
// (SpaceName: not the users' folder, ~), A–Z, whatever the spaces' files
// say: a folder with no file is a space, no one's. Where the wiki is kept
// as files, those on disk (an empty one among them); in another store
// (store.OpenerInUse()), those it holds something in (Folders), as no folder
// is kept there but by what is in it. No spaces/ is none; one that can't
// be listed, or a store that can't be opened, is the error, never none.
// Under SpaceStores the made spaces' stores at the top that the router
// lists (InSpaceFolder: not main, not ~), as spelled, whatever keeps the
// wiki; a layout that is neither: the error.
func (ac *Access) madeSpaces() ([]string, error) {
	l := ac.Layout()
	dir := place.SpacesDir
	switch {
	case l == place.SpaceStores:
		dir = ""
	case l != place.OneStore:
		return nil, errNoLayout
	case store.OpenerInUse() == nil:
		return ac.madeSpacesOnDisk()
	}
	folders, err := ac.wikiPages().Folders(context.Background(), dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, f := range folders {
		if name := path.Base(f); place.SpaceName(name) && (l == place.OneStore || l.InSpaceFolder(f)) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// madeSpacesOnDisk: madeSpaces where the wiki is kept as files under
// OneStore: the folders in spaces/ on disk.
func (ac *Access) madeSpacesOnDisk() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(ac.Cfg.Data, place.SpacesDir))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && place.SpaceName(e.Name()) {
			names = append(names, e.Name())
		}
	}
	return names, err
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

// taskFileIn: the id of the task whose file rel is under the wiki's
// layout: under OneStore taskFileAt's; under SpaceStores
// <key>/_tasks/files/<id>/… in any store, as spelled (spacedTaskFile).
// ok false for any other path, and for every path under a layout that is
// neither (whose PlaceOf is no one's).
func (ac *Access) taskFileIn(rel string) (id string, ok bool) {
	switch ac.Layout() {
	case place.OneStore:
		return taskFileAt(rel)
	case place.SpaceStores:
		_, id, ok := spacedTaskFile(rel)
		return id, ok
	}
	return "", false
}

// isTaskFile: rel is a task's file under the wiki's layout (taskFileIn).
func (ac *Access) isTaskFile(rel string) bool {
	_, ok := ac.taskFileIn(rel)
	return ok
}

// isMainTaskFile: rel is a task's file in the main space's folder under
// the wiki's layout: under OneStore mainTaskFile; under SpaceStores in
// the store main, as spelled. False for every path under a layout that
// is neither: its callers then hide more, never less.
func (ac *Access) isMainTaskFile(rel string) bool {
	switch ac.Layout() {
	case place.OneStore:
		return mainTaskFile(rel)
	case place.SpaceStores:
		key, _, ok := spacedTaskFile(rel)
		return ok && key == place.SpaceStores.MainFolder()
	}
	return false
}

// inTasksFolder: rel is in a tasks' folder, which no visitor sees, under
// the wiki's layout: under OneStore inTasksDir; under SpaceStores
// <key>/_tasks/… as spelled. Fail-closed: under SpaceStores a rel no
// store holds (spacedStore) and every rel under a layout that is neither
// count as in one, so a visitor is refused them.
func (ac *Access) inTasksFolder(rel string) bool {
	if ac.Layout() == place.OneStore {
		return inTasksDir(rel)
	}
	_, inner, ok := spacedStore(rel)
	dir, _, found := strings.Cut(inner, "/")
	tasks, _, _ := strings.Cut(place.TaskFilesDir, "/")
	return ac.Layout() != place.SpaceStores || !ok || found && dir == tasks
}

// spacedTaskFile: the store key of rel and the id of the task whose file
// it is, under SpaceStores, as spelled: <key>/_tasks/files/<id>/… where
// spacedStore takes the rel; false for any other path, and for a task's
// folder itself.
func spacedTaskFile(rel string) (key, id string, ok bool) {
	key, inner, ok := spacedStore(rel)
	rest, files := strings.CutPrefix(inner, place.TaskFilesDir+"/")
	id, _, inFolder := strings.Cut(rest, "/")
	if !ok || !files || !inFolder {
		return "", "", false
	}
	return key, id, true
}

// taskFile: rel is a task's file (_tasks/files/<id>/… of any space's
// folder), whose place is the task's and its space's (seesTaskFilesAt),
// not the folder's alone: in any case, as EqualFold folds it (taskFileAt).
func taskFile(rel string) bool {
	_, ok := taskFileAt(rel)
	return ok
}

// mainTaskFile: rel is a task's file in the main space's folder
// (_tasks/files/<id>/… at the wiki's top), in any case (taskFileOf).
func mainTaskFile(rel string) bool {
	_, ok := taskFileOf(rel)
	return ok
}

// taskFileAt: the id of the task whose file rel is: in _tasks/files/<id>/
// at the wiki's top (taskFileOf) or in a space's folder
// (spaces/<name>/_tasks/files/<id>/…, spaces/~/<user>/_tasks/files/<id>/…,
// spaces/ in any case as PlaceOf reads it); ok false for any other path,
// and for a task's folder itself.
func taskFileAt(rel string) (id string, ok bool) {
	rest, ok := taskFileOf(rel)
	if !ok {
		top, after, found := strings.Cut(rel, "/")
		if users, mine := strings.CutPrefix(after, place.UserMark+"/"); mine {
			after = users
		}
		if _, inner, inside := strings.Cut(after, "/"); found && inside && strings.EqualFold(top, place.SpacesDir) {
			rest, ok = taskFileOf(inner)
		}
	}

	id, _, inFolder := strings.Cut(rest, "/")
	return id, ok && inFolder
}

// taskFileOf: what follows _tasks/files/ in rel ("<id>/_assets/scan.png"),
// its two first names compared as EqualFold compares them (as PlaceOf
// compares spaces/, and a case-insensitive volume a folder's name:
// "_TASKS/Files/", "_taſks/files/" with ſ, "_tasKs/" with the Kelvin sign);
// ok false for any other path.
func taskFileOf(rel string) (rest string, ok bool) {
	dir, files, _ := strings.Cut(place.TaskFilesDir, "/")
	first, after, ok1 := strings.Cut(rel, "/")
	second, rest, ok2 := strings.Cut(after, "/")
	if ok1 && ok2 && strings.EqualFold(first, dir) && strings.EqualFold(second, files) {
		return rest, true
	}
	return "", false
}

// inTasksDir: rel is in the tasks' folder (_tasks/, any case as EqualFold
// folds it): a task file or a task's file, which no visitor sees.
func inTasksDir(rel string) bool {
	dir, _, _ := strings.Cut(place.TaskFilesDir, "/")
	first, _, found := strings.Cut(rel, "/")
	return found && strings.EqualFold(first, dir)
}

// foldTop: p with its first name spelled spaces if it folds to that, as
// EqualFold folds it ("ſPACES/dev" is spaces/dev), for what reads that name
// as text (hiddenAs); any other first name as it is.
func foldTop(p string) string {
	if dir, rest, found := strings.Cut(p, "/"); found && strings.EqualFold(dir, place.SpacesDir) {
		return place.SpacesDir + "/" + rest
	}
	return p
}

// hiddenAs: what a commit message says under l for a path user may not
// see: "a task's file", one in a made space's folder "a group's page",
// any other "a private page" (a layout that is neither: every path).
func hiddenAs(l place.StoreLayout, name string) string {
	switch l {
	case place.OneStore:
		if taskFile(name) {
			return "a task's file"
		}
		name = strings.ToLower(foldTop(name))
	case place.SpaceStores:
		if _, _, ok := spacedTaskFile(name); ok {
			return "a task's file"
		}
	}
	if l.InSpaceFolder(name) {
		return "a group's page"
	}
	return "a private page"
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
// for none. An earlier Zonewiki, whose rename re-points the links, is
// named only while it opens the wiki: its format on disk before 2.
func (ac *Access) StrayMarksLine(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	shown := paths
	if n := len(paths); n > strayMarksShown {
		shown = append(slices.Clone(paths[:strayMarksShown]), fmt.Sprintf("and %d more", n-strayMarksShown))
	}
	todo := `Rename each without the "~"; the links to it then need re-pointing by hand`
	if format, err := ac.ReadWikiFormat(); err == nil && format < store.SpacesFormat {
		todo += ", unless it is renamed in an earlier Zonewiki first, which re-points them"
	}
	l, in := ac.Layout(), ""
	if spaces, ok := l.SpacesFolderKept(); ok {
		in = " in " + spaces + "/"
	}
	return fmt.Sprintf(`%s: a "~" in the name, where only a user's folder%s may start with one (%s/), so Zonewiki doesn't `+
		"list, open or search these pages, nor re-point the links on them when a page moves. %s.",
		strings.Join(shown, ", "), in, l.UserFolder("<name>"), todo)
}

// userFolderWord: a user's folder a message names alone (Rel "~/bob"),
// its place, and whether the settings have its user.
type userFolderWord struct {
	word  place.StoreWord
	of    place.Place
	known bool
}

// userFoldersIn: the users' folders msg names alone ("~/bob", "~/bob/"
// with nothing of a path after its "/": a path below one is a store's
// word, or read as one), each from the "spaces/" before it where one is
// ("spaces/~/bob", the old spelling).
func (ac *Access) userFoldersIn(msg string) []userFolderWord {
	var out []userFolderWord
	mark := place.UserMark + "/"
	for i := strings.Index(msg, mark); i >= 0; i = nextIndex(msg, mark, i) {
		rest := msg[i+len(mark):]
		n := strings.IndexFunc(rest, func(r rune) bool { return !place.PathNameRune(r) && r != '-' })
		if n < 0 {
			n = len(rest)
		}
		name, end := rest[:n], i+len(mark)+n
		if after, slash := strings.CutPrefix(rest[n:], "/"); slash {
			// Its path goes on where a name's rune follows, past dots and
			// dashes ("~/bob/.x"); a sentence's "." ends it ("~/bob/.").
			if r, _ := utf8.DecodeRuneInString(strings.TrimLeft(after, "./-")); place.PathNameRune(r) || r == '~' || r == '\\' || r == '%' {
				continue
			}
			end++
		}
		if name == "" {
			continue
		}
		from := i
		if strings.HasSuffix(place.ASCIILower(msg[:i]), place.SpacesDir+"/") {
			from -= len(place.SpacesDir) + 1
		}
		of, known := ac.userFolderPlace(name)
		out = append(out, userFolderWord{place.StoreWord{Word: msg[from:end], At: from, Rel: mark + name}, of, known})
	}
	return out
}

// userFolderPlace: the place of the user name's folder, and whether the
// settings have the user (userFoldersIn, urlAddressHidden).
func (ac *Access) userFolderPlace(name string) (place.Place, bool) {
	s := ac.Settings()
	return place.Place{Kind: place.OfUser, Name: name}, s != nil && s.Users[name] != nil
}

// nextIndex: where sub is found in s after the one found at i, -1 for
// none.
func nextIndex(s, sub string, i int) int {
	if j := strings.Index(s[i+1:], sub); j >= 0 {
		return i + 1 + j
	}
	return -1
}

// userMarkBefore: where a user's mark that ends at at in msg starts: "~/"
// or "~", with "spaces/" before it in any ASCII case; false where none
// ends there.
func userMarkBefore(msg string, at int) (int, bool) {
	from := at
	switch {
	case strings.HasSuffix(msg[:at], place.UserMark+"/"):
		from -= len(place.UserMark) + 1
	case strings.HasSuffix(msg[:at], place.UserMark):
		from -= len(place.UserMark)
	default:
		return at, false
	}
	if strings.HasSuffix(place.ASCIILower(msg[:from]), place.SpacesDir+"/") {
		from -= len(place.SpacesDir) + 1
	}
	return from, true
}
