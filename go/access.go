// Who may see and change what (docs/spec/users.md): a page, a file, a task
// or a list is seen by who is in its place (place.go: what a place is and
// where it is kept; membership.go: who is in one), and changed by who sees
// it and changes anything at all (changesNothing: not a viewer, not a
// connection that only reads), a guide by an admin alone. Every route and
// tool that shows or changes a page, a task or a list asks here (canSee,
// canWrite, canSeePath, canSeeTask, canSeeList, canWriteList,
// canManageList), so the rule lives in one place.
// A write asks with what it writes (canWrite the page, canWriteList the
// list, place.writes and mayWriteTasksAt the place), never of the user
// alone: changesNothing and mayWriteTasks are this file's, and each use
// outside it is on a list (access_guard_test.go).
//
// What follows from who sees what is here too: the pages and folders an
// asker sees (visiblePages, seenFolders, seesIn), and a commit message with
// the paths and lists they don't see taken out (hideNames).
//
// This file, place.go and membership.go are the access files, and with
// placewords.go (how a place is said and shown) the access code. This file
// asks a place as any other code does: a place's kind and name are not read
// here, and no kept folder is put together here (access_guard_test.go).
package main

import (
	"cmp"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskfiles"
)

// A public wiki (ZONE_PUBLIC in the deployment's settings, with users;
// docs/spec/security.md, Public wikis): whoever isn't signed in is a
// visitor, who reads the shared pages (publicView) or edits them too
// (publicEdit). A visitor reaches only the routes in visitorRoutes
// (server.go), sees no task and no private page, and makes no notes, tasks
// or uploads. The checks give such a request the user visitor, which is no
// user's name (a name has no '_'), so every rule here that asks who a user
// is answers for a visitor as for a stranger.
const (
	publicView = "view"
	publicEdit = "edit"
	visitor    = "_visitor"
	// visitorAuthor: who a visitor's commits are by.
	visitorAuthor = "anonymous"
)

// publicMode: how the wiki is public now: publicView, publicEdit, or "" (it
// isn't: ZONE_PUBLIC unset, or no users to tell visitors from).
func (wk *Wiki) publicMode() string {
	if wk.cfg.Public == "" || wk.settings().Users == nil {
		return ""
	}
	return wk.cfg.Public
}

// visitorMsg: what a visitor is told about what only users do.
const visitorMsg = "Sign in to do this: without an account you can only read this wiki."

// keepsUnsaved: user may put the first file in the folder of a task no one
// has made yet (claimUnsaved): a user of the wiki who may write, whose
// private place is there for them, as such files are theirs alone until
// the task is made.
func (wk *Wiki) keepsUnsaved(user asker) bool {
	if !wk.hasPrivate(user) || wk.changesNothing(user) {
		return false
	}
	u := wk.settings().Users[user.Name]
	return u != nil && !u.Disabled
}

// writes: user changes what is kept there, asked beside sees (canWrite asks
// both) and never instead of it: whoever changes anything at all
// (changesNothing: not a viewer, not a connection that only reads), in
// whichever place. Asked of the place a write goes to, by every door that
// writes there or offers to, so that who may write where is said here and
// nowhere else. A page's or a file's write asks this; a task's or a list's
// mayWriteTasksAt, which a visitor never passes.
func (p place) writes(wk *Wiki, user asker) bool { return !wk.changesNothing(user) }

// uploadedBy: a waiting upload (a markdown import's, go/imports.go) by the
// user named by is user's: only its uploader sees it, applies it or
// cancels it, not an admin, never a visitor.
func uploadedBy(user asker, by string) bool {
	return user.Name != visitor && user.Name == by
}

// canSee: user may see the page slug: a shared page, one of their own, or
// one of a group they are in.
func (wk *Wiki) canSee(user asker, slug string) bool { return wk.placeOf(slug).sees(wk, user) }

// canWrite: user may change (create, edit, rename, delete) the page slug:
// the pages they may see, since everything shared is editable, but for a
// viewer (users.go: roleViewer), who changes nothing.
func (wk *Wiki) canWrite(user asker, slug string) bool {
	p := wk.placeOf(slug)
	return p.sees(wk, user) && p.writes(wk, user) && !wk.adminsOnly(user, slug)
}

// changesNothing: user reads and changes nothing, whatever it is: a viewer
// (the user's role), or an asker that was let only read (an assistant's
// read-only connection). The one place that says so: place.writes and
// mayWriteTasks ask it, so every write does.
func (wk *Wiki) changesNothing(user asker) bool {
	return user.ReadOnly || wk.settings().isViewer(wk, user.Name)
}

// noChangeMsg: what user, who changes nothing, is told when they try: a
// visitor signs in first, a viewer is one by their role, and otherwise it
// is a connection that was let only read.
func (wk *Wiki) noChangeMsg(user asker) string {
	switch {
	case user.Name == visitor:
		return visitorMsg
	case wk.settings().isViewer(wk, user.Name):
		return readOnlyMsg
	}
	return readOnlyConnectionMsg
}

// adminsOnly: slug is a shared guide (guidePage), which with users only an
// admin changes, and user isn't one. A guide is what every user's assistant
// is told to follow (mcptools.go: the wiki's guide in its instructions, a
// folder's before a write there), so whoever writes it steers them all: an
// editor, or an assistant that read a prompt injection, could have every
// assistant copy private pages into the open. A guide in a user's own
// private folder is theirs: only their assistant reads it. Without users
// there are no admins, and the wiki's one user writes its guides.
func (wk *Wiki) adminsOnly(user asker, slug string) bool {
	s := wk.settings()
	if s.Users == nil || s.isAdmin(user.Name) {
		return false
	}
	// A group's guide steers the assistant of every member, as a shared one
	// does everyone's: an admin's too, and of those only one who is in the
	// group sees it at all (canSee).
	if p := wk.placeOf(slug); !p.shared() && !p.forMembers() {
		return false
	}
	return wk.guidePage(slug)
}

// guidePage: slug is a guide: the wiki's (wiki-guide), a folder's
// (AGENTS.md, CLAUDE.md), or a page one of those pulls in with a line
// "@other.md" (guideText), there or not yet.
func (wk *Wiki) guidePage(slug string) bool {
	clean := path.Clean(slug)
	// In any case: where file names don't tell case apart, Wiki-Guide is wiki-guide.
	if strings.EqualFold(clean, guideSlug) || guideFiles[strings.ToLower(path.Base(clean))+".md"] {
		return true
	}
	p := wk.safePath(slug)
	return p != "" && wk.guideImports()[p]
}

func (wk *Wiki) guideImports() map[string]bool {
	wk.imports.Lock()
	defer wk.imports.Unlock()
	if wk.imports.files != nil && time.Since(wk.imports.at) < time.Second {
		return wk.imports.files
	}
	root := resolvePath(wk.cfg.Data)
	files := map[string]bool{}
	var follow func(guide string, depth int)
	follow = func(guide string, depth int) {
		text, err := readText(guide)
		if err != nil || depth >= importDepth {
			return
		}
		for _, line := range mdtext.SplitLines(text) {
			m := importRE.FindStringSubmatch(strings.TrimSpace(mdtext.LineBody(line)))
			if m == nil {
				continue
			}
			target := resolvePath(filepath.Join(filepath.Dir(guide), m[1]))
			if _, ok := relInside(root, target); ok && !files[target] {
				files[target] = true
				follow(target, depth+1)
			}
		}
	}
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			// Not private/: a guide there is its user's. groups/ is walked: a
			// group's guides, and what they pull in, are admins' too.
			if p != root && (strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") ||
				filepath.Dir(p) == root && strings.EqualFold(name, usersFolder())) {
				return filepath.SkipDir
			}
			return nil
		}
		if guideFiles[strings.ToLower(d.Name())] || filepath.Dir(p) == root && d.Name() == guideSlug+".md" {
			follow(p, 0)
		}
		return nil
	})
	wk.imports.files, wk.imports.at = files, time.Now()
	return files
}

// guideMsg: what an editor is told when they try to change a guide.
const guideMsg = "Only an admin of this wiki can change this page: it is a guide, which every user's assistant " +
	"follows (or a page a guide pulls in). Ask an admin of this wiki."

// groupGuideMsg: the same of a group's guide, which only an admin who is in
// the group changes.
const groupGuideMsg = "Only an admin of this wiki who is in the group can change this page: it is a guide, which the " +
	"assistant of everyone in the group follows (or a page a guide pulls in). Ask an admin to join the group."

// readOnlyWhy: why user, who sees slug, may not change it (readOnly): a
// visitor of a wiki that is public to read signs in first, a viewer changes
// nothing, nor does a connection that only reads, anyone else no guide.
func (wk *Wiki) readOnlyWhy(user asker, slug string) string {
	p := wk.placeOf(slug)
	if !p.writes(wk, user) {
		return wk.noChangeMsg(user)
	}
	if p.forMembers() {
		return groupGuideMsg
	}
	return guideMsg
}

// readOnly: user sees the page slug but may not change it: a viewer, or
// anyone but an admin on a guide (adminsOnly; readOnlyWhy says which).
// Refusals then say so (403, readOnlyMsg), as the page is there for them;
// one they can't see stays a 404.
func (wk *Wiki) readOnly(user asker, slug string) bool {
	return wk.canSee(user, slug) && !wk.canWrite(user, slug)
}

// readOnlyMsg: what a viewer is told when they try to change something
// shared.
const readOnlyMsg = "You can read this wiki but not change it: you are a viewer. Ask an admin of this wiki."

// errReadOnly: a viewer's change to something shared, refused.
var errReadOnly = refuseTextAs(refusedReadOnly, readOnlyMsg)

// canSeeTask: user may see the task t: who sees its place (ownerPlace):
// everyone a shared one, a user their own, a group's members the group's
// (an admin who is none of them doesn't, as an admin sees no private page).
// The store reads only the places a user sees (Store.Owners); this is for
// what holds every user's tasks, the search index and a task found by its
// id. A visitor sees no task.
func (wk *Wiki) canSeeTask(user asker, t *Task) bool {
	return wk.seesTasksAt(user, wk.ownerPlace(t.Owner))
}

// seesTasksAt: user sees the tasks and lists kept in the place p: who sees
// the place, and never a visitor, who sees no task. What canSeeTask and
// canSeeList ask, and search of a place's tasks all at once.
func (wk *Wiki) seesTasksAt(user asker, p place) bool {
	return user.Name != visitor && p.sees(wk, user)
}

// canSeeList: user may see the list l and the tasks in it: who sees its
// place, as for its tasks. To anyone else it is no list. A visitor sees no
// list. What lists, counts or names a list asks (taskLists gives only these).
func (wk *Wiki) canSeeList(user asker, l ListInfo) bool {
	return wk.seesTasksAt(user, wk.ownerPlace(l.Owner))
}

// canWriteList: user may change the tasks in the list l (make, change, move
// in or out): whoever sees it and writes the tasks kept where it is
// (mayWriteTasksAt). The list itself
// (rename, delete, its settings) is canManageList's. One place to ask, so
// that members or roles per list change this and canSeeList, and nothing
// else.
func (wk *Wiki) canWriteList(user asker, l ListInfo) bool {
	return wk.canSeeList(user, l) && wk.mayWriteTasksAt(user, wk.ownerPlace(l.Owner)) == nil
}

// canManageList: user may change the list itself: rename it, delete it,
// set its settings. A private list is its user's; a shared one, with users,
// its owners' (who made it: ListInfo.Owners) and every admin's. Whoever may
// write its tasks (canWriteList) and is neither leaves the list as it is:
// among a hundred people a list isn't everyone's to rename or delete.
// Without users, and in a wiki that has no admin (from before roles),
// whoever may write may manage, as before.
func (wk *Wiki) canManageList(user asker, l ListInfo) bool {
	if !wk.canWriteList(user, l) {
		return false
	}
	s := wk.settings()
	if l.Private() || s.Users == nil || !s.hasAdmin() {
		return true
	}
	return slices.Contains(l.Owners, user.Name) || s.isAdmin(user.Name)
}

// mayWriteTasksAt: user may write the tasks and lists kept at p (ownerPlace:
// a list's, a task's, a registry's), else why not: no visitor, who sees no
// task, and otherwise who writes there (place.writes). Like place.writes it
// is asked beside who sees the place (canWriteList asks both), by every
// door that writes tasks there or offers to; its refusal is mayWriteTasks'.
func (wk *Wiki) mayWriteTasksAt(user asker, p place) error {
	switch {
	case user.Name == visitor:
		return refuseTextAs(refusedReadOnly, visitorMsg)
	case !p.writes(wk, user):
		return refuseTextAs(refusedReadOnly, wk.noChangeMsg(user))
	}
	return nil
}

// mayWriteTasks: user may write the task files: anyone but a visitor, a
// viewer and an asker that only reads (changesNothing). Asked where there
// is no place to ask with: by the task store at every write
// (writeOpenLocked, writeBothLocked), which writes the files of several
// owners at once, so no route or tool changes a task for a viewer, whatever
// it does; and by a door before it knows which tasks or list it writes.
func (wk *Wiki) mayWriteTasks(user asker) error {
	if user.Name == visitor {
		return refuseTextAs(refusedReadOnly, visitorMsg)
	}
	if wk.changesNothing(user) {
		return refuseTextAs(refusedReadOnly, wk.noChangeMsg(user))
	}
	return nil
}

// ownPrivate: slug is a page in user's own private folder (where a new
// task defaults to private).
func (wk *Wiki) ownPrivate(user asker, slug string) bool { return wk.placeOf(slug).own(wk, user) }

// inQuicknote: slug is a note in user's Notes: any note without
// users or for Zonewiki itself (user ""), with users only one in their own folder
// (a note from before users, at the top level, is a page like any other).
func (wk *Wiki) inQuicknote(user asker, slug string) bool {
	if !wk.isQuicknote(slug) {
		return false
	}
	return wk.privateFolder(user) == "" || wk.ownPrivate(user, slug)
}

// seesIn: user sees pages that can be in the folder or below it: the
// folder is in a place they see, or it is the users' or the groups' folder
// itself, which is no one's place but holds theirs (their private place
// where it is there for them, a group's they are in). The folder as it was
// typed: cleaned and without regard to case here, as placeOf takes a page.
// For a folder's watch, which covers every page below it: whether it is
// one the asker has anything of (watchedItems).
func (wk *Wiki) seesIn(user asker, folder string) bool {
	switch top := strings.ToLower(path.Clean(folder)); {
	case wk.canSee(user, folder+"/page"):
		return true
	case top == usersFolder():
		return wk.hasPrivate(user)
	case top == groupsFolder():
		return len(wk.groupPlaces(user)) > 0
	}
	return false
}

// noPrivateMsg: what such an asker is told when it would make or change
// something private.
const noPrivateMsg = "This connection wasn't given your private pages, notes and tasks, so it can make none: " +
	"what it made there it couldn't see again. Use a shared page or a shared list (a task without a list goes to the private Inbox)."

// canSeePath: user may see the file rel (relative to the wiki, slash-
// separated), as git names it in the history: a page by its slug, anything
// else in private/ (a user's uploads and tasks in private/<user>/_assets/
// and _tasks/ too) like a page there. What lies in a hidden folder no one
// sees in Zonewiki: its own files in .zone/ (the settings file, with its
// password hashes), and whatever else the history holds in one. Nor does
// anyone see what isn't a clean path (cleanPath): a slip in reading git's
// output hides a file rather than showing it.
func (wk *Wiki) canSeePath(user asker, rel string) bool {
	if !cleanPath(rel) || strings.HasPrefix(rel, ".") && strings.Contains(rel, "/") || strings.Contains(rel, "/.") {
		return false
	}
	if p := wk.placeOf(rel); !p.shared() {
		return p.sees(wk, user)
	}
	// A task's files: who sees the task.
	if rest, ok := strings.CutPrefix(rel, taskFilesDir+"/"); ok {
		if id, _, inFolder := strings.Cut(rest, "/"); inFolder && !wk.seesTaskFiles(user, id) {
			return false
		}
	}
	// A visitor sees no task, so no task file's history either.
	return user.Name != visitor || !strings.HasPrefix(rel, taskfiles.DirName+"/")
}

// seesFile: user may see the file at path (in the wiki, as the code holds
// it): canSeePath. What a write tells its user it changed, where it changed
// files of others too (a rename's links on another user's private page, a
// tag in a list for some), is counted with it.
func (wk *Wiki) seesFile(user asker, path string) bool {
	rel, ok := relInside(wk.cfg.Data, path)
	return ok && wk.canSeePath(user, filepath.ToSlash(rel))
}

// seenFiles: of files (paths in the wiki), those user sees (seesFile).
func (wk *Wiki) seenFiles(user asker, files []string) []string {
	var out []string
	for _, f := range files {
		if wk.seesFile(user, f) {
			out = append(out, f)
		}
	}
	return out
}

// cleanPath: rel is a path as git names a file with -z (a folder: with a
// "/" after it): relative, no part between its slashes empty, "." or "..",
// no control character or backslash in it (mdtext.BadNameRune) and no
// double quote at its start. Without -z git quotes a name that holds a byte
// outside ASCII, a quote, a backslash or a control character: in double
// quotes, with backslashes ("private/alice/K\303\274ndigung.pdf"), and that
// text, read as a path, starts with no private folder: Changes showed
// other users' private files to everyone (2026-11).
func cleanPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `"`) {
		return false
	}
	for _, r := range rel {
		if mdtext.BadNameRune(r) {
			return false
		}
	}
	for _, part := range strings.Split(strings.TrimSuffix(rel, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

// namesList: msg names the list name as commit messages do ("#hiring"), as
// a whole word ("#hiring-2" is another list).
func namesList(msg, name string) bool {
	for rest := msg; ; {
		i := strings.Index(rest, "#"+name)
		if i < 0 {
			return false
		}
		rest = rest[i+1+len(name):]
		if r, _ := utf8.DecodeRuneInString(rest); rest == "" || !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			return true
		}
	}
}

// visiblePages: the pages user may see, as iterPages lists them.
func (wk *Wiki) visiblePages(user asker) []PageFile {
	var out []PageFile
	for _, p := range wk.iterPages() {
		if wk.canSee(user, p.Slug) {
			out = append(out, p)
		}
	}
	return out
}

// visibleSlugs: the slugs of visiblePages, as a set.
func (wk *Wiki) visibleSlugs(user asker) map[string]bool {
	out := map[string]bool{}
	for _, p := range wk.visiblePages(user) {
		out[p.Slug] = true
	}
	return out
}

// seenFolders: the folders whose pages user sees, for what opens the files
// itself rather than through visiblePages (grep_wiki's git grep, which is
// told these and no other): "" for the wiki's top (a page there is
// everyone's), each folder at the top that is everyone's, and in private/
// and groups/ the folders of the places user sees (placeOf, which judges
// in lower case: a hand-made Private/Alice/ is alice's, and only alice's).
// Slash-separated, relative to the wiki, as they are on disk. Zonewiki's own
// folders (_…, .…) are none of them, and the caller leaves them out below
// these too. Listed from what is there: a folder made since isn't searched,
// rather than searched unasked.
func (wk *Wiki) seenFolders(user asker) []string {
	out := []string{""}
	top, _ := os.ReadDir(wk.cfg.Data)
	for _, e := range top {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			continue
		}
		if wk.placeOf(name + "/page").shared() {
			out = append(out, name)
			continue
		}
		// private/ or groups/: its folders are places, each its own.
		inside, _ := os.ReadDir(filepath.Join(wk.cfg.Data, name))
		for _, f := range inside {
			if folder := name + "/" + f.Name(); f.IsDir() && wk.placeOf(folder+"/page").sees(wk, user) {
				out = append(out, folder)
			}
		}
	}
	return out
}

// nameGoesOn: after a path privateNameRE found in a commit message, at a
// space, the name goes on: an upload's name may hold spaces ("Upload
// private/alice/_assets/Arztbrief März.pdf"), so the words after it are
// its until one that goes on with Zonewiki's message (" to ", " (MCP)" …).
func nameGoesOn(rest string) bool {
	if !strings.HasPrefix(rest, " ") || len(rest) < 2 {
		return false
	}
	for _, w := range []string{"to ", "into ", "as ", "and ", "in ", "from ", "("} {
		if strings.HasPrefix(rest[1:], w) {
			return false
		}
	}
	return true
}

// sameLength: s in small letters, each letter in its place: one whose
// small form takes another number of bytes stays as it is, so that a
// place in the result is the same place in s.
func sameLength(s string) string {
	return strings.Map(func(r rune) rune {
		if l := unicode.ToLower(r); utf8.RuneLen(l) == utf8.RuneLen(r) {
			return l
		}
		return r
	}, s)
}

// pathRune: r may be part of a path's name, as privateNameRE reads one.
func pathRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || strings.ContainsRune("_./-", r)
}

// hideNames: a commit message for user, the paths in it user may not see
// as "a private page" ("a group's page", "a task's file"): a commit that
// moved a page out of a private folder, or rewrote links in one, is in the
// shared page's history too. hidden: the names of the commit's files user
// may not see (canSeePath), as git gives them, which are taken out whole
// whatever they hold (a space, a comma, a parenthesis), and with them the
// folders such a file is in, inside its place, as a message writes a
// folder, with its "/" ("Move private/alice/how to quit/ to notes/x/" reads
// "Move a private page to notes/x/": a folder reads as a page does, and
// tells no more) or, in a commit made by hand, without it, each in
// whatever case the message has it (replaceName); then any other path in a private or a group's folder, or
// of a task's files (privateNameRE, its name going on past a space as
// nameGoesOn says).
//
// Nor does it name a group's list to who is none of the group: a commit
// about one that writes something everyone sees too (a list moved to the
// group, renamed in the pages that show it) is in everyone's history; to
// anyone else it says only that a group's list changed.
func (wk *Wiki) hideNames(user asker, msg string, hidden []string) string {
	if wk.settings().Users == nil {
		return msg
	}
	if strings.Contains(msg, "#") {
		for name, group := range wk.groupListNames() {
			if namesList(msg, name) && !wk.inGroup(user, group) {
				return "A group's list changed"
			}
		}
	}
	if !namesKeptDir(msg) {
		return msg
	}
	names := map[string]string{} // a name to hide, and what stands for it
	for _, f := range hidden {
		if wk.placeOf(f).shared() && !taskFile(f) {
			continue
		}
		as := hiddenAs(f)
		names[f], names[strings.TrimSuffix(f, ".md")] = as, as
		// The folders of a file kept in a user's or a group's folder, where
		// user doesn't see that place (hidden may hold more than that: what
		// a list of the watched pages doesn't list, and a file no one is
		// shown, a dot file, in a place of the reader's own).
		if !taskFile(f) && !wk.placeOf(f).sees(wk, user) {
			for _, folder := range foldersWithin(f) {
				// With its "/", as Zonewiki writes a folder, and without,
				// as someone's own commit may ("moved private/alice/a b
				// into notes").
				names[folder], names[strings.TrimSuffix(folder, "/")] = as, as
			}
		}
	}
	// Longest first, so that a name that starts another doesn't take part of it.
	for _, name := range slices.SortedFunc(maps.Keys(names), func(a, b string) int {
		return cmp.Or(len(b)-len(a), strings.Compare(a, b))
	}) {
		msg = replaceName(msg, name, names[name])
	}
	var out strings.Builder
	last := 0
	for _, m := range privateNameRE.FindAllStringSubmatchIndex(msg, -1) {
		if m[4] < last {
			continue // in the words of a name before it
		}
		name, end := msg[m[4]:m[5]], m[5]
		out.WriteString(msg[last:m[4]])
		if wk.canSeePath(user, strings.TrimSuffix(name, ".md")) {
			out.WriteString(name)
		} else {
			for nameGoesOn(msg[end:]) {
				next := strings.IndexByte(msg[end+1:], ' ')
				if next < 0 {
					next = len(msg) - end - 1
				}
				end += 1 + next
			}
			out.WriteString(hiddenAs(name))
		}
		last = end
	}
	return out.String() + msg[last:]
}

// foldersWithin: the folders a file kept in a user's or a group's folder
// is in, below that folder (the place's own is its user's or group's name,
// which privateNameRE takes whole), each with its "/" as a commit message
// writes a folder: of private/alice/a b/c/d.md, private/alice/a b/ and
// private/alice/a b/c/.
func foldersWithin(file string) []string {
	var folders []string
	depth := 0
	for i := 0; i < len(file); i++ {
		if file[i] == '/' {
			if depth++; depth > 2 {
				folders = append(folders, file[:i+1])
			}
		}
	}
	return folders
}

// replaceName: msg with name, where it stands as a whole (no letter, digit,
// ".", "-", "_" or "/" just before or after it), as as. In whatever case
// the message writes it: placeOf takes Private/Alice/a for alice's as
// well, and someone's own commit may write it so. (But for the few letters
// whose small form takes another number of bytes, İ or ẞ: those are found
// as they are written, sameLength.)
func replaceName(msg, name, as string) string {
	if name == "" {
		return msg
	}
	// The same places in in as in msg: what is found in the one is cut
	// from the other.
	in, find := sameLength(msg), sameLength(name)
	if len(in) != len(msg) || len(find) != len(name) { // not UTF-8: as it is written
		in, find = msg, name
	}
	var out strings.Builder
	for {
		i := strings.Index(in, find)
		if i < 0 {
			break
		}
		before, _ := utf8.DecodeLastRuneInString(msg[:i])
		after, _ := utf8.DecodeRuneInString(msg[i+len(name):])
		if (i == 0 || !pathRune(before)) && (i+len(name) == len(msg) || !pathRune(after)) {
			out.WriteString(msg[:i] + as)
		} else {
			out.WriteString(msg[:i+len(name)])
		}
		msg, in = msg[i+len(name):], in[i+len(name):]
	}
	return out.String() + msg
}
