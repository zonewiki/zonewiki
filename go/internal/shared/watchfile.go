// The watch file (Watching pages in docs/spec/navigation.md): what a user
// watches, has seen and is told of, their file .zone/watch/<user>.json, its
// cache (watchStore), reading and changing it, and its keys following a
// page's move. Content's: the task news, the list following and Changes
// read it for answers. What counts as news, and telling, stay in news's watch.go.

package shared

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// Watched: what a user watches and what they have seen of it, their file
// .zone/watch/<user>.json. Watch: a page by its slug, a folder by its path
// with a "/" after it (every page in it, those made later too), each with
// when the watch began (unix seconds): what was there before is no news.
// Seen: of a watched page, the commit that was its last when the user last
// looked at it (or began to watch it); of a shared guide (GuideTold), watched or not,
// the one they last looked at (news's guidenews.go).
// Open to the doors as a type they are handed.
//
//zone:door
type Watched struct {
	Watch map[string]int64  `json:"watch"`
	Seen  map[string]SeenAt `json:"seen,omitempty"`
	// Mail: the kinds of mail the user turned on (MailKinds in users.go),
	// on Settings, Notifications. Kept here, with what they watch: theirs
	// alone, no commit, and a viewer's as anyone's.
	Mail []string `json:"mail,omitempty"`
	// Mentions: the pages that name the user since they last opened them
	// (news's mentions.go), by slug.
	Mentions map[string]PageMention `json:"mentions,omitempty"`
	// Read: what the user marked read on Updates without opening it, for
	// Mark unread and Undo there (MarkReadUndo).
	Read *MarkReadUndo `json:"read,omitempty"`
	// Lists: the task lists the user follows (listfollow.go), by
	// ListFollowKey, each with the minute they began (as a history entry
	// has it, "2006-01-02T15:04"): what was
	// there before is no news. Unfollowed: the tasks in a list they follow
	// that they no longer follow, by id.
	Lists      map[string]string `json:"lists,omitempty"`
	Unfollowed []string          `json:"unfollowed,omitempty"`
	// Asks: who asked to join a space the user owns (spaces' spaceask.go), by
	// askKey: the message and what stops a second ask, kept for a day.
	Asks map[string]SpaceAsk `json:"asks,omitempty"`
	// Editor: the editor the user last switched to (people.EditorVisual
	// or people.EditorMarkdown), which overrides the wiki's default
	// (EditorOf); "": none chosen. Another value is kept as it is and read
	// as none.
	Editor string `json:"editor,omitempty"`
	// Pins: the spaces the user pinned to the sidebar (PinsOf), each by its
	// folder, which tells a made space ("journal") from a private one
	// ("~/alice/journal"). One they are no longer in stays, and shows
	// nowhere: whoever reads them takes only those of a space they are in.
	// nil: they never chose; empty ("pins": []): they chose none.
	Pins []string `json:"pins,omitzero"`
	// extra: keys this version doesn't know (a newer one wrote them), as
	// the file had them, written back as they were.
	extra map[string]json.RawMessage `json:"-"`
}

// watchedKeys: Watched without its JSON methods, for them.
type watchedKeys Watched

// UnmarshalJSON reads a watch file, its keys extra doesn't hold too.
func (w *Watched) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, (*watchedKeys)(w)); err != nil {
		return err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	t := reflect.TypeFor[watchedKeys]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		delete(all, name)
	}
	if len(all) > 0 {
		w.extra = all
	}
	return nil
}

// MarshalJSON writes a watch file, extra's keys among its own.
func (w Watched) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(watchedKeys(w))
	if err != nil || len(w.extra) == 0 {
		return b, err
	}
	all := maps.Clone(w.extra)
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	return json.Marshal(all)
}

// MarkReadUndo: what Mark read on Updates took, so that it can be put back:
// the mentions as they were, and of a watched page what the user had seen
// of it before (the zero SeenAt for nothing). Kept for readBackKept after
// the last of them, At.
// Open to news, which puts it back.
//
//zone:door news
type MarkReadUndo struct {
	At       int64                  `json:"at"`
	Mentions map[string]PageMention `json:"mentions,omitempty"`
	Seen     map[string]SeenAt      `json:"seen,omitempty"`
}

// readBackKept: how long what was marked read can be marked unread again.
const readBackKept = 24 * time.Hour

// SeenAt: a commit a user has seen a page up to: its time (unix seconds)
// and which it was, since the history's times are whole seconds and a page
// can be changed twice in one.
// Open to the doors as a type they are handed.
//
//zone:door
type SeenAt struct {
	At  int64  `json:"at"`
	Sha string `json:"sha,omitempty"`
}

// after: a commit made at that time is after the one seen, and not it.
func (s SeenAt) after(at int64, sha string) bool {
	return at >= s.At && (s.Sha == "" && at > s.At || s.Sha != "" && sha != s.Sha)
}

// WatchDir: the folder of the users' watch files (WatchPath), in
// Zonewiki's state folder.
func (sh *Shared) WatchDir() string { return sh.StatePath("watch") }

// WatchPath: user's watch file, "" for a name that is no file's; other
// packages' tests reach the file by it rather than spell out its place.
func (sh *Shared) WatchPath(user string) string {
	if user == "" || user != filepath.Base(user) || strings.HasPrefix(user, ".") {
		return ""
	}
	return filepath.Join(sh.WatchDir(), user+".json")
}

// loadWatches reads every user's file, once for a wiki's folder
// (watchStore locked). A file that can't be read is no watches until it
// can (ChangeWatches reads it again), and is never written over
// (watchStore.unread). A folder that can't be listed is unread under the
// name "", which is no user's (Watchers says so to a move), and is
// tried again each time until it can be.
func (sh *Shared) loadWatches() {
	dir := sh.WatchDir()
	loaded := sh.WatchStore.By != nil && sh.WatchStore.dir == dir
	if _, unlisted := sh.WatchStore.unread[""]; loaded && !unlisted {
		return
	}
	entries, err := os.ReadDir(dir)
	unlisted := err != nil && !errors.Is(err, os.ErrNotExist)
	if loaded && unlisted {
		return
	}
	sh.WatchStore.dir, sh.WatchStore.By, sh.WatchStore.follows = dir, map[string]*Watched{}, nil
	sh.WatchStore.unread = map[string]time.Time{}
	if unlisted {
		sh.watchUnread("", err)
	}
	for _, e := range entries {
		user, isJSON := strings.CutSuffix(e.Name(), ".json")
		if e.IsDir() || !isJSON {
			continue
		}
		if w, err := ReadWatched(filepath.Join(dir, e.Name())); err != nil {
			sh.watchUnread(user, err)
		} else if !w.Empty() {
			sh.WatchStore.By[user] = w
		}
	}
}

// ReadWatched: the watch file at path; an error for one that isn't there
// (os.ErrNotExist) or can't be read. An empty one (0 bytes) is no watches
// and no error, so the next change writes it again: a write a crash of the
// host cut off (atomicfile.Write doesn't sync), with nothing in it to keep.
// Open to content, which reads the watch file.
//
//zone:door content
func ReadWatched(path string) (*Watched, error) {
	raw, err := os.ReadFile(path)
	w := &Watched{}
	if err == nil && len(raw) > 0 {
		err = json.Unmarshal(raw, w)
	}
	return w, err
}

// watchUnread: user's file was there and couldn't be read (err), which no
// write goes over; logged once while it stays so (watchStore locked). ""
// is the folder of all of them (loadWatches).
func (sh *Shared) watchUnread(user string, err error) {
	if _, was := sh.WatchStore.unread[user]; !was {
		oplog.Logf("watching: what %s watches can't be read, and isn't written over until it can: %v", cmp.Or(user, "anyone"), err)
	}
	sh.WatchStore.unread[user] = sh.Now()
}

// rereadWatched: user's file at path read again, one that wasn't loaded
// or didn't read (watchStore locked): taken if it reads, none if it isn't
// there; ok false while it can't be read.
func (sh *Shared) rereadWatched(user, path string) (w *Watched, ok bool) {
	w, err := ReadWatched(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		sh.watchUnread(user, err)
		return nil, false
	}
	delete(sh.WatchStore.unread, user)
	if !w.Empty() {
		sh.WatchStore.By[user] = w
	}
	sh.WatchStore.follows = nil
	return w, true
}

// Empty: the file holds nothing: no watch, no look at a page, no
// mail turned on, no mention, no choice of pins (none chosen is one).
func (w Watched) Empty() bool {
	return len(w.Watch) == 0 && len(w.Seen) == 0 && len(w.Mail) == 0 && len(w.Mentions) == 0 && w.Read == nil && len(w.Lists) == 0 && len(w.Unfollowed) == 0 &&
		len(w.Asks) == 0 && len(w.extra) == 0 && w.Editor == "" && w.Pins == nil
}

// clone: a copy that shares no map with w, Watch and Seen made where w has
// none. Every field: ChangeWatches writes it.
func (w Watched) clone() Watched {
	out := Watched{Watch: make(map[string]int64, len(w.Watch)), Seen: make(map[string]SeenAt, len(w.Seen)), Mail: slices.Clone(w.Mail),
		Mentions: maps.Clone(w.Mentions), Asks: maps.Clone(w.Asks), Lists: maps.Clone(w.Lists), Unfollowed: slices.Clone(w.Unfollowed),
		extra: maps.Clone(w.extra), Editor: w.Editor, Pins: slices.Clone(w.Pins)}
	for k, v := range w.Watch {
		out.Watch[k] = v
	}
	for k, v := range w.Seen {
		out.Seen[k] = v
	}
	if w.Read != nil {
		out.Read = &MarkReadUndo{At: w.Read.At, Mentions: maps.Clone(w.Read.Mentions), Seen: maps.Clone(w.Read.Seen)}
	}
	return out
}

// WatchesOf: what user watches (a copy); nothing for one who watches
// nothing, or whose file can't be read (read again here at most once a
// minute, so one repaired is shown without a write).
func (sh *Shared) WatchesOf(user string) Watched {
	sh.WatchStore.Lock()
	defer sh.WatchStore.Unlock()
	sh.loadWatches()
	if at, unread := sh.WatchStore.unread[user]; unread && sh.Now().Sub(at) >= time.Minute {
		sh.rereadWatched(user, sh.WatchPath(user))
	}
	if w := sh.WatchStore.By[user]; w != nil {
		return w.clone()
	}
	return Watched{}
}

// GuideTold: the page slug is a guide whose changes are told to who reads
// it without a watch (SharedGuide; news's guidenews.go): what was seen of it is kept
// whether it is watched or not, and it is never told as a watched page.
func (sh *Shared) GuideTold(slug string) bool { return sh.SharedGuide(slug) }

// ChangeWatches changes user's watches under the store's lock and writes
// their file (none for one who watches nothing any more, has no mail
// turned on and no mention unread). change says
// whether it changed anything. A file that was there and couldn't be read
// is left as it is, and nothing is changed (logged once, watchUnread):
// ok false; so where the change couldn't be written (logged once while it
// stays so). change is given a copy, which counts only once it is written:
// what is in memory is what the file says.
func (sh *Shared) ChangeWatches(user string, change func(w *Watched) bool) (ok bool) {
	path := sh.WatchPath(user)
	if path == "" {
		return false
	}
	sh.WatchStore.Lock()
	defer sh.WatchStore.Unlock()
	sh.loadWatches()
	w := sh.WatchStore.By[user]
	if _, unread := sh.WatchStore.unread[user]; w == nil || unread {
		// None loaded: read the file now, so that one repaired since, or
		// kept from the load by a passing error, is taken, not written over.
		if w, ok = sh.rereadWatched(user, path); !ok {
			return false
		}
	}
	to := w.clone()
	w = &to
	if !change(w) {
		return true
	}
	// What was marked read long ago, or is all put back, is kept no longer.
	if r := w.Read; r != nil && (len(r.Mentions)+len(r.Seen) == 0 || sh.Now().Unix()-r.At > int64(readBackKept/time.Second)) {
		w.Read = nil
	}
	maps.DeleteFunc(w.Asks, func(_ string, a SpaceAsk) bool { return !a.Fresh(sh) })
	for slug := range w.Seen { // a look at what is no longer watched says nothing, but of a guide, told without a watch
		if _, ok := w.Covers(slug); !ok && !sh.GuideTold(slug) {
			delete(w.Seen, slug)
		}
	}
	return sh.writeWatches(user, path, w)
}

// writeWatches writes w as user's watches to their file at path (none for
// an empty one), and then takes it into memory; ok false where it can't be
// written, logged once a cause until a write of theirs goes through: a page they
// look at tries again each time (watchStore locked).
func (sh *Shared) writeWatches(user, path string, w *Watched) (ok bool) {
	var err error
	if w.Empty() {
		if err = os.Remove(path); os.IsNotExist(err) {
			err = nil
		}
	} else {
		var text []byte
		if text, err = json.MarshalIndent(w, "", "  "); err == nil {
			err = atomicfile.WriteOwnerOnly(path, string(text)+"\n")
		}
	}
	if err != nil {
		// The cause alone: err names a temporary file, another each time.
		for u := errors.Unwrap(err); u != nil; u = errors.Unwrap(err) {
			err = u
		}
		sh.WatchStore.said.Failed(user, "write", fmt.Sprintf("watching: a change of what %s watches could not be written to %s, and isn't kept: %v", user, path, err))
		return false
	}
	sh.WatchStore.said.Answered(user, "write")
	sh.WatchStore.follows = nil
	if w.Empty() {
		delete(sh.WatchStore.By, user)
	} else {
		sh.WatchStore.By[user] = w
	}
	return true
}

// KeepWatches: ChangeWatches for an operation that is that change alone:
// where it couldn't be kept, the error says that nothing was changed (why
// is in the log).
func (sh *Shared) KeepWatches(user string, change func(w *Watched) bool) error {
	if sh.ChangeWatches(user, change) {
		return nil
	}
	return pagefiles.NothingWritten("the file of what you watch and follow couldn't be read, or couldn't be saved", errors.New("see Zonewiki's log"))
}

// FolderKey: a folder as a watch names it.
// Open to the doors as a pure function: a key, nothing read.
//
//zone:door
func FolderKey(folder string) string { return folder + "/" }

// Covers: the page slug is watched, by itself or by a folder it is in,
// and since when (the earliest of them).
func (w Watched) Covers(slug string) (since int64, ok bool) {
	take := func(at int64) {
		if !ok || at < since {
			since, ok = at, true
		}
	}
	if at, found := w.Watch[slug]; found {
		take(at)
	}
	for i := 0; i < len(slug); i++ {
		if slug[i] == '/' {
			if at, found := w.Watch[slug[:i+1]]; found {
				take(at)
			}
		}
	}
	return since, ok
}

// FolderOf: the watched folder the page slug is in (the nearest), "" for
// none.
func (w Watched) FolderOf(slug string) string {
	for i := len(slug) - 1; i > 0; i-- {
		if slug[i] == '/' {
			if _, ok := w.Watch[slug[:i+1]]; ok {
				return slug[:i]
			}
		}
	}
	return ""
}

// Folders: w watches a folder (then every page is asked, not only those
// named).
func (w Watched) Folders() bool {
	for key := range w.Watch {
		if strings.HasSuffix(key, "/") {
			return true
		}
	}
	return false
}

// Pathspecs: what w watches as git names it (a page's file, a folder with
// its "/"), A–Z; with under only what is in that folder, and of a watched
// folder around it the folder under.
func (w Watched) Pathspecs(under string) []string {
	var paths []string
	for key := range w.Watch {
		folder, isFolder := strings.CutSuffix(key, "/")
		switch {
		case isFolder && under != "" && InFolder(under, folder):
			paths = append(paths, under+"/")
		case isFolder && InFolder(folder, under):
			paths = append(paths, key)
		case !isFolder && (under == "" || strings.HasPrefix(key, under+"/")):
			paths = append(paths, key+".md")
		}
	}
	sort.Strings(paths)
	return slices.Compact(paths)
}

// MayWatch: user is someone who can watch: a user, by name. An asker of
// no name and a public wiki's visitor are no one. A viewer watches as
// anyone: it changes nothing of the wiki.
func (sh *Shared) MayWatch(user access.Asker) bool {
	return user.Name != "" && user.Name != store.Visitor
}

// EditorOf: the editor a page opens in for user, people.EditorVisual or
// people.EditorMarkdown: the one they chose (their watch file's), else the
// wiki's default (s.Editor), else markdown. Who may not watch (a visitor,
// no one) has no file to choose by, so gets the default: "_visitor" would
// be a file's name (WatchPath), and none is read for it.
func (sh *Shared) EditorOf(user access.Asker, s *people.Settings) string {
	chosen := ""
	if sh.MayWatch(user) {
		chosen = people.EditorChoice(sh.WatchesOf(user.Name).Editor)
	}
	if chosen == "" {
		chosen = people.EditorChoice(s.Editor)
	}
	if chosen == "" {
		return people.EditorMarkdown
	}
	return chosen
}

// PinsOf: the spaces user pinned to the sidebar, by their folders (Pins),
// those they have left since too: the sidebar takes the ones it has; nil while
// they never chose, empty where they chose none. nil for who may not watch, as
// EditorOf.
func (sh *Shared) PinsOf(user access.Asker) []string {
	if !sh.MayWatch(user) {
		return nil
	}
	return sh.WatchesOf(user.Name).Pins
}

// PinsUnread: the file with user's pins couldn't be read when it was last
// tried, so PinsOf gives nil and none can be changed (ChangeWatches).
func (sh *Shared) PinsUnread(user access.Asker) bool {
	if !sh.MayWatch(user) {
		return false
	}
	sh.WatchStore.Lock()
	defer sh.WatchStore.Unlock()
	sh.loadWatches()
	_, unread := sh.WatchStore.unread[user.Name]
	_, unlisted := sh.WatchStore.unread[""]
	return unread || unlisted && sh.WatchStore.By[user.Name] == nil
}

// OwnChange: a commit by this author (name and email as git has them),
// marked m (its assistant, "" for none, and its co-writers), is user's
// own doing: Zonewiki wrote it for them (history.WrittenFor), not an
// assistant, which is no news to them, and no one else co-wrote it. What
// their assistant wrote is news: they see what it did (First-class for
// people and for their assistants in AGENTS.md); so is what another
// wrote into it (CommitMark.OthersWith).
// Open to news as a pure function of a commit.
//
//zone:door news
func OwnChange(user access.Asker, author, email string, m history.CommitMark) bool {
	return !m.ByAssistant() && !m.OthersWith(user.Name) && history.WrittenFor(user.Name, author, email)
}

// Newer: the commit sha, made at that time by author and email (marked
// m: through an assistant, with co-writers) on the page slug, is one
// user hasn't seen: not their own, made since the watch began (in its
// second counts: a change is rather told twice than not) and after the
// commit they last saw.
func (w Watched) Newer(user access.Asker, slug string, at int64, sha, author, email string, m history.CommitMark) bool {
	since, ok := w.Covers(slug)
	return ok && at >= since && w.Seen[slug].after(at, sha) && !OwnChange(user, author, email, m)
}

// Unseen: the commit sha, the last one of the guide slug (GuideTold), is
// news to user: not the one they last saw of it, whatever the two's times
// (one made by hand can be dated before it, or come after one of a clock
// that was ahead), and not their own; any where they saw none.
func (w Watched) Unseen(user access.Asker, slug, sha, author, email string, m history.CommitMark) bool {
	return w.Seen[slug].Sha != sha && !OwnChange(user, author, email, m)
}

// WatchesMoved: pages moved by mover (slug → new slug), and with folder
// their folder to newFolder: every user's watches of them, and the
// mentions unread on them, follow, as the links do. With a folder, what follows is what moved: the watch of each
// page, of the folder itself and of every folder inside it that held a
// page that moved. A watch of a folder in it that held none stays where it
// is (nothing of it moved, and under its new name it could be a watch of a
// place the mover has nothing in: x/ops/, x/ moved to spaces), and so does
// a page's that is no more (deleted: it is restored where it was). Nor
// does a folder's watch follow from or to a name the mover couldn't have
// named to watch (WatchesFolder): an assistant's connection given less
// carries none to a folder it doesn't reach, nor away from one (spaces/
// itself, moved with its one group's pages); nor, where a move is in place
// only in part, the watch of a page still at its old name (moves has it at
// itself), or of a folder that holds one; nor the watch of mover's own
// private space whole (OwnPrivateTop), which stays, as the space does: at
// another space's top it would be a watch of all of that. all: the folder is a place's
// own and moved whole (a group renamed, or ended with its pages moved to
// the wiki): every watch in it follows. A user's key follows only where
// they see the new name; where they don't, it is dropped, with what they
// saw of the page and their unread mentions on it (a page moved into a
// space they aren't in: under the old name it would lead nowhere, or to a
// page made there later, and under the new it would name a space they
// aren't in). ok false: a user's watches couldn't be read or written
// (ChangeWatches; a file unread is tried again: Watchers), theirs
// left as they were.
func (sh *Shared) WatchesMoved(mover access.Asker, moves map[string]string, folder, newFolder string, all bool) (ok bool) {
	to := sh.watchMoveTo(mover, moves, folder, newFolder, all)
	// A key follows only where its user sees the new name (signed in:
	// signedIn), else it is dropped: it would name a page of a space they
	// aren't in.
	// spaces/ itself is no one's place and tells no one anything (what a
	// watch of it lists is what its user sees below it): a watch of it
	// follows for everyone.
	// One snapshot of the settings for the whole move, with the member
	// lists read under it, so a reload meanwhile can't mix old lists with
	// new facts about the users.
	s := sh.Settings()
	lists := map[place.Place]watchPlaceList{} // each place's member list, read once a move
	users, listed := sh.Watchers()
	ok = listed
	for _, user := range users {
		if !sh.ChangeWatches(user, moveWatchKeys(sh.watcherMoveTo(s, user, lists, to))) {
			ok = false
		}
	}
	return ok
}

// Watchers: whose watches a move of what they name changes: every user's
// who watches something, and each one's whose file couldn't be read
// (ChangeWatches reads it again, ok false while it can't), A–Z. listed
// false: their folder can't be listed, so there may be more.
func (sh *Shared) Watchers() (names []string, listed bool) {
	sh.WatchStore.Lock()
	defer sh.WatchStore.Unlock()
	sh.loadWatches()
	names = slices.Collect(maps.Keys(sh.WatchStore.By))
	for user := range sh.WatchStore.unread {
		if user != "" && sh.WatchStore.By[user] == nil {
			names = append(names, user)
		}
	}
	_, unlisted := sh.WatchStore.unread[""]
	slices.Sort(names)
	return names, !unlisted
}

// heldFolders: the folders' keys with a page that moved (moves) in them,
// and the folder's own.
func heldFolders(moves map[string]string, folder string) map[string]bool {
	held := map[string]bool{}
	if folder != "" {
		held[folder+"/"] = true
	}
	for slug := range moves {
		for i := range slug {
			if slug[i] == '/' {
				held[slug[:i+1]] = true
			}
		}
	}
	return held
}

// watchMoveTo: where WatchesMoved moves a watch's key, for every user, and
// whether it moves at all.
func (sh *Shared) watchMoveTo(mover access.Asker, moves map[string]string, folder, newFolder string, all bool) func(key string) (string, bool) {
	held, stay := heldFolders(moves, folder), map[string]string{}
	for slug, n := range moves {
		if n == slug {
			stay[slug] = n
		}
	}
	stays := heldFolders(stay, "")
	return func(key string) (string, bool) {
		if n, ok := moves[key]; ok {
			return n, n != key
		}
		if folder == "" || !strings.HasPrefix(key, folder+"/") || stays[key] {
			return "", false
		}
		n := newFolder + key[len(folder):]
		if !all && (!held[key] || key == folder+"/" && sh.OwnPrivateTop(mover, folder) || !sh.WatchesFolder(mover, strings.TrimSuffix(key, "/")) || !sh.WatchesFolder(mover, strings.TrimSuffix(n, "/"))) {
			return "", false
		}
		return n, true
	}
}

// watchPlaceList: a place's member list as WatchesMoved read it, and
// whether it could.
type watchPlaceList struct {
	list people.MemberList
	ok   bool
}

// watcherMoveTo: to, for the watcher user under the settings s: a key whose
// new name they wouldn't see signed in moves to "" (dropped). lists: the
// places' member lists read so far in the move.
func (sh *Shared) watcherMoveTo(s *people.Settings, user string, lists map[place.Place]watchPlaceList, to func(string) (string, bool)) func(key string) (string, bool) {
	back := sh.SignedIn(s, user)   // asked as if signed in: once a watcher
	sees := map[place.Place]bool{} // and once a place
	return func(key string) (string, bool) {
		n, ok := to(key)
		if !ok {
			return "", false
		}
		if access.SpacesFolderKey(n) {
			return n, true
		}
		p := sh.PlaceOf(n)
		if folder, isFolder := strings.CutSuffix(n, "/"); isFolder {
			p = sh.PlaceIn(folder)
		}
		seen, done := sees[p]
		if !done {
			l, read := lists[p]
			if !read {
				l.list, l.ok = s.MembersIn(p)
				lists[p] = l
			}
			seen = back != nil && l.ok && l.list.UserIn(back, user)
			sees[p] = seen
		}
		if !seen {
			return "", true // dropped (moveMapKeys)
		}
		return n, true
	}
}

// moveWatchKeys: the change of a user's watches that moves every key of
// theirs by to; whether one changed.
func moveWatchKeys(to func(string) (string, bool)) func(w *Watched) bool {
	return func(w *Watched) bool {
		changed := false
		changed = moveMapKeys(w.Watch, to)
		changed = moveMapKeys(w.Mentions, to) || changed
		if w.Read != nil {
			changed = moveMapKeys(w.Read.Mentions, to) || changed
			changed = moveMapKeys(w.Read.Seen, to) || changed
		}
		return moveMapKeys(w.Seen, to) || changed
	}
}

// moveMapKeys: the entries of m under the keys to names, under their new
// ones, and those it names "" for taken out; whether there were any.
func moveMapKeys[V any](m map[string]V, to func(string) (string, bool)) bool {
	moved := map[string]V{}
	changed := false
	for key, v := range m {
		if n, ok := to(key); ok {
			if n != "" {
				moved[n] = v
			}
			delete(m, key)
			changed = true
		}
	}
	for key, v := range moved {
		m[key] = v
	}
	return changed
}

// WatchesFolder: user may name the folder to watch: a folder of a place
// they see (access.FolderNameFor is NameKept); whether there
// are pages in it, the answer doesn't say. One rule for every asker,
// CanSee's: a folder of a place they don't see, made, listed but not made
// or no place at all, is none, and the store isn't asked of it, so the
// answer can't tell those apart (design 6e-probe). A connection given
// less than its user sees (Narrowed) names only a folder it reaches: what
// a user watches is theirs, one file for all their connections, so a watch
// of a place it wasn't given would be a change to what it wasn't let into.
// A folder no one's (spaces, spaces/~) is no folder to
// watch; one kept from before is still listed, and taken away by
// news.UnwatchKey.
func (sh *Shared) WatchesFolder(user access.Asker, folder string) bool {
	return folder != "" && sh.FolderNameFor(user, folder) == access.NameKept
}

// PageMention: a mention of a user on a page, in their watch file by the
// page's slug: when, by whom, and the commit that added the name.
// Open to the doors as a type they are handed.
//
//zone:door
type PageMention struct {
	At  int64  `json:"at"`
	By  string `json:"by"`
	Sha string `json:"sha,omitempty"`
	// Told: By told them of the page with Tell… (news's tell.go), not by naming
	// them in its text; Note: the line they wrote with it.
	Told bool   `json:"told,omitempty"`
	Note string `json:"note,omitempty"`
}

// SpaceAsk: an ask to join a space, at an owner's (Watched.Asks): when,
// the space's member list then (membersMark), and whether the owner marked
// it read on Updates (it still stops a second ask).
// Open to spaces, which keeps the asks to join.
//
//zone:door spaces
type SpaceAsk struct {
	At      int64  `json:"at"`
	Members string `json:"members"`
	Read    bool   `json:"read,omitempty"`
}

// askKept: how long an ask is kept, shown and stops a second one.
const askKept = 24 * time.Hour

// Fresh: the ask was made within askKept.
func (a SpaceAsk) Fresh(sh *Shared) bool {
	return sh.Now().Unix()-a.At < int64(askKept/time.Second)
}

// AskIn: the ask key at owner's, if their file holds one.
func (sh *Shared) AskIn(owner, key string) (SpaceAsk, bool) {
	sh.WatchStore.Lock()
	defer sh.WatchStore.Unlock()
	sh.loadWatches()
	if w := sh.WatchStore.By[owner]; w != nil {
		a, ok := w.Asks[key]
		return a, ok
	}
	return SpaceAsk{}, false
}

// InFolder: slug is the page folder or below it (case ignored).
// Open to the doors as a pure function of names.
//
//zone:door
func InFolder(slug, folder string) bool {
	if folder == "" {
		return true
	}
	slug, folder = strings.ToLower(slug), strings.ToLower(folder)
	return slug == folder || strings.HasPrefix(slug, folder+"/")
}

// signedIn: the settings s as they would be once the user of that name
// can sign in again: s itself for an account that can, else a copy in
// which theirs is disabled or waits for approval no more, their other
// facts (their groups, their role) as they are; nil for a name that is no
// account. Who a member list takes in under them (UserIn, as a place's
// people are: PlaceSeers) is whom a watch follows to the place
// (WatchesMoved): so no more than they see once back, and nothing to who
// isn't on a space's list (an admin too), and a watch doesn't stay on a
// page that is gone, which a page made under that name later would take
// up.
func (sh *Shared) SignedIn(s *people.Settings, name string) *people.Settings {
	u := s.Users[name]
	switch {
	case u == nil:
		return nil
	case !u.Disabled && !u.Pending: // as the settings file has it, pending is disabled too
		return s
	}
	sh.SignedInCopies.Add(1)
	them := *u
	them.Disabled, them.Pending = false, false
	back := s.WithUsers(maps.Clone(s.Users))
	back.Users[name] = &them
	return back
}

// ListFollowKey: a list as a watch file names it: its owner as text
// (Owner.String: "" everyone's, "@<group>" a group's) and its name,
// "#team", "@sales#leads".
// Open to the doors as a pure function: a key, nothing read.
//
//zone:door
func ListFollowKey(owner access.Owner, name string) string { return owner.String() + "#" + name }

// listFollowIndex: who follows which list, since when, and which tasks each
// unfollowed: the watch files turned around, for the rule's lookups per task.
type listFollowIndex struct {
	ByList     map[string]map[string]string // ListFollowKey → user → since
	Unfollowed map[string][]string          // task id → users
}

// ListFollowsLocked: the index, built from the watch files when one changed
// since (watchStore locked).
func (sh *Shared) ListFollowsLocked() *listFollowIndex {
	sh.loadWatches()
	if sh.WatchStore.follows != nil {
		return sh.WatchStore.follows
	}
	ix := &listFollowIndex{ByList: map[string]map[string]string{}, Unfollowed: map[string][]string{}}
	for user, w := range sh.WatchStore.By {
		for key, since := range w.Lists {
			if ix.ByList[key] == nil {
				ix.ByList[key] = map[string]string{}
			}
			ix.ByList[key][user] = since
		}
		for _, id := range w.Unfollowed {
			ix.Unfollowed[id] = append(ix.Unfollowed[id], user)
		}
	}
	sh.WatchStore.follows = ix
	return ix
}
