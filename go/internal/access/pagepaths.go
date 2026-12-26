// The page paths: SafePath, the file a slug names when it is a page the
// wiki may open, and the walk of the wiki's pages (IterPages, SortedPages)
// that skips what SafePath refuses. Access's: who sees what is asked of
// the files they say are pages.

package access

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// SafePath is the page's file when it is inside the wiki and not in a
// folder IterPages skips (_assets, _tasks, .leaf, .git …: no pages there,
// so no route reads or writes a .md file there); "" otherwise.
//
// It is the file the slug names and no other, so that what a route opens
// is what PlaceOf judged (the slug, cleaned): nothing on the way to it is
// a symlink (a link would take a shared page's name to another user's
// page, or out of the wiki: a link is no page, as IterPages skips it), and
// the file system reads the name as it is written: no '\', which Windows
// takes for a folder's end, no name ending in '.' or ' ', which it drops,
// no ':' and none of its devices' names (pagefiles.PagePart), and no short 8.3 name or other case that it would find
// another folder by (the path resolved is the path asked for).
//
// Nor for a "~" anywhere but first in a user's folder (~/<user>/,
// UserMarkPlaced), where mdtext.ToSlug keeps it and nowhere else, and for
// a name with a control character or a backslash
// (mdtext.BadNameRune) or a double quote at its start: a line break in a
// name started a commit message's next line, where git reads trailers
// ("Assistant: Claude"), and git quotes such a name where it lists files
// (cleanPath hides it).
// Open to the doors: it judges a name and gives its file; a door asks who
// sees the page beside it.
//
//zone:door
func (ac *Access) SafePath(slug string) string {
	clean, ok := ac.SafeSlug(slug)
	if !ok {
		return ""
	}
	// The disk's rules are the store's: a link on the way or in the file's
	// place, or a path that can't be judged, is no page's file.
	p, err := ac.wikiPages().PagePath(context.Background(), clean)
	if err != nil {
		return ""
	}
	return p
}

// PageNamed: slug is a name a page may have here, asked of no file: the
// gate of a route by a page's name, which then reads the page through the
// store. SafeSlug accepts it and the store gives its file (SafePath's
// answer on git, there or not) or keeps no file for any page
// (storage.ErrNoFile: SafePath is "" on such a store for every page). Any
// other refusal of the store (a link on the way, a path it can't judge,
// a store not opened) is no page's name: the gate stays closed, never
// opened by a file that isn't there.
// Open to the doors: the gate of a route by a page's name, which reads no
// page.
//
//zone:door
func (ac *Access) PageNamed(slug string) bool {
	clean, ok := ac.SafeSlug(slug)
	if !ok {
		return false
	}
	return ac.storeNaming(clean) == NameKept
}

// storeNaming: what the store says of clean, a name the rules pass
// (SafeSlug): NameKept (its file, there or not, or storage.ErrNoFile),
// NameUnkept where it refuses the name itself (storage.ErrNotExist: no
// one's, a link or a file on the way; storage.NoPageFile), and for any
// other error NameUnjudged: it couldn't say. It names no asker, so what it
// says goes only to one who sees the place (nameFor).
func (ac *Access) storeNaming(clean string) Naming {
	_, err := ac.wikiPages().PagePath(context.Background(), clean)
	switch {
	case err == nil || errors.Is(err, storage.ErrNoFile):
		return NameKept
	case errors.Is(err, storage.ErrNotExist) || storage.NoPageFile(err):
		return NameUnkept
	}
	return NameUnjudged
}

// Naming: what a door is told of a page's name, for one asker (NameFor).
// Open to the doors: the type of the answer to a typed name.
//
//zone:door
type Naming int

const (
	// NameRefused: the name rules alone refuse it (SafeSlug): the same
	// whoever asks, whatever is there.
	// Open to the doors: the answer a door says a name is wrong on.
	//
	//zone:door
	NameRefused Naming = iota
	// NameUnseen: the asker doesn't see its place (CanSee): made, listed
	// but not made, or no place at all, one answer, the store not asked.
	// Open to the doors: the answer a door says there is no such page on.
	//
	//zone:door
	NameUnseen
	// NameUnkept: they see its place, and the store refuses the name (a
	// link or a file on the way, a listed space with no store).
	// Open to the doors: the answer a door says the name can't be kept on.
	//
	//zone:door
	NameUnkept
	// NameUnjudged: they see its place, and the store couldn't be asked (a
	// folder it can't look into, a store not opened): neither a wrong name
	// nor "not there". A door stays closed, and one that answers a person
	// says that it couldn't be read (Pages.NameUnread).
	// Open to the doors: the answer a door says the page couldn't be read on.
	//
	//zone:door
	NameUnjudged
	// NameKept: they see its place and the store gives it (PageNamed's yes).
	// Open to the doors: the one answer a door goes on to the page on.
	//
	//zone:door
	NameKept
)

// NameFor: what the page slug's name is for user, the one gate of a door
// that takes a typed name, asked before any other question of it: the
// name rules (SafeSlug), then whether user sees its place (CanSee, which
// reads no store and fails closed), and only then the store (storeNaming).
// For a name its asker doesn't see the store isn't asked at all, so no
// answer, error, log line or cost tells a made place from one listed but
// not made or from none (design 6e-probe). A folder's name is
// FolderNameFor's.
// Open to the doors: the gate of every typed name: it asks who sees the
// place before the store.
//
//zone:door
func (ac *Access) NameFor(user Asker, slug string) Naming {
	return ac.nameFor(user, slug, ac.PlaceOf)
}

// FolderNameFor: NameFor for the folder's name, asked as a page in it
// (folder + "/page") and judged by the folder's place (PlaceIn), whatever
// page in it the wiki's guide pulls in.
// Open to the doors: the gate of a typed folder's name: it asks who sees the
// place before the store.
//
//zone:door
func (ac *Access) FolderNameFor(user Asker, folder string) Naming {
	return ac.nameFor(user, folder+"/page", ac.placeApart)
}

// nameFor: NameFor of slug, its place as placeOf says it.
func (ac *Access) nameFor(user Asker, slug string, placeOf func(string) place.Place) Naming {
	clean, ok := ac.SafeSlug(slug)
	switch {
	case !ok:
		return NameRefused
	case !ac.Sees(placeOf(clean), user):
		return NameUnseen
	}
	return ac.storeNaming(clean)
}

// unjudged: the store couldn't be asked of slug (NameUnjudged), whoever
// asks: for a check that refuses alike for all, telling no one why.
func (ac *Access) unjudged(slug string) bool {
	clean, ok := ac.SafeSlug(slug)
	return ok && ac.storeNaming(clean) == NameUnjudged
}

// PagePathKey: the page slug's path in the wiki's folder, as a write's
// steps name it: SafePath's file on git; on a store that keeps no page as
// a file (storage.ErrNoFile) the path its name has there, in the wiki's
// root (WikiRoot, as the guide checks name theirs), a key each step turns
// into the page's rel and asks the store by, never a file opened. "" for
// a name PageNamed refuses (a write to it is refused).
// Open to the doors: a key that the history and the writes are asked by, of
// a page the door has judged.
//
//zone:door
func (ac *Access) PagePathKey(slug string) string {
	if p := ac.SafePath(slug); p != "" || !ac.PageNamed(slug) {
		return p
	}
	clean, _ := ac.SafeSlug(slug)
	return filepath.Join(ac.WikiRoot(), filepath.FromSlash(clean+".md"))
}

// SafeSlug: SafePath's name rules (safeSlug's).
// Open to the doors: the rules of a name alone: it reads no file.
//
//zone:door
func (ac *Access) SafeSlug(slug string) (string, bool) { return safeSlug(slug) }

// safeSlug: SafePath's name rules, which ask nothing of
// the disk: slug cleaned, and whether a page may have that name. The store
// holds the wiki's pages to them on every method (pageRules), and keeps
// the disk's rules itself (no link on the way, the name read as written).
// A '"' is refused at the start of the whole slug only, never at a
// store's top (main/"x) or in a deeper part: it keeps a page apart from
// git's quoted text, which cleanPath refuses, and cleanPath is handed the
// wiki's own name (the router's, key first), never a store's; every
// other reader of git's names lists them with -z. Without -z git quotes
// a '"' wherever it stands, so no place of it is safer than another.
//
// It runs on every page a listing walks, so a plain slug
// (pagefiles.PlainSlug), alone or in a user's folder, is told at once:
// anySlug, the rules in full, accepts it as it is.
func safeSlug(slug string) (string, bool) {
	if pagefiles.PlainSlug(strings.TrimPrefix(slug, place.UserMark+"/")) {
		return slug, true
	}
	return anySlug(slug)
}

// anySlug: safeSlug's rules in full, for any slug. A new rule here must hold
// in pagefiles.PlainSlug too, which safeSlug asks first.
func anySlug(slug string) (string, bool) {
	if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
		return "", false
	}
	clean := path.Clean(slug)
	if !place.UserMarkPlaced(clean) {
		return "", false
	}
	for rest := clean; ; { // part by part, no slice of them (it runs on every page a listing walks)
		part, after, more := strings.Cut(rest, "/")
		if part == ".." || !pagefiles.PagePart(part) || more && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return "", false
		}
		if !more {
			return clean, true
		}
		rest = after
	}
}

// pageRules: the name rules the wiki's store holds its pages and files to
// (PageStore): nameRules'.
func (ac *Access) pageRules() storage.NameRules { return nameRules() }

// SpaceStoreRules: the name rules the store of the space key is held to
// once each space is a store of its own: pageRules' rules, Below the key's
// folder, as the router hands them to the store it opens there.
// zonewiki space adopt judges which of a folder's paths the space would
// never show by them (design-8 4.6), never by a list of its own. It reads
// nothing of the wiki or its state (the receiver is unused): a method only
// as the door main, which imports no access, asks through (wk.Access).
// Open to the doors: rules made from a space's name: it reads nothing.
//
//zone:door
func (ac *Access) SpaceStoreRules(key string) storage.NameRules {
	return nameRules().Below(place.StoreFolder(key))
}

// nameRules: safeSlug's rule for a page's slug and fileOK's for a file's
// rel.
func nameRules() storage.NameRules {
	return storage.NameRules{
		Page: func(slug string) bool { _, ok := safeSlug(slug); return ok },
		File: func(rel string) bool { return fileOK(rel) },
	}
}

// fileOK: rel names a file the store may hold: one
// safeSlug accepts (a file put by hand in a page's folder, notes/x.pdf, as
// a page's name), or an upload, a file in one of the uploads' folders
// (place.UploadIn: the shared _assets, a space's, a user's, a private space's
// in its user's folder, a task's files' _assets, a private space's task's
// among them; a task's folder only under an id place.TaskFolderRE takes)
// under a name an upload may have (pagefiles.UploadNamed: no leading ".",
// so no temp file or staged copy); or a task file or registry
// (taskfiles.TaskRel: an owner's tasks.json, closed.json,
// closed-YYYY-MM.json, lists.json in their _tasks folder, the first three
// in a list's folder there, of an owner taskFolderOwner reads the folder
// as), and nothing else under a _tasks folder. ~/<user>/<folder>/_assets
// is an upload's folder by its name whether <folder> is a private space
// or a page's folder: the rule says what the store may name, who may
// write there is decided above it (who reads a task file: the task
// store's Owners).
func fileOK(rel string) bool {
	if _, ok := safeSlug(rel); ok || taskfiles.TaskRel(rel, taskFolderOwner()) {
		return true
	}
	name, ok := place.UploadIn(rel, pagefiles.UploadFolderPart)
	return ok && pagefiles.UploadNamed(name)
}

// taskFolderOwner: whose task files the folder holds, as the task
// store reads a folder (taskfiles.Store.FolderOwner): the shared owner's
// folder (place.OwnerFolder, the main folder) the shared owner's, any other
// place.FolderOwner's; the no one's folder (place.NoOwnersFolder) no one's.
// So main/_tasks/ is the shared owner's, and _tasks/ at the top no one's.
func taskFolderOwner() func(folder string) (Owner, bool) {
	return func(folder string) (Owner, bool) {
		if folder != place.NoOwnersFolder && folder == place.OwnerFolder(taskmodel.SharedOwner()) {
			return taskmodel.SharedOwner(), true
		}
		return place.FolderOwner(folder)
	}
}

// PageStore: the wiki's pages as its store keeps them (store.OpenPages),
// held to the name rules SafePath holds a slug to (pageRules) on every
// method: what content reads a page's text and lists the pages by.
// Open to the doors: a page a door has judged is read here; what lists by it
// asks who sees each.
//
//zone:door
func (ac *Access) PageStore() storage.Pages { return ac.wikiPages() }

// PagesUnopened: why the store of PageStore can't be opened, tried now where
// it isn't open; nil where it is.
func (ac *Access) PagesUnopened() error { return store.Unopened(ac.wikiPages()) }

// FileStore: the wiki's files as its store keeps them (storage.Files),
// held to the file rule (fileOK) on every method: what content reads an
// upload by, judged there (no link on the way or at its place).
func (ac *Access) FileStore() storage.Files { return ac.wikiPages().Files() }

// wikiPages: PageStore with what access asks of the store beside the
// pages: Taken (FolderLies) and PagePath (SafePath).
func (ac *Access) wikiPages() store.Pages { return ac.Store.OpenPages(ac.pageRules()) }

// WikiRoot: the wiki's folder, its symlinks followed (cfg.Data is so from
// the start, but a test may set another), which SafePath finds pages in;
// kept in wikiRoots.
func (ac *Access) WikiRoot() string {
	ac.wikiRoots.Lock()
	defer ac.wikiRoots.Unlock()
	if ac.wikiRoots.data != ac.Cfg.Data || ac.wikiRoots.root == "" {
		ac.wikiRoots.data, ac.wikiRoots.root = ac.Cfg.Data, pagedisk.ResolvePath(ac.Cfg.Data)
	}
	return ac.wikiRoots.root
}

// IterPages lists every page, as the store lists the whole wiki
// (Pages.Names of storage.Whole): not in _* folders (assets, the tasks)
// or hidden ones (.zone, .git), which it doesn't walk into, nor what
// SafePath opens no page by: a symlink (to a file or a folder; whoever
// reads the list reads its files), a name the file system wouldn't read
// as written, a "~" anywhere but first in a user's folder
// (UserMarkPlaced). A page the store couldn't read is left out and
// logged, and of a listing that failed as a whole what it handed out is
// kept, every store's pages but those of one that can't be listed
// (walkStore): what decides on the whole of a folder lists it itself
// (folderPages), and what is shown to a user asks PagesAround.
// Open to the doors: a count or a check over every page; what is shown to
// someone is asked first (CanSee).
//
//zone:door
func (ac *Access) IterPages() []pagefiles.PageFile {
	var out []pagefiles.PageFile
	ac.WalkPages("", func(p pagefiles.PageFile) bool { out = append(out, p); return true }, nil)
	return out
}

// PagesAround: ListedAround's pages, for what is shown to user where a part
// that couldn't be listed is left out (logged).
func (ac *Access) PagesAround(user Asker) []pagefiles.PageFile {
	pages, _ := ac.ListedAround(user)
	return pages
}

// ListedAround: every page, whoever may see it, for what is told to user,
// and unlisted, the folders of the places they see whose pages couldn't
// all be listed ([""]: any of them): whether a page there is isn't known,
// so nothing is said of it as not there. Where the listing of the whole
// wiki failed, what it handed out and every page of the places user sees,
// each listed by itself (seenParts), so that one that can't be read takes
// no other's pages away, in a store that keeps the wiki whole too; one
// they don't see is in the log alone.
// Open to the doors: a tool judges links by it, and says of the unlisted
// only the asker's own places.
//
//zone:door
func (ac *Access) ListedAround(user Asker) (pages []pagefiles.PageFile, unlisted []string) {
	unlisted = ac.around(user, func(in storage.Scope, see func(storage.PageInfo) bool) error {
		err := ac.wikiPages().Names(context.Background(), in, func(slug string) bool { return see(storage.PageInfo{Slug: slug}) })
		if err != nil {
			oplog.Logf("the pages couldn't all be listed: %v", err)
		}
		return err
	}, func(pi storage.PageInfo) { pages = append(pages, ac.pageFile(pi.Slug)) })
	return pages, unlisted
}

// ListedStatsAround: ListedAround with each page's times and stamp, for what goes
// on to every page's title or links, so that no space is asked again for
// each. A page whose file is there but couldn't be looked at
// (storage.Skipped's Unread) is among them without a stamp, so that no link
// to it is called broken; its text is read, or not, when it is asked for.
// failed is told each listing's error, for the log (Shared.StatsAround's).
// The doors take Shared.StatsAround, which logs a page that can't be looked
// at once, not at each call.
func (ac *Access) ListedStatsAround(user Asker, failed func(error)) (pages []pagefiles.PageStat, unlisted []string) {
	unlisted = ac.around(user, func(in storage.Scope, see func(storage.PageInfo) bool) error {
		err := ac.wikiPages().List(context.Background(), in, see)
		if skipped, ok := storage.SkippedOf(err); ok {
			for _, slug := range skipped.Unread {
				see(storage.PageInfo{Slug: slug})
			}
		}
		if err != nil {
			failed(err)
		}
		return err
	}, func(pi storage.PageInfo) {
		pages = append(pages, pagefiles.PageStat{PageFile: ac.pageFile(pi.Slug), Mtime: pi.Modified, Created: pi.Created, At: pi.At})
	})
	return pages, unlisted
}

// around: ListedAround's listings, each made by pages, every page they give
// handed to add once; and its unlisted. pages logs what fails.
func (ac *Access) around(user Asker, pages func(storage.Scope, func(storage.PageInfo) bool) error, add func(storage.PageInfo)) (unlisted []string) {
	ac.PageWalks.Add(1)
	there := map[string]bool{}
	list := func(in storage.Scope) error {
		err := pages(in, func(pi storage.PageInfo) bool {
			if !there[pi.Slug] {
				there[pi.Slug] = true
				add(pi)
			}
			return true
		})
		if storage.OnlyPagesSkipped(err) {
			return nil
		}
		return err
	}
	if list(storage.Whole()) == nil {
		return nil
	}
	parts, err := ac.seenParts(user)
	if err != nil {
		oplog.Logf("the places %q sees couldn't be told: %v", user.Name, err)
		return []string{""}
	}
	for _, folder := range slices.Sorted(maps.Keys(parts)) {
		if list(parts[folder]) != nil {
			unlisted = append(unlisted, folder)
		}
	}
	return unlisted
}

// seenParts: what user sees of the wiki in the parts that are listed each
// by itself, by their folder: each seen place's (seenStores).
func (ac *Access) seenParts(user Asker) (map[string]storage.Scope, error) {
	folders, err := ac.seenStores(user)
	parts := map[string]storage.Scope{}
	for _, folder := range folders {
		parts[folder] = storage.Under(folder)
	}
	return parts, err
}

// WalkPages: IterPages' walk, each page handed to page, which answers
// false to end it. A folder under ("" none) keeps it to the pages in that
// folder and below (storage.Under). One of the whole wiki is counted
// (PageWalks). When marked isn't nil, the walk is the disk's of the start
// (StartWalk's, which the store's Upkeep takes over: the storage design's
// B6.8), and what it skips for a "~" alone (UserMarkPlaced) is handed to
// marked, by its path as on disk: a page's file, or a folder's (with "/")
// that holds a page, nothing in it besides (StrayMarks).
func (ac *Access) WalkPages(under string, page func(pagefiles.PageFile) bool, marked func(rel string)) {
	if under == "" {
		ac.PageWalks.Add(1)
	}
	if marked != nil {
		ac.walkPages(under, func(string) bool { return false }, page, marked, nil)
		return
	}
	in := storage.Whole()
	if under != "" {
		in = storage.Under(under)
	}
	ac.walkStore(in, page)
}

// WalkMainPages: WalkPages' walk of the pages in the main space's folder
// alone (mainPagesScope). Not counted as a walk of the whole wiki.
func (ac *Access) WalkMainPages(page func(pagefiles.PageFile) bool) {
	ac.walkStore(ac.mainPagesScope(), page)
}

// IterPagesStrict: IterPages, or the error of a listing that failed as
// a whole or skipped a folder it couldn't go into (storage.Skipped's
// Folders: its pages never handed out), never read as no more pages: for
// what rewrites every page there is (the step to format 3), which would
// otherwise go on past those it never saw. A Skipped naming only pages (a page's name on something that is no
// file: no text, nothing in it to rewrite) is left out and logged, as
// IterPages leaves it out; one with an entry it doesn't name is the error.
func (ac *Access) IterPagesStrict() ([]pagefiles.PageFile, error) {
	return ac.pagesStrictIn(storage.Whole(), "")
}

// SeenPagesStrict: IterPagesStrict over what user sees alone (SeenScope,
// which holds only pages they may read), so that a store of a place they
// don't see is never listed, and a listing of it that fails refuses
// nothing. A listing of SeenScope's folders, or of a seen place's pages,
// that fails is the error, never fewer pages; an entry that is no page is
// passed over (pagesStrictIn), as the grep does. No place seen, no page
// (the zero Scope lists none). With a folder under ("" none), those in it
// or below alone, in any case, and only the space it lies in is listed
// where they see it (strictScope): in that space a folder skipped anywhere
// is still the error, as who writes there goes by its guides, one of which
// it may hide (writesUnread).
// Open to the doors: only the pages the asker sees, or an error.
//
//zone:door
func (ac *Access) SeenPagesStrict(user Asker, under string) ([]pagefiles.PageFile, error) {
	in, err := ac.strictScope(user, under)
	if err != nil {
		return nil, err
	}
	return ac.pagesStrictIn(in, under)
}

// PartPages: the pages of the parts of the wiki (EveryPart) whose place
// take says yes to, each part listed by itself, for what re-points links
// wherever a place's readers may be told (FollowsInto): a part take
// refuses is never listed, so one that can't be read is no matter there.
// unlisted: each part take accepts whose listing failed or skipped an
// entry, with the pages it did hand out among pages; what that means, and
// who is told (its folder's place: PlaceIn), is the caller's to say. The
// main space's part is listed too where take accepts the wiki's guide's
// place alone, which pages of it may be in (PlaceOf). Where the parts
// can't be told, the whole wiki is listed as one part of no folder, so the
// caller asks take of each page as well; parts that changed meanwhile are
// one unlisted too. Counted as one walk.
func (ac *Access) PartPages(take func(place.Place) bool) (pages []pagefiles.PageFile, unlisted []PartUnlisted) {
	ac.PageWalks.Add(1)
	list := func(folder string, in storage.Scope) {
		err := ac.wikiPages().Names(context.Background(), in, func(slug string) bool {
			pages = append(pages, ac.pageFile(slug))
			return true
		})
		if err != nil {
			unlisted = append(unlisted, PartUnlisted{Folder: folder, Err: err})
		}
	}
	parts, err := ac.EveryPart()
	if err != nil {
		list("", storage.Whole())
		return pages, unlisted
	}
	main := place.MainFolder()
	for _, folder := range parts {
		if take(ac.PlaceIn(folder)) || folder == main && take(ac.PlaceOf(path.Join(main, GuideSlug))) {
			list(folder, storage.Under(folder))
		}
	}
	if now, err := ac.EveryPart(); err != nil || !slices.Equal(now, parts) {
		unlisted = append(unlisted, PartUnlisted{Err: errPartsChanged})
	}
	return pages, unlisted
}

// PartUnlisted: a part of the wiki whose pages couldn't all be listed
// (PartPages): its folder ("": the whole wiki, or which part can't be
// told) and why. Its words name the folder: for the log, or who sees it.
type PartUnlisted struct {
	Folder string
	Err    error
}

func (u PartUnlisted) Error() string {
	return fmt.Sprintf("not every page could be listed in %q: %v", u.Folder, u.Err)
}

// Unwrap: why.
func (u PartUnlisted) Unwrap() error { return u.Err }

// WritablePagesStrict: SeenPagesStrict's pages, among which are all that
// user may write under the folder under ("" anywhere): for who writes the
// wiki's guide and is outside the main space, which they find no page of,
// the main space's too (the guide pulls in pages of it), never another
// place's: one that can't be listed refuses them nothing. The error too
// where a guide that couldn't be read keeps user from one of them now, so
// that no change of them all passes over it unsaid.
// Open to the doors: only the pages the asker sees or may write, or an
// error.
//
//zone:door
func (ac *Access) WritablePagesStrict(user Asker, under string) ([]pagefiles.PageFile, error) {
	in, err := ac.strictScope(user, under)
	if err != nil {
		return nil, err
	}
	main := place.MainFolder()
	guide := path.Join(main, GuideSlug)
	if (foldedIn(under, main) || foldedIn(main, under)) && ac.CanWrite(user, guide) && !ac.CanFind(user, guide) {
		in = in.And(ac.mainPagesScope())
	}
	pages, err := ac.pagesStrictIn(in, under)
	if slices.ContainsFunc(pages, func(p pagefiles.PageFile) bool { return ac.heldByUnreadGuide(user, p.Slug) }) {
		return nil, errGuideUnread
	}
	return pages, err
}

// errGuideUnread: why WritablePagesStrict lists nothing: which pages user
// may write can't be told.
var errGuideUnread = errors.New("a guide some of the pages may be part of couldn't be read")

// heldByUnreadGuide: user would write the page slug, no guide itself, but
// for a guide that couldn't be read (writesUnread).
func (ac *Access) heldByUnreadGuide(user Asker, slug string) bool {
	p := ac.PlaceOf(slug)
	return ac.Sees(p, user) && ac.Writes(p, user) && !ac.GuidePage(slug) && ac.GuideRefused(user, slug)
}

// strictScope: where user sees pages under the folder under: the folder of
// the space it lies in, where they see that space, so another's store that
// fails is no matter; else all they see (SeenScope).
func (ac *Access) strictScope(user Asker, under string) (storage.Scope, error) {
	if key, _, ok := place.CleanStoreOf(path.Join(under, "page")); ok {
		if folder := place.StoreFolder(key); ac.Sees(ac.PlaceIn(folder), user) {
			return storage.Under(folder), nil
		}
	}
	return ac.SeenScope(user)
}

// foldedIn: rel is the folder or lies in it, in any case; "" holds all.
func foldedIn(rel, folder string) bool {
	return folder == "" || strings.HasPrefix(strings.ToLower(rel)+"/", strings.ToLower(folder)+"/")
}

// pagesStrictIn: IterPagesStrict's listing of the pages in the scope in
// that lie under the folder under ("" all of them).
func (ac *Access) pagesStrictIn(in storage.Scope, under string) ([]pagefiles.PageFile, error) {
	ac.PageWalks.Add(1)
	var out []pagefiles.PageFile
	err := ac.wikiPages().Names(context.Background(), in, func(slug string) bool {
		if foldedIn(slug, under) {
			out = append(out, ac.pageFile(slug))
		}
		return true
	})
	if storage.OnlyPagesSkipped(err) {
		oplog.Logf("the pages were listed without some: %v", err)
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	return out, nil
}

// walkStore: the store's pages in the scope in, each handed to page until
// it answers false (listStore); a listing that failed as a whole is
// logged and ends the walk where it was.
func (ac *Access) walkStore(in storage.Scope, page func(pagefiles.PageFile) bool) {
	if err := ac.listStore(in, page); err != nil {
		oplog.Logf("the pages couldn't be listed: %v", err)
	}
}

// listStore: walkStore's walk, the error of a listing that failed as a
// whole returned; a page the store skipped (storage.Skipped) is left out
// and logged, as a list shown leaves it out.
func (ac *Access) listStore(in storage.Scope, page func(pagefiles.PageFile) bool) error {
	err := ac.wikiPages().Names(context.Background(), in, func(slug string) bool { return page(ac.pageFile(slug)) })
	if storage.OnlySkipped(err) {
		oplog.Logf("the pages were listed without some: %v", err)
		return nil
	}
	return err
}

// pageFile: the page slug, a name the store listed, with its file in the
// wiki's folder.
func (ac *Access) pageFile(slug string) pagefiles.PageFile {
	return pagefiles.PageFile{Path: filepath.Join(ac.Cfg.Data, filepath.FromSlash(slug)+".md"), Slug: slug}
}

// walkPages: the disk's walk of the start (StartWalk, WalkPages with
// marked), going into no folder skip names (by its path in
// the wiki), and when temp isn't nil each regular file in the folders it
// goes into whose name is a temp file's (atomicfile.IsTemp) handed to it
// by its path (StartWalk).
func (ac *Access) walkPages(under string, skip func(rel string) bool, page func(pagefiles.PageFile) bool, marked func(rel string), temp func(p string)) {
	root := ac.Cfg.Data
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && skip(rel) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return pagedisk.WalkPagesFolder(p, rel, d.Name(), under, marked)
		}
		if temp != nil && d.Type().IsRegular() && atomicfile.IsTemp(d.Name()) {
			temp(p)
			return nil
		}
		return pagedisk.WalkPagesFile(p, rel, d.Name(), under, page, marked)
	})
}

// StartWalk: the start's one walk of the wiki (counted as WalkPages'):
// StrayMarks, and the paths of the temp files in the folders IterPages
// goes into (atomicfile.IsTemp: regular files, no link, nothing in a
// hidden or Zonewiki's own folder), for the start to take away those of
// writes a kill cut off (SweepAtStart).
// Open to the doors: the start warns of the marks and sweeps the temp files:
// it answers no request.
//
//zone:door
func (ac *Access) StartWalk() (marks, temps []string) {
	ac.PageWalks.Add(1)
	ac.walkPages("", func(string) bool { return false }, func(pagefiles.PageFile) bool { return true },
		func(rel string) { marks = append(marks, rel) }, func(p string) { temps = append(temps, p) })
	slices.Sort(marks)
	return marks, temps
}

// SortedPages: every page of the wiki (IterPages), by slug, whoever may see
// it: what shows them to someone asks first (CanSee).
// Open to the doors: a count or a check over every page; what is shown to
// someone is asked first (CanSee).
//
//zone:door
func (ac *Access) SortedPages() []pagefiles.PageFile { return pagefiles.SortPages(ac.IterPages()) }
