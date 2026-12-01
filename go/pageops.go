// Page operations: each write to pages as one function, which the
// browser's routes and the MCP tools share, so a page is checked, kept and
// committed the same way whichever door the write came through. An
// operation takes the user and does every check itself; a refusal is a
// *refusalError (refusal.go), which the routes turn into a status or a
// dialog's message, the tools into a tool error. suffix follows a commit's message (the MCP
// tools' summary and "(MCP)").
package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// writesPages runs a route that writes pages under pagesMu. Its body is
// read first, so a slow client doesn't hold every other write up.
func (wk *Wiki) writesPages(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			body, err := io.ReadAll(r.Body)
			if tooLarge(err) {
				tooLargeError(w, bodyMax)
				return
			}
			if err != nil {
				badRequestPage(w)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		wk.pagesMu.Lock()
		defer wk.pagesMu.Unlock()
		h(w, r)
	}
}

// pageFailed answers a route whose operation failed: a refusal as its
// status, anything else as a 500.
func pageFailed(w http.ResponseWriter, r *http.Request, err error) {
	pe, ok := refusalOf(err)
	switch {
	case !ok:
		serverError(w, r, err)
	case pe.kind == refusedNotFound:
		http.NotFound(w, r)
	case pe.kind == refusedFull, pe.kind == refusedReadOnly, pe.kind == refusedConflict, pe.kind == refusedTooLarge:
		http.Error(w, pe.text(), pe.kind.status()) // the status that says its kind (refusal.status)
	default:
		badRequestPage(w)
	}
}

// writablePage: the file of an existing page user may change; refused as
// missing otherwise, as a page user may not see is.
func (wk *Wiki) writablePage(user asker, slug string) (string, error) {
	p := ""
	if wk.canWrite(user, slug) {
		p = wk.safePath(slug)
	}
	if p == "" || !exists(p) {
		return "", wk.notWritable(user, slug, "No page "+strconv.Quote(slug))
	}
	return p, nil
}

// notWritable: the refusal of a change to slug user may not make: a
// viewer's to a shared page says so (refusedReadOnly), anything else
// answers as missing, with msg.
func (wk *Wiki) notWritable(user asker, slug, msg string) error {
	if wk.readOnly(user, slug) && wk.safePath(slug) != "" {
		return refuseTextAs(refusedReadOnly, wk.readOnlyWhy(user, slug))
	}
	return refuseTextAs(refusedNotFound, msg)
}

// deletePageOp deletes the page, what it held uncommitted committed first
// (keepPending: Deleted Pages brings back its last text). kept: it did.
func (wk *Wiki) deletePageOp(user asker, slug, suffix string) (kept bool, err error) {
	path, err := wk.writablePage(user, slug)
	if err != nil {
		return false, err
	}
	if wk.isProtected(slug) {
		return false, refuseTextAs(refusedProtected, slug+" is the home page; it can't be deleted")
	}
	if kept, err = wk.keepPending(path, slug); err != nil {
		return false, err
	}
	if err := os.Remove(path); err != nil {
		return kept, err
	}
	wk.forgetUsage()
	return kept, notCommitted(wk.gitCommit(user.Name, "Delete "+slug+suffix, path))
}

// restorePageOp writes the page's text as of version sha (a commit in its
// log; a deleted page comes back), what it held uncommitted committed
// first. old: its text before, nil when it was deleted.
func (wk *Wiki) restorePageOp(user asker, slug, sha, suffix string) (old *string, kept bool, err error) {
	if !wk.cfg.GitEnabled {
		return nil, false, refuseTextAs(refusedNotFound, "There is no history: git isn't installed where Zonewiki runs.")
	}
	path := ""
	if wk.canWrite(user, slug) {
		path = wk.safePath(slug)
	}
	if path == "" {
		return nil, false, wk.notWritable(user, slug, "No page "+strconv.Quote(slug))
	}
	short := runePrefix(sha, 7)
	content, ok := wk.gitShow(sha, wk.versionPath(path, wk.pageLog(user, path), sha))
	if !ok {
		return nil, false, refuseTextAs(refusedNotFound, "Version "+short+" of "+slug+
			" has no text (the page was deleted then); pick the version before it.")
	}
	if old, err = currentText(path); err != nil {
		return nil, false, err
	}
	if old != nil && *old == content {
		return old, false, refuseTextAs(refusedUnchanged, slug+" already reads as version "+short+".")
	}
	if kept, err = wk.keepPending(path, slug); err != nil {
		return old, false, err
	}
	if err := writeText(path, content); err != nil {
		return old, kept, err
	}
	return old, kept, notCommitted(wk.gitCommit(user.Name, "Restore "+slug+" to "+short+suffix, path))
}

// createPageOp makes the page slug with content; refused when it
// exists, or can't be made there by user (another user's folder answers
// as missing): writePagesOp with one new page.
func (wk *Wiki) createPageOp(user asker, slug, content, suffix string) error {
	_, err := wk.writePagesOp(user, pagesWrite{
		pages:   []pageWrite{{slug: slug, text: content, isNew: true}},
		message: "Create " + slug + suffix,
	})
	return err
}

// pageNewText: a page and the text it is to hold (replacePagesOp).
type pageNewText struct{ slug, text string }

// replacePagesOp writes each page's new text, all in one commit message:
// writePagesOp with pages that are all there already. what names the
// pages in the note about text kept first (keepPendingPages). Returns how
// many pages had text kept.
func (wk *Wiki) replacePagesOp(user asker, pages []pageNewText, message, what string) (kept int, err error) {
	w := pagesWrite{message: message, what: what}
	for _, p := range pages {
		w.pages = append(w.pages, pageWrite{slug: p.slug, text: p.text})
	}
	return wk.writePagesOp(user, w)
}

// pageWrite: a page writePagesOp writes, the text it is to hold, and
// whether it is to be new (not there yet) or there already.
type pageWrite struct {
	slug, text string
	isNew      bool
}

// pagesWrite: what writePagesOp writes, in one commit.
type pagesWrite struct {
	pages   []pageWrite
	message string   // the commit's message, its suffix included
	what    string   // names the pages in "Save <what>", the commit of text kept first
	also    []string // other files to commit along, written by the caller (an import's uploads)
	quiet   bool     // who the pages name is told nothing (mentions.go): an import's text was written elsewhere
}

// writePagesOp writes pages, each new or there already, in one commit:
// the rules of making and of replacing a page, said once. A new page must
// have a path (safePath), be user's to write (canWrite) and not be there
// yet; one there already must be user's to write (writablePage). One page
// that isn't as it was said to be, or is named twice, refuses the whole of
// it, with nothing written; so does a wiki without room for the new pages'
// text (checkRoom; replacing a page's text never asks). What the pages
// there already held uncommitted is committed first (keepPendingPages:
// what, as the note about it names the pages), so the commit holds only
// this write; also's files go into it too. Returns how many pages had text
// kept.
func (wk *Wiki) writePagesOp(user asker, w pagesWrite) (kept int, err error) {
	paths := make([]string, len(w.pages))
	var there []string
	var room int64
	seen := map[string]bool{}
	for i, p := range w.pages {
		if p.isNew {
			path := wk.safePath(p.slug)
			switch {
			case path == "":
				return 0, refuseText("“" + p.slug + "”: pages can't go in folders starting with '_' or '.'")
			case !wk.canWrite(user, p.slug):
				return 0, wk.notWritable(user, p.slug, "“"+p.slug+"”: "+wk.notYoursFolder(p.slug))
			case exists(path):
				return 0, refuseTextAs(refusedExists, "A page named "+strconv.Quote(p.slug)+" already exists")
			}
			paths[i] = path
			room += int64(len(p.text))
		} else {
			path, err := wk.writablePage(user, p.slug)
			if err != nil {
				return 0, err
			}
			paths[i] = path
			there = append(there, path)
		}
		if seen[paths[i]] {
			return 0, refuseText("“" + p.slug + "” is named twice")
		}
		seen[paths[i]] = true
	}
	if err := wk.checkRoom(room); err != nil {
		return 0, err
	}
	if len(there) > 0 {
		if kept, err = wk.keepPendingPages(there, w.what); err != nil {
			return 0, err
		}
	}
	for i, p := range w.pages {
		if err := writeText(paths[i], p.text); err != nil {
			return kept, err
		}
		if p.isNew {
			wk.added(int64(len(p.text)))
		}
	}
	commit := wk.gitCommit
	if w.quiet {
		commit = wk.gitCommitQuiet
	}
	return kept, notCommitted(commit(user.Name, w.message, append(paths, w.also...)...))
}

// setAsideOp: the editor's text mine, which lost to theirs (what the page
// holds: a conflict's Reload theirs), is committed as user's and the page
// put back as it is, so what was typed is in the page's history and not
// lost: two commits, "Set aside an edit of <slug>" and "Reload <slug>".
// What the page held that was never in git is committed first. A commit
// that fails stops it there: putting theirs back would lose the text.
func (wk *Wiki) setAsideOp(user asker, slug, mine, theirs string) error {
	path, err := wk.writablePage(user, slug)
	if err != nil {
		return err
	}
	if _, err := wk.keepPending(path, slug); err != nil {
		return err
	}
	if err := writeText(path, mine); err != nil {
		return err
	}
	if err := wk.gitCommit(user.Name, "Set aside an edit of "+slug, path); err != nil {
		return err
	}
	if err := writeText(path, theirs); err != nil {
		return err
	}
	if err := wk.gitCommit(user.Name, "Reload "+slug, path); err != nil {
		return err
	}
	wk.dropDraft(user.Name, path)
	return nil
}

// keepMineOp: the editor's Keep mine after a conflict: whatever the page
// holds is replaced, but never what was never in git, which is committed
// first (keepPending); then the text is the user's draft, as any save
// (writeDraft).
func (wk *Wiki) keepMineOp(user asker, slug, path string, current *string, text string) error {
	if _, err := wk.keepPending(path, slug); err != nil {
		return err
	}
	return wk.writeDraft(user, slug, path, current, text, false)
}

// linkNewOp: the page slug, which isn't there yet and would be a shared one,
// is to be made in the folder of the page on instead (on: one of user's
// private pages, or a page of a group they are in, with a link to slug: the
// link that led to the new page's editor). Every link to slug on that page
// points at the page in the folder from now (one commit); the page itself
// is made when its editor first saves. Returns that page's slug.
func (wk *Wiki) linkNewOp(user asker, on, slug string) (target string, err error) {
	on, slug = mdtext.ToSlug(on), mdtext.ToSlug(slug)
	p := wk.placeOf(on)
	if on == "" || slug == "" || !wk.canSee(user, on) || p.shared() {
		return "", refuseTextAs(refusedNotFound, "No page "+strconv.Quote(on))
	}
	if target, _ = wk.sharedNewOffer(user, slug, newFrom(p)); target == "" {
		return "", refuseText("There is nothing to make there: the page is there already, or it isn't a shared page's name")
	}
	if !wk.canWrite(user, target) {
		return "", wk.notWritable(user, target, "No page "+strconv.Quote(target))
	}
	return target, wk.pointLinksOp(user, on, slug, target)
}

// relinkOp: the missing page slug, opened from a link on the page on, was
// meant to be target, a page of the same name user sees elsewhere
// (sameNamePages: the editor's Did you mean). Every link to slug on that
// page points at target from now (one commit).
func (wk *Wiki) relinkOp(rq *Req, on, slug, target string) error {
	on, slug, target = mdtext.ToSlug(on), mdtext.ToSlug(slug), mdtext.ToSlug(target)
	if on == "" || slug == "" || !wk.canSee(rq.user, on) {
		return refuseTextAs(refusedNotFound, "No page "+strconv.Quote(on))
	}
	if p := wk.safePath(slug); p == "" || exists(p) || !slices.Contains(wk.sameNamePages(rq, slug, maxSameName), target) {
		return refuseText("“" + target + "” isn't a page of the name “" + slug + "” was looking for")
	}
	return wk.pointLinksOp(rq.user, on, slug, target)
}

// maxSameName: how many pages of a missing page's name the editor offers.
const maxSameName = 5

// pointLinksOp: every link to slug on the page on points at target from now,
// in one commit "Link to <target> on <on>". A link keeps its words:
// [[Garden]] reads Garden, not the new path. Refused when on has no link
// to slug.
func (wk *Wiki) pointLinksOp(user asker, on, slug, target string) error {
	_, _, _, err := wk.changePageOp(user, on, "Link to "+target+" on", "", func(old string) (string, error) {
		masked, stash := mdtext.MaskCode(old)
		masked = mdtext.WikilinkRE.ReplaceAllStringFunc(masked, func(m string) string {
			l := parseWikilink(m)
			if page := strings.TrimSpace(l.page); !l.hasLabel && !l.hasSection && mdtext.ToSlug(page) == slug {
				l.label, l.hasLabel = page, true
				return l.String()
			}
			return m
		})
		text := wk.rewritePageLinks(mdtext.UnmaskCode(masked, stash), slug, target, on, "")
		if text == old {
			return "", refuseText("“" + on + "” has no link to “" + slug + "”")
		}
		return text, nil
	})
	return err
}

// writeDraft writes the editor's text to the page (current: what it holds,
// nil for none; the same text isn't written again): an auto-save or a
// ticked checkbox stays a draft, not committed; Done's save (commit)
// commits it as "Update <slug>", also when only the file was dirty.
// Either continues the writer's text, so only another user's draft there
// is committed first (commitOthersDraft), not the writer's own. A page's
// first save makes it, so it needs room (checkRoom); an edit never does.
func (wk *Wiki) writeDraft(user asker, slug, path string, current *string, text string, commit bool) error {
	if !wk.canWrite(user, slug) || wk.safePath(slug) != path {
		return wk.notWritable(user, slug, "No page "+strconv.Quote(slug))
	}
	if current == nil {
		if err := wk.checkRoom(int64(len(text))); err != nil {
			return err
		}
	}
	if err := wk.commitOthersDraft(user, slug, path); err != nil {
		return err
	}
	if current == nil || *current != text {
		if err := writeText(path, text); err != nil {
			return err
		}
		if current == nil {
			wk.added(int64(len(text)))
		}
	}
	if commit {
		return notCommitted(wk.gitCommit(user.Name, "Update "+slug, path))
	} else {
		wk.noteDraft(path, user.Name)
	}
	return nil
}

// changePageOp writes the page's text as change makes it from the text it
// has, in one commit "<action> <slug><suffix>"; what it held uncommitted is
// committed first (keepPending), so the commit holds only this change. A
// refusal from change leaves everything as it was. Returns the text before
// and after.
func (wk *Wiki) changePageOp(user asker, slug, action, suffix string, change func(old string) (string, error)) (old, text string, kept bool, err error) {
	path, err := wk.writablePage(user, slug)
	if err != nil {
		return "", "", false, err
	}
	if old, err = readText(path); err != nil {
		return "", "", false, err
	}
	if text, err = change(old); err != nil {
		return old, "", false, err
	}
	if kept, err = wk.keepPending(path, slug); err != nil {
		return old, "", false, err
	}
	if err := writeText(path, text); err != nil {
		return old, text, kept, err
	}
	return old, text, kept, notCommitted(wk.gitCommit(user.Name, action+" "+slug+suffix, path))
}

// checkRename: why user can't rename slug to newSlug, if not; else the
// files of both. The MCP tool asks it before it asks for the guides.
func (wk *Wiki) checkRename(user asker, slug, newSlug string, sure moveSure) (path, newPath string, err error) {
	if path, err = wk.writablePage(user, slug); err != nil {
		return "", "", err
	}
	switch newPath = wk.safePath(newSlug); {
	case wk.isProtected(slug):
		err = refuseTextAs(refusedProtected, slug+" is the home page; it can't be renamed")
	case newSlug == slug:
		err = refuseTextAs(refusedUnchanged, "The page is already called "+slug)
	default:
		err = wk.checkTarget(user, slug, newSlug, sure)
	}
	return path, newPath, err
}

// checkTarget: why the page slug can't move to newSlug, a new name for
// it, if not: a folder Zonewiki skips, another user's folder or a group's the
// user isn't in, a page there already, or a move to other readers that
// isn't the user's to make, or that the door hasn't asked about yet
// (checkReaders: an askError then).
func (wk *Wiki) checkTarget(user asker, slug, newSlug string, sure moveSure) error {
	newPath := wk.safePath(newSlug)
	switch {
	case newPath == "":
		return refuseText("“" + newSlug + "”: pages can't go in folders starting with '_' or '.'")
	case wk.readOnly(user, newSlug):
		return refuseTextAs(refusedReadOnly, wk.readOnlyWhy(user, newSlug))
	case !wk.canWrite(user, newSlug):
		return refuseText("“" + newSlug + "”: " + wk.notYoursFolder(newSlug))
	case exists(newPath):
		return refuseTextAs(refusedExists, "A page named "+strconv.Quote(newSlug)+" already exists")
	}
	return wk.checkReaders(user, map[string]string{slug: newSlug}, sure)
}

// renamePageOp renames the page, links to it following (movePage); what
// it held uncommitted is committed first, so the rename's commit only
// moves it. changed: the files whose links were re-pointed, of those user
// sees (the links on everyone's pages follow, but what user is told of
// counts nothing they may not see).
func (wk *Wiki) renamePageOp(user asker, slug, newSlug, suffix string, sure moveSure) (changed []string, kept bool, err error) {
	path, newPath, err := wk.checkRename(user, slug, newSlug, sure)
	if err != nil {
		return nil, false, err
	}
	if kept, err = wk.keepPending(path, slug); err != nil {
		return nil, false, err
	}
	changed, err = wk.movePage(user, path, newPath, slug, newSlug, "Rename "+slug+" to "+newSlug+suffix)
	return wk.seenFiles(user, changed), kept, err
}

// checkFolderMove: why user can't move folder to newFolder, if not; else
// the files of the pages in it.
func (wk *Wiki) checkFolderMove(user asker, folder, newFolder string, sure moveSure) ([]string, error) {
	switch {
	case newFolder == folder:
		return nil, refuseTextAs(refusedUnchanged, "The folder is already called "+folder)
	case strings.HasPrefix(newFolder, folder+"/"):
		return nil, refuseText(folder + "/ can't move into a folder inside itself")
	case wk.safePath(newFolder+"/page") == "":
		return nil, refuseText(strconv.Quote(newFolder) + ": pages can't go in folders starting with '_' or '.'")
	case wk.safePath(folder+"/page") == "":
		return nil, refuseTextAs(refusedNotFound, "No folder "+strconv.Quote(folder)) // a name with a line break, as safePath
	}
	var paths, taken []string
	moved := map[string]string{}
	for _, p := range wk.sortedPages() {
		if !strings.HasPrefix(p.Slug, folder+"/") {
			continue
		}
		n := newFolder + p.Slug[len(folder):]
		if !wk.canWrite(user, p.Slug) || !wk.canWrite(user, n) {
			// private/ itself, say: it holds other users' folders.
			return nil, refuseText("Nothing was moved: " + folder + "/ holds pages that aren't yours to move, " +
				"or they would land in a private folder not yours, or in the folder of a group you aren't in. Move the pages one by one.")
		}
		np := wk.safePath(n)
		if np == "" {
			return nil, refuseText("Nothing was moved: " + n + " can't be a page (a folder on the way is a link, or a name the files can't have)")
		}
		if exists(np) {
			taken = append(taken, n)
		}
		paths = append(paths, p.Path)
		moved[p.Slug] = n
	}
	if len(paths) == 0 {
		return nil, refuseTextAs(refusedNotFound, "No folder "+strconv.Quote(folder))
	}
	if len(taken) > 0 {
		return nil, refuseTextAs(refusedExists, "These pages already exist, so nothing was moved: "+strings.Join(taken, ", "))
	}
	if err := wk.checkReaders(user, moved, sure); err != nil {
		if pe, ok := refusalOf(err); ok {
			return nil, refuseText("Nothing was moved: " + pe.text())
		}
		return nil, err
	}
	return paths, nil
}

// moveFolderOp moves every page in the folder, links following, in one
// commit (moveFolder); what they held uncommitted is committed first.
// Returns the (slug, new slug) moves, the files whose links changed of
// those user sees (as renamePageOp), and how many pages had text kept.
func (wk *Wiki) moveFolderOp(user asker, folder, newFolder, suffix string, sure moveSure) (moves [][2]string, changed []string, kept int, err error) {
	paths, err := wk.checkFolderMove(user, folder, newFolder, sure)
	if err != nil {
		return nil, nil, 0, err
	}
	if kept, err = wk.keepPendingPages(paths, folder+"/"); err != nil {
		return nil, nil, 0, err
	}
	moves, changed, err = wk.moveFolder(user, folder, newFolder, "Move "+folder+"/ to "+newFolder+"/"+suffix)
	return moves, wk.seenFiles(user, changed), kept, err
}

// tagPlan: what renaming a tag would change.
type tagPlan struct {
	old, name string // old lowercase, name as it will be written
	merges    bool   // the new name is in use (the two become one)
	owners    []Owner
	pages     []tagPage
}

// tagPage: a page whose text the rename changes.
type tagPage struct {
	PageFile
	text string
}

// visibleSlugs: the pages of the plan user may see.
func (p *tagPlan) visibleSlugs(wk *Wiki, user asker) []string {
	var out []string
	for _, page := range p.pages {
		if wk.canSee(user, page.Slug) {
			out = append(out, page.Slug)
		}
	}
	return out
}

// tagChange: a task's tags, title and description with the tag renamed;
// changed: any differs.
func tagChange(t *Task, old, name string) (changed bool) {
	tags, tagged := renamedTags(t.Tags, old, name)
	t.Tags, changed = tags, tagged
	for _, field := range []*string{&t.Title, &t.Description} {
		if n := renameTagInText(*field, old, name); n != *field {
			*field, changed = n, true
		}
	}
	return changed
}

// checkTagRename: why user can't rename the tag, if not; else what it changes.
// A tag on anything shared (a task, an embed on a page) is one name for all,
// so the rename reaches every user's private tasks and pages too, as a page
// rename's links do. A tag only user sees stays theirs: another user's
// private tag of that name is another tag. A tag user doesn't see at all is
// refused as one that doesn't exist, and what user is told counts only what
// they see, so it says nothing about another user's private files.
func (wk *Wiki) checkTagRename(user asker, tag, newName string, merge bool) (*tagPlan, error) {
	olds, names := taskmodel.CleanTags([]string{tag}), taskmodel.CleanTags([]string{newName})
	if len(olds) == 0 {
		return nil, refuseText("Which tag? The name is empty")
	}
	if len(names) == 0 {
		return nil, refuseText("The new name is empty")
	}
	if strings.ContainsAny(names[0], "[],|=") {
		return nil, refuseText(strconv.Quote(names[0]) + ": a tag's name can't contain [ ] , | or =")
	}
	old, name := strings.ToLower(olds[0]), names[0]
	notFound := refuseTextAs(refusedNotFound, "No tag #"+old)
	type fileTasks struct {
		owner Owner
		tasks []*Task
	}
	var files []fileTasks
	wk.taskFiles.Lock()
	for _, f := range wk.taskFiles.Files(wk.taskFiles.EveryOwner()) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			wk.taskFiles.Unlock()
			return nil, err
		}
		files = append(files, fileTasks{f.Owner, tasks})
	}
	wk.taskFiles.Unlock()
	seen, shared, taken := false, false, false
	for _, f := range files {
		for _, t := range f.tasks {
			// By the file's owner (a task read from its file doesn't say whose it is).
			tags, visible := taskTagsLower(t), wk.ownerPlace(f.owner).sees(wk, user)
			seen = seen || visible && tags[old]
			shared = shared || !f.owner.Personal() && tags[old]
			taken = taken || visible && tags[strings.ToLower(name)]
		}
	}
	pages := wk.iterPages()
	texts := make([]string, len(pages))
	for i, p := range pages {
		text, err := readText(p.Path)
		if err != nil {
			logf("rename of tag #%s: %v", old, err)
			return nil, refuseText("Nothing was renamed: a page can't be read (Zonewiki's log says which)")
		}
		texts[i] = text
		// A group's page shows shared tasks, as a shared page does: only a
		// user's own page makes a tag theirs alone.
		at := wk.placeOf(p.Slug)
		private := !at.shared() && !at.forMembers()
		for _, params := range pageTasksEmbeds(text) {
			if embedUsesTag(params, old) {
				seen = seen || wk.canSee(user, p.Slug)
				shared = shared || !private
			}
		}
	}
	if !seen {
		return nil, notFound
	}
	plan := &tagPlan{old: old, name: name, owners: []Owner{taskmodel.SharedOwner}}
	if wk.privateFolder(user) != "" {
		plan.owners = nil // a tag of their own alone: their own tasks, if those are there for them
		if wk.hasPrivate(user) {
			plan.owners = []Owner{taskmodel.UserOwner(user.Name)}
		}
	}
	if shared {
		plan.owners = wk.taskFiles.EveryOwner()
	}
	plan.merges = taken && strings.ToLower(name) != old
	if plan.merges && !merge {
		return nil, refuseTextAs(refusedExists, "#"+name+" is already in use. Renaming #"+old+" to it merges the two: their tasks then carry one tag.")
	}
	for i, p := range pages {
		if shared || wk.ownPrivate(user, p.Slug) {
			if n := renameTagInText(texts[i], old, name); n != texts[i] {
				plan.pages = append(plan.pages, tagPage{p, n})
			}
		}
	}
	changes := len(plan.pages) > 0
	for _, f := range files {
		if slices.Contains(plan.owners, f.owner) {
			for _, t := range f.tasks {
				changes = tagChange(t, old, name) || changes
			}
		}
	}
	if !changes {
		return nil, refuseTextAs(refusedUnchanged, "The tag is already called #"+name)
	}
	return plan, nil
}

// tagRename: what a rename did, as far as its user may see: the tasks
// changed and the pages' slugs.
type tagRename struct {
	Name   string
	Merged bool
	Tasks  int
	Pages  []string
}

// renameTagOp renames a tag: on tasks (open, closed, archived), in
// [[tasks: …]] embeds (tag=, new=) and in links to /tasks (?tag=), in one
// commit. Not a list, which is no tag (renameListOp). merge: go on
// when the new name is in use. Every tasks file is read before anything is
// written, so one that can't be read changes nothing; text not yet in git is
// committed first. Not the tags in pages' frontmatter: those sort pages.
func (wk *Wiki) renameTagOp(user asker, tag, newName string, merge bool, suffix string) (*tagRename, error) {
	if err := wk.mayWriteTasks(user); err != nil { // a tag's rename writes tasks: whoever may write them
		return nil, err
	}
	plan, err := wk.checkTagRename(user, tag, newName, merge)
	if err != nil {
		return nil, err
	}
	wk.taskFiles.Lock()
	defer wk.taskFiles.Unlock()
	done := &tagRename{Name: plan.name, Merged: plan.merges, Pages: plan.visibleSlugs(wk, user)}
	type taskWrite struct {
		path  string
		tasks []*Task
	}
	var writes []taskWrite
	for _, f := range wk.taskFiles.Files(plan.owners) {
		tasks, err := taskfiles.ReadStrict(f.Path)
		if err != nil {
			return nil, err
		}
		n := 0
		for _, t := range tasks {
			if tagChange(t, plan.old, plan.name) {
				n++
			}
		}
		if n > 0 {
			writes = append(writes, taskWrite{f.Path, tasks})
			if wk.seesFile(user, f.Path) { // not another user's, nor a list's for some user is none of
				done.Tasks += n
			}
		}
	}
	paths := make([]string, len(plan.pages))
	for i, p := range plan.pages {
		paths[i] = p.Path
	}
	if _, err := wk.keepPendingPages(paths, "pages before renaming #"+plan.old); err != nil {
		return nil, err
	}
	var written []string
	var failed error
	for _, p := range plan.pages {
		if failed = writeText(p.Path, p.text); failed != nil {
			break
		}
		written = append(written, p.Path)
	}
	for _, w := range writes {
		if failed != nil {
			break
		}
		wk.taskFiles.Hold()
		if failed = taskfiles.Write(w.path, w.tasks); failed == nil {
			written = append(written, w.path)
		}
	}
	msg := "Rename tag #" + plan.old + " to #" + plan.name + suffix
	if plan.merges {
		msg = "Merge tag #" + plan.old + " into #" + plan.name + suffix
	}
	if len(written) > 0 {
		failed = errors.Join(failed, notCommitted(wk.gitCommit(user.Name, msg, written...)))
	}
	return done, failed
}

// importInto: where an import into a folder goes (checkImportFolder): the
// folder, the home page of its place, which gets the line that links the
// folder's index, and the place whose uploads take the files.
type importInto struct {
	folder, home string
	up           place
}

// checkImportFolder: folder is one user may import notes into (the
// markdown import, importOp): a folder of pages they may write (the shared
// wiki, their private folder, a group's they are in; a viewer or a
// read-only connection nowhere), inside its place but not the place's own
// folder (private/alice itself holds her home), whose uploads they may add
// to (uploadPlace), and not there yet, so nothing an import writes clashes
// with what is there. One that isn't theirs answers as missing, as
// notWritable does.
func (wk *Wiki) checkImportFolder(user asker, folder string) (importInto, error) {
	for _, part := range strings.Split(folder, "/") {
		if part == "" || part == "." || part == ".." {
			return importInto{}, refuseText(strconv.Quote(folder) + " can't be a folder's name: name one like my-notes or projects/my-notes")
		}
	}
	probe := folder + "/index"
	file := wk.safePath(probe)
	if file == "" {
		if msg := nameRefused(folder); msg != "" {
			return importInto{}, refuseText(msg)
		}
		return importInto{}, refuseText("“" + folder + "”: pages can't go in folders starting with '_' or '.'")
	}
	// Said first, of the folder's place, whether or not they see it: who
	// changes nothing is told so wherever they would import.
	if !wk.placeOf(probe).writes(wk, user) {
		return importInto{}, refuseTextAs(refusedReadOnly, wk.noChangeMsg(user))
	}
	if !wk.canWrite(user, probe) {
		return importInto{}, wk.notWritable(user, probe, "“"+folder+"”: "+wk.notYoursFolder(folder))
	}
	up, ok := wk.uploadPlace(user, probe)
	if !ok {
		return importInto{}, refuseTextAs(refusedNotFound, "“"+folder+"”: "+wk.notYoursFolder(folder))
	}
	to := importInto{folder: folder, home: up.home(), up: up}
	if strings.EqualFold(folder, up.folder()) {
		return importInto{}, refuseText("“" + folder + "” holds the place's other pages: import into a new folder inside it")
	}
	if _, err := os.Lstat(filepath.Dir(file)); !errors.Is(err, os.ErrNotExist) && !emptyFolder(filepath.Dir(file)) {
		return importInto{}, refuseTextAs(refusedExists, "A folder named “"+folder+"” is there already: import into a new one, so nothing clashes")
	}
	return to, nil
}

// emptyFolder: dir is a folder (not a link) that holds no file, only
// empty folders if any: what an undone import or deleted pages leave,
// where nothing can clash.
func emptyFolder(dir string) bool {
	if st, err := os.Lstat(dir); err != nil || !st.IsDir() {
		return false
	}
	empty := true
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			empty = false
			return fs.SkipAll
		}
		return nil
	})
	return empty
}

// importOptions: what the converter needs to plan an import into folder
// for user (mdimport.Options), the folder checked first (checkImportFolder):
// a page's part as safePath takes it (pagePart), a note's name not a
// folder's guide's (AGENTS.md, CLAUDE.md: guidePage), a file's name one an
// upload can have (uploadName) that is free in the place's uploads and not
// given to another file of this import (freeImportName), and its link the
// place's (uploadURL).
func (wk *Wiki) importOptions(user asker, folder string) (mdimport.Options, error) {
	to, err := wk.checkImportFolder(user, folder)
	if err != nil {
		return mdimport.Options{}, err
	}
	given := map[string]bool{}
	return mdimport.Options{
		Folder:   folder,
		PagePart: pagePart,
		// A note named AGENTS.md or CLAUDE.md would become a folder's
		// guide: an admin's, made on purpose, never by an import.
		NoteRefused: func(part string) string {
			if guideFiles[part+".md"] {
				return "a page of that name would be a guide for assistants"
			}
			return ""
		},
		FileName: func(want string) string {
			name := wk.freeImportName(to.up, uploadName(want), given)
			if name != "" {
				given[strings.ToLower(name)] = true
			}
			return name
		},
		FileURL: func(name string) string { return uploadURL(to.up, name) },
	}, nil
}

// importNameTries: how many names freeImportName tries for a file.
const importNameTries = 1000

// freeImportName: name, or with a number before its extension (deck-2.pdf,
// deck-3.pdf …), as freeUploadName gives it: free in the place's uploads
// (uploadPath, no file there) and not given (by its lower case: two names
// that differ only in case are one file where file names ignore it). ""
// for name "" or none found.
func (wk *Wiki) freeImportName(up place, name string, given map[string]bool) string {
	if name == "" {
		return ""
	}
	ext := suffix(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 1; n <= importNameTries; n++ {
		try := name
		if n > 1 {
			try = stem + "-" + strconv.Itoa(n) + ext
		}
		if given[strings.ToLower(try)] {
			continue
		}
		if p, ok := wk.uploadPath(up, try); ok {
			if _, err := os.Lstat(p); errors.Is(err, os.ErrNotExist) {
				return try
			}
		}
	}
	return ""
}

// importOp writes an import's plan (the converter's, of the folder src)
// into folder, which isn't there yet (checkImportFolder): the files into
// the place's uploads, then the pages and the folder's index as new pages,
// and a line on the place's home page that links the index (every new page
// needs a link, and the index links the others), in one commit, "Import
// 214 pages and 87 files from my-vault" (from: what was imported; the
// folder's name if ""). Undo takes it back whole: the pages and files
// away, the line off the home. The home's text not yet in git is
// committed first (writePagesOp); a home not there yet is made first, in
// its own commit, as a visit makes it, so the import's undo never deletes
// a home (it stays, should writePagesOp then refuse the pages).
//
// It is refused whole, with nothing written, for a page outside folder, a
// file's name that is no upload's, named twice or taken now (the plan's
// names are in its pages' links, so one uploaded meanwhile refuses the
// import rather than being overwritten or the file renamed), a source that
// is no file, and a wiki without room for the files and the pages together
// (checkRoom). Files written for pages writePagesOp then refuses are
// removed again. Returns how many pages had text kept (the home).
func (wk *Wiki) importOp(user asker, folder string, plan *mdimport.Plan, src fs.FS, from, suffix string) (kept int, err error) {
	to, err := wk.checkImportFolder(user, folder)
	if err != nil {
		return 0, err
	}
	if plan == nil || plan.Index.Slug == "" {
		return 0, refuseText("There is nothing to import")
	}
	var pages []pageWrite
	var room int64
	for _, p := range append(slices.Clone(plan.Pages), plan.Index) {
		if !strings.HasPrefix(p.Slug, folder+"/") {
			return 0, refuseText("Nothing was imported: “" + p.Slug + "” isn't in " + folder + "/")
		}
		pages = append(pages, pageWrite{slug: p.Slug, text: p.Text, isNew: true})
		room += int64(len(p.Text))
	}
	// The uploads' lock (after pagesMu and the task files' lock, before
	// commitMu) from the names' check to the commit: no upload takes one
	// meanwhile.
	wk.uploadMu.Lock()
	defer wk.uploadMu.Unlock()
	type upload struct{ src, dest string }
	var files []upload
	names := map[string]bool{}
	for _, f := range plan.Files {
		dest, ok := wk.uploadPath(to.up, f.Name)
		if !ok || names[strings.ToLower(f.Name)] {
			return 0, refuseText("Nothing was imported: " + strconv.Quote(f.Name) + " can't be an upload's name there")
		}
		names[strings.ToLower(f.Name)] = true
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			return 0, refuseTextAs(refusedExists, "Nothing was imported: a file named "+strconv.Quote(f.Name)+
				" was uploaded there meanwhile. Import again.")
		}
		if !fs.ValidPath(f.Src) {
			return 0, refuseText("Nothing was imported: " + strconv.Quote(f.Src) + " is no file of what was imported")
		}
		st, err := fs.Stat(src, f.Src)
		if err != nil || !st.Mode().IsRegular() {
			return 0, refuseText("Nothing was imported: " + strconv.Quote(f.Src) + " is no file of what was imported")
		}
		files = append(files, upload{f.Src, dest})
		room += st.Size()
	}
	if err := wk.checkRoom(room); err != nil {
		return 0, err
	}
	home, err := wk.importHome(user, to)
	if err != nil {
		return 0, err
	}
	dir := wk.uploadDir(to.up)
	madeDir := !exists(dir)
	var written []string
	removeFiles := func() {
		for _, p := range written {
			_ = os.Remove(p)
		}
		if madeDir {
			_ = os.Remove(dir) // only when empty: nothing else was put there
		}
		wk.forgetUsage()
	}
	for _, f := range files {
		n, err := copyNewFile(src, f.src, f.dest)
		if err != nil {
			removeFiles()
			return 0, err
		}
		written = append(written, f.dest)
		wk.added(n)
	}
	pages = append(pages, pageWrite{slug: to.home, text: withLine(home, importLine(folder, plan.Index.Slug, from))})
	if from == "" {
		from = baseName(folder)
	}
	message := "Import " + counted(len(plan.Pages), "page", "pages")
	if len(files) > 0 {
		message += " and " + counted(len(files), "file", "files")
	}
	kept, err = wk.writePagesOp(user, pagesWrite{pages: pages, message: message + " from " + from + suffix, what: to.home, also: written, quiet: true})
	if err != nil && !writtenAnyway(err) {
		removeFiles()
	}
	return kept, err
}

// importHome: the text of the import's home page, made first when it
// isn't there, as a visit makes it (ensurePrivateHome, groupRoute,
// ensureHomePage), in its own commit "Create <slug>".
func (wk *Wiki) importHome(user asker, to importInto) (string, error) {
	file := wk.safePath(to.home)
	if file == "" || !wk.canWrite(user, to.home) {
		return "", wk.notWritable(user, to.home, "No page "+strconv.Quote(to.home))
	}
	if !exists(file) {
		text := homeText(to.up)
		if err := writeText(file, text); err != nil {
			return "", err
		}
		wk.added(int64(len(text)))
		if err := notCommitted(wk.gitCommit(user.Name, "Create "+to.home, file)); err != nil {
			return "", err
		}
	}
	text, err := currentText(file)
	if err != nil {
		return "", err
	}
	if text == nil {
		return "", errors.New(to.home + " is gone")
	}
	return *text, nil
}

// importLine: the line on the home page that links an import's index
// ("- [[my-vault/index|My Vault]]"): its words what was imported (from),
// without what would end the link, or else the folder's name.
func importLine(folder, index, from string) string {
	label := strings.TrimSpace(strings.Map(func(r rune) rune {
		if strings.ContainsRune("[]|", r) || r < ' ' || r == 0x7f {
			return -1
		}
		return r
	}, from))
	if label == "" {
		label = baseName(folder)
	}
	return "- [[" + index + "|" + label + "]]"
}

// withLine: text with line added at its end: a list's next item after a
// list, after a blank line after anything else.
func withLine(text, line string) string {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last != "" && !strings.HasPrefix(last, "- ") && !strings.HasSuffix(text, "\n\n") {
		text += "\n"
	}
	return text + line + "\n"
}

// copyNewFile copies the file name of src to dest, which must not be
// there (an upload is never overwritten); returns how many bytes. A copy
// that fails leaves no file.
func copyNewFile(src fs.FS, name, dest string) (int64, error) {
	in, err := src.Open(name)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dest), 0o777); err != nil {
		return 0, err
	}
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dest)
		return 0, err
	}
	return n, nil
}

// undoMost: how many changes one undo takes.
const undoMost = 50

// undone: what an undo did: the pages put back as they were (their text
// before the changes, a deleted page brought back) and those taken away
// (made by the changes), by slug; the uploads likewise, by their paths in
// the wiki; and the tasks put back as they were, taken away and brought
// back, each by its title in quotes (taskUndo.title).
type undone struct {
	back, gone                          []string
	filesBack, filesGone                []string
	tasksBack, tasksGone, tasksReturned []string
}

func (u *undone) pages() []string { return append(slices.Clone(u.back), u.gone...) }

// undoChangesOp undoes changes of the wiki, commits by their versions:
// every page they changed is as it was before them, and every task, in one
// commit ("Undo <version>: <what it said>", "Undo N changes: …"), which is
// a change like any other and can be undone too. Its uploads too: one it
// added is taken away, one it replaced or deleted written back, byte for
// byte (gitBlob). A change is undone whole or not at all, and only where
// that loses nothing and is the user's to do:
//   - it changed only pages, uploads (uploadOf) and tasks' files
//     (taskfiles.Store.FileOwner; not a list's registry, a task's files),
//     each one user sees (a change user doesn't see all of is no change to
//     them: refused as missing), each page one they may write, each upload
//     one they may upload there (mayUndoUpload);
//   - it moved no page (a rename is undone by renaming back, which asks
//     who may: checkReaders);
//   - no page or upload it changed was changed since by a commit that
//     isn't among those undone, or holds what isn't committed yet: the undo
//     would take that along;
//   - what the uploads written back add fits the wiki (checkRoom);
//   - each task it changed is as the changes left it, and is the user's to
//     put back (taskUndoLocked, mayUndoTask).
//
// check, when given, is asked with the pages before anything is written
// (the MCP tool's guides).
func (wk *Wiki) undoChangesOp(user asker, versions []string, suffix string, check func(slugs []string) error) (*undone, error) {
	if !wk.cfg.GitEnabled {
		return nil, refuseTextAs(refusedNotFound, "There is no history: git isn't installed where Zonewiki runs.")
	}
	if len(versions) == 0 || len(versions) > undoMost {
		return nil, refuseText(fmt.Sprintf("Name one change to undo, or up to %d", undoMost))
	}
	asked, err := wk.undoAsked(user, versions)
	if err != nil {
		return nil, err
	}
	plan, err := wk.planUndo(asked)
	if err != nil {
		return nil, err
	}
	if check != nil {
		if err := check(plan.done.pages()); err != nil {
			return nil, err
		}
	}
	if err := wk.checkRoom(plan.grows); err != nil {
		return nil, err
	}
	return wk.applyUndo(user, plan, suffix)
}

// undoCommit: a change an undo was asked to undo.
type undoCommit struct{ sha, subject string }

// undoAsk: what an undo was asked for, read and checked (undoAsked): the
// changes, the pages and uploads they changed with how each change changed
// each, and the task files each change changed. All of it is the user's to
// undo; whether it can be undone without losing anything is the plan's to
// say (planUndo).
type undoAsk struct {
	commits []undoCommit
	files   []string                   // the pages and uploads the changes changed, as first found
	how     map[string]map[string]byte // file → commit → A, M or D
	uploads map[string]place           // of files, the uploads, with their places
	tasks   map[string][]fileChange    // commit → the task files it changed
}

// shas: the changes, by their commits.
func (a *undoAsk) shas() []string {
	shas := make([]string, len(a.commits))
	for i, c := range a.commits {
		shas[i] = c.sha
	}
	return shas
}

// undoAsked: the changes versions name, as what user asks to undo: each a
// change there is, of pages, uploads and tasks' files alone, that moved no
// page, all of it seen by user and theirs to write (undoChangesOp says the
// rules). A change named twice counts once.
func (wk *Wiki) undoAsked(user asker, versions []string) (*undoAsk, error) {
	a := &undoAsk{how: map[string]map[string]byte{}, uploads: map[string]place{}, tasks: map[string][]fileChange{}}
	for _, v := range versions {
		if err := a.take(wk, user, v); err != nil {
			return nil, err
		}
	}
	return a, nil
}

// take: the change the version v names, added to what is asked, or why
// user can't undo it.
func (a *undoAsk) take(wk *Wiki, user asker, v string) error {
	none := refuseTextAs(refusedNotFound, "No change "+strconv.Quote(v)+"; history lists them.")
	sha, subject, ok := wk.commitOf(strings.ToLower(strings.TrimSpace(v)))
	if !ok {
		return none
	}
	if slices.ContainsFunc(a.commits, func(c undoCommit) bool { return c.sha == sha }) {
		return nil
	}
	changes := wk.commitChanges(sha)
	for _, c := range changes {
		if !wk.canSeePath(user, c.Path) {
			return none
		}
	}
	short := runePrefix(sha, 7)
	if len(changes) == 0 {
		return refuseText("Change " + short + " changed no page: there is nothing to undo.")
	}
	kinds := ""
	for _, c := range changes {
		if _, isTasks := wk.taskFiles.FileOwner(c.Path); isTasks {
			a.tasks[sha] = append(a.tasks[sha], c)
			continue
		}
		slug, isPage := strings.CutSuffix(c.Path, ".md")
		if p, _, isUpload := wk.uploadOf(c.Path); isUpload {
			if !p.writes(wk, user) && wk.canSeePath(user, c.Path) { // one they don't see: no change of theirs, below
				return refuseTextAs(refusedReadOnly, wk.noChangeMsg(user))
			}
			if !wk.mayUndoUpload(user, c.Path) {
				return none
			}
			a.uploads[c.Path] = p
		} else if !isPage || wk.safePath(slug) == "" {
			what := "files"
			if isTaskFile(c.Path) {
				what = "a list or a task's files"
			}
			return refuseText("Change " + short + " changed " + what + " too, which Undo doesn't put back: only changes of pages, uploads and tasks are undone.")
		} else if !wk.canWrite(user, slug) {
			return wk.notWritable(user, slug, "No change "+strconv.Quote(v)+"; history lists them.")
		}
		if a.how[c.Path] == nil {
			a.how[c.Path] = map[string]byte{}
			a.files = append(a.files, c.Path)
		}
		a.how[c.Path][sha] = c.Kind
		if _, isUpload := a.uploads[c.Path]; !isUpload {
			kinds += string(c.Kind) // a page moved: an upload's A and D are no move
		}
	}
	if strings.Contains(kinds, "A") && strings.Contains(kinds, "D") {
		return refuseText("Change " + short + " moved a page: rename it back instead.")
	}
	a.commits = append(a.commits, undoCommit{sha, subject})
	return nil
}

// undoStep: a page or an upload an undo writes: its text or bytes before
// the changes, or nothing where they made it.
type undoStep struct {
	slug, path string
	text       *string // nil: the page or upload is taken away
	upload     string  // an upload: its path in the wiki, and its
	newest     string  // latest commit, one of these changes
}

// undoPlan: what an undo will do, worked out and not yet done (planUndo):
// the pages and uploads to write, what the uploads written back add to the
// wiki, the tasks to put back (taskUndoPlan: whether each still is as the
// changes left it is asked when it is written, under the task files' lock)
// and what the undo will say it did. Making it writes nothing, so it can
// be looked at; applyUndo does it.
type undoPlan struct {
	commits []undoCommit
	steps   []undoStep
	grows   int64
	tasks   []*taskUndo
	done    *undone
}

// shas: the changes, by their commits.
func (p *undoPlan) shas() []string {
	shas := make([]string, len(p.commits))
	for i, c := range p.commits {
		shas[i] = c.sha
	}
	return shas
}

// message: the undo's commit message, without what the door adds to it.
func (p *undoPlan) message() string {
	if len(p.commits) == 1 {
		return "Undo " + runePrefix(p.commits[0].sha, 7) + ": " + p.commits[0].subject
	}
	shas := p.shas()
	for i, sha := range shas {
		shas[i] = runePrefix(sha, 7)
	}
	return fmt.Sprintf("Undo %d changes: %s", len(p.commits), strings.Join(shas, " "))
}

// planUndo: what undoing the changes asked for takes: each page and upload
// as it was before the oldest of them that changed it, where nothing but
// these changes changed it since and it holds nothing uncommitted; each
// task as before the first of them that changed it, read from the history
// (taskUndoPlan). Refused where there is nothing left to put back. Nothing
// is written.
func (wk *Wiki) planUndo(a *undoAsk) (*undoPlan, error) {
	plan := &undoPlan{commits: a.commits, done: &undone{}}
	history, dirty := wk.undoLookups(a.shas(), len(a.files))
	for _, rel := range a.files {
		if err := plan.file(wk, a, rel, history, dirty); err != nil {
			return nil, err
		}
	}
	if len(a.tasks) > 0 {
		var shas []string
		for _, c := range a.commits {
			if a.tasks[c.sha] != nil {
				shas = append(shas, c.sha)
			}
		}
		var err error
		if plan.tasks, err = wk.taskUndoPlan(shas, a.tasks); err != nil {
			return nil, err
		}
	}
	if len(plan.steps) == 0 && len(plan.tasks) == 0 {
		if len(a.tasks) > 0 {
			return nil, refuseTextAs(refusedUnchanged, "The pages and tasks already are as they were before.")
		}
		return nil, refuseTextAs(refusedUnchanged, "The pages already are as they were before.")
	}
	return plan, nil
}

// file: the page or upload rel in the plan: nothing but the changes asked
// for changed it since the oldest of them, nothing in it is uncommitted,
// and then what it was before that one (page, upload).
func (p *undoPlan) file(wk *Wiki, a *undoAsk, rel string, history fileHistory, dirty uncommitted) error {
	slug, path := strings.TrimSuffix(rel, ".md"), filepath.Join(wk.cfg.Data, rel)
	at, isUpload := a.uploads[rel]
	if isUpload {
		slug = rel // what the refusals name
		var ok bool
		if path, ok = wk.uploadPath(at, baseName(rel)); !ok {
			return refuseText(rel + " can't be put back: it is no file of its folder's uploads now.")
		}
	}
	ours := a.how[rel]
	last := history.of(wk, rel, len(ours))
	for _, sha := range last {
		if _, is := ours[sha]; !is {
			return refuseTextAs(refusedConflict, slug+" was changed again since: undoing would take that along. Its history has every version.")
		}
	}
	if len(last) != len(ours) {
		return refuseTextAs(refusedConflict, slug+": its history doesn't hold these changes anymore.")
	}
	if dirty.has(wk, rel, path) {
		if isUpload {
			return refuseTextAs(refusedConflict, rel+" was changed on disk and that isn't committed yet: undoing would take that along.")
		}
		return refuseTextAs(refusedConflict, slug+" has changes not committed yet: commit them first (or undo them in its editor).")
	}
	oldest := last[len(last)-1]
	if isUpload {
		return p.upload(wk, rel, path, last[0], oldest, ours[oldest] == 'A')
	}
	return p.page(wk, slug, path, oldest, ours[oldest] == 'A')
}

// upload: the upload rel (at path) as it was before the change oldest:
// gone again where the changes added it, else its bytes from before,
// unless it already is so. The bytes, as they are and as they were: no
// text is read.
func (p *undoPlan) upload(wk *Wiki, rel, path, newest, oldest string, added bool) error {
	current, err := os.ReadFile(path)
	there := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s := undoStep{slug: rel, path: path, upload: rel, newest: newest}
	if added {
		if !there {
			return nil
		}
		p.steps = append(p.steps, s)
		p.done.filesGone = append(p.done.filesGone, rel)
		return nil
	}
	before, ok := wk.gitBlob(oldest+"^", rel)
	if !ok {
		return refuseTextAs(refusedConflict, rel+": the file before the change can't be read.")
	}
	if there && bytes.Equal(current, before) {
		return nil
	}
	text := string(before)
	s.text = &text
	p.steps = append(p.steps, s)
	p.grows += int64(len(before) - len(current))
	p.done.filesBack = append(p.done.filesBack, rel)
	return nil
}

// page: the page slug (at path) as it was before the change oldest: gone
// again where the changes made it, else its text from before, unless it
// already is so.
func (p *undoPlan) page(wk *Wiki, slug, path, oldest string, made bool) error {
	current, err := currentText(path)
	if err != nil {
		return err
	}
	if made {
		if current == nil {
			return nil
		}
		if wk.isProtected(slug) {
			return refuseTextAs(refusedProtected, slug+" is the home page; it can't be deleted")
		}
		p.steps = append(p.steps, undoStep{slug: slug, path: path})
		p.done.gone = append(p.done.gone, slug)
		return nil
	}
	before, ok := wk.gitShow(oldest+"^", path)
	if !ok {
		return refuseTextAs(refusedConflict, slug+": its text before the change can't be read.")
	}
	if current != nil && *current == before {
		return nil
	}
	p.steps = append(p.steps, undoStep{slug: slug, path: path, text: &before})
	p.done.back = append(p.done.back, slug)
	return nil
}

// applyUndo does what plan says, in one commit: the tasks checked and put
// back under the task files' lock, the uploads checked once more under
// theirs, then every page and upload written.
func (wk *Wiki) applyUndo(user asker, plan *undoPlan, suffix string) (*undone, error) {
	done, message := plan.done, plan.message()
	var tw *taskUndoWrite
	if len(plan.tasks) > 0 {
		// The task files' lock before the first page is written (pagesMu,
		// then taskFiles.Lock, then commitMu): the tasks are checked
		// exactly, and the pages go into the tasks' commit.
		wk.taskFiles.Lock()
		defer wk.taskFiles.Unlock()
		var err error
		if tw, err = wk.taskUndoLocked(user, plan.tasks); err != nil {
			return nil, err
		}
		if len(plan.steps) == 0 && len(tw.back)+len(tw.gone)+len(tw.returned) == 0 {
			return nil, refuseTextAs(refusedUnchanged, "The pages and tasks already are as they were before.")
		}
		done.tasksBack, done.tasksGone, done.tasksReturned = tw.back, tw.gone, tw.returned
	}
	if uploads := len(done.filesBack) + len(done.filesGone); uploads > 0 {
		// An upload isn't written under pagesMu but under uploadMu (after
		// the task files' lock, before commitMu, as storeUpload takes it
		// before its commit): each still as these changes left it, so one
		// uploaded meanwhile isn't overwritten.
		wk.uploadMu.Lock()
		defer wk.uploadMu.Unlock()
		history, dirty := wk.undoLookups(plan.shas(), uploads)
		for _, s := range plan.steps {
			if s.upload == "" {
				continue
			}
			if last := history.of(wk, s.upload, 1); len(last) != 1 || last[0] != s.newest || dirty.has(wk, s.upload, s.path) {
				return nil, refuseTextAs(refusedConflict, s.upload+" was changed again since: undoing would take that along. Its history has every version.")
			}
		}
	}
	paths, err := plan.write()
	if err != nil {
		return nil, err
	}
	if len(plan.steps) > 0 {
		wk.forgetUsage()
	}
	if tw != nil {
		return done, wk.taskFiles.WriteBothLocked(user, tw.active, tw.closed, message+suffix, paths...)
	}
	return done, notCommitted(wk.gitCommit(user.Name, message+suffix, paths...))
}

// write: the plan's pages and uploads written or taken away; the paths it
// was to write, for the commit.
func (p *undoPlan) write() ([]string, error) {
	paths := make([]string, len(p.steps))
	for i, s := range p.steps {
		paths[i] = s.path
		if s.text == nil {
			if err := os.Remove(s.path); err != nil {
				return nil, err
			}
			continue
		}
		if err := writeText(s.path, *s.text); err != nil {
			return nil, err
		}
	}
	return paths, nil
}

// undoBatch: from how many files on an undo asks git about all of them at
// once (historySince, uncommittedSet) rather than file by file: an import
// undone is thousands of files, two git processes each; an old change of
// a few files would have its log read from it to HEAD for nothing.
const undoBatch = 20

// undoLookups: how undoChangesOp asks, for files of the changes shas,
// what changed each since and whether it holds what isn't committed: at
// once for more than undoBatch files, else file by file (nil history,
// nil set).
func (wk *Wiki) undoLookups(shas []string, files int) (fileHistory, uncommitted) {
	if files <= undoBatch {
		return nil, nil
	}
	history, ok := wk.historySince(wk.oldestCommit(shas))
	if !ok {
		history = nil
	}
	return history, wk.uncommittedSet()
}

// uncommitted: the files git status calls changed (uncommittedSet); nil
// asks git for each (isUncommitted).
type uncommitted map[string]bool

func (u uncommitted) has(wk *Wiki, rel, path string) bool {
	if u == nil {
		return wk.isUncommitted(path)
	}
	return u[rel]
}

// keepPending: before a write that replaces or removes the page at path,
// what it holds uncommitted (an auto-save left, an edit on disk) is
// committed first by whoever wrote it ("Save <slug>"; Zonewiki if not known),
// the writer's own draft too: so the write never loses text that was never
// in git, and its own commit holds only its change. True when it did.
// (A write that continues the text, an auto-save or a checkbox, commits
// only another user's draft: commitOthersDraft.) A commit that fails
// stops the write: the text would be lost.
func (wk *Wiki) keepPending(path, slug string) (bool, error) {
	if path == "" || !exists(path) || !wk.isUncommitted(path) {
		return false, nil
	}
	if err := wk.gitCommit(wk.commitAuthorOf(path, ""), "Save "+slug, path); err != nil {
		return false, writeFailed(fmt.Sprintf("nothing was changed: %s has text not in git yet, which couldn't be committed first", slug), err)
	}
	return true, nil
}

// writeError: a write that failed part way: its own commit failed, or one
// that had to come first (keepPending), or a rename's links couldn't all be
// re-pointed; msg says what that left. A 500 from a route, a tool error the
// assistant reads from an MCP tool (handleMCP). written: the change itself
// is made, on disk, and what failed is only its commit (notCommitted).
type writeError struct {
	msg     string
	err     error
	written bool
}

func (e *writeError) Error() string { return e.msg + ": " + e.err.Error() }
func (e *writeError) Unwrap() error { return e.err }

func writeFailed(msg string, err error) error { return &writeError{msg: msg, err: err} }

// notCommitted: a write's own commit failed (gitCommit): the change is on
// disk, in the Uncommitted list, but not in the history.
func notCommitted(err error) error {
	if err == nil {
		return nil
	}
	return &writeError{msg: "the change is written but not committed", err: err, written: true}
}

// writtenAnyway: err says a change that is made, with something left to
// do about it (its commit: notCommitted), not one that wasn't made. What a
// write of several steps asks before it undoes the steps before: a step
// that is made is not undone for its commit.
func writtenAnyway(err error) bool {
	var we *writeError
	return errors.As(err, &we) && we.written
}

// errOr: err, or other when there is none.
func errOr(err, other error) error {
	if err != nil {
		return err
	}
	return other
}

// keepPendingPages: keepPending for a write to many pages: those with
// uncommitted changes are committed first, one commit per author, as
// "Save <what>". Returns how many were; a commit that fails stops the write.
func (wk *Wiki) keepPendingPages(paths []string, what string) (int, error) {
	pending := map[string]bool{}
	for _, f := range wk.gitUncommittedFiles() {
		pending[filepath.Join(wk.cfg.Data, f.Filepath)] = true
	}
	// One commit per author, in the order they first come.
	var authors []string
	byAuthor := map[string][]string{}
	n := 0
	for _, p := range paths {
		if pending[p] {
			a := wk.commitAuthorOf(p, "")
			if byAuthor[a] == nil {
				authors = append(authors, a)
			}
			byAuthor[a] = append(byAuthor[a], p)
			n++
		}
	}
	for _, a := range authors {
		if err := wk.gitCommit(a, "Save "+what, byAuthor[a]...); err != nil {
			return 0, writeFailed("nothing was changed: pages with text not in git yet couldn't be committed first", err)
		}
	}
	return n, nil
}

// pendingNote: what a tool's answer says when keepPending committed text
// the user may still be editing.
func pendingNote(slug string, kept bool) string {
	if !kept {
		return ""
	}
	return "\nNote: " + slug + " had changes that weren't committed yet (the user may be editing it " +
		"in the browser); they were committed first, as \"Save " + slug + "\", and kept."
}

// pendingPagesNote: pendingNote for keepPendingPages.
func pendingPagesNote(n int, what string) string {
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("\nNote: %d of the pages had changes that weren't committed yet (the user may be "+
		"editing them in the browser); they were committed first, as \"Save %s\", and kept.", n, what)
}
