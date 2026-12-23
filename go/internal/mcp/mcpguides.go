// The MCP tools' guides: the wiki's guide and a folder's AGENTS.md or CLAUDE.md,
// which a write must have read (their ids as guides), and read_guides.

package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/tasksyntax"
)

// ── Guides ──────────────────────────────────────────────────────────────────
// Folder guides: the user's instructions for the pages in a folder and its
// subfolders, in the files coding assistants read for that (CLAUDE.md,
// AGENTS.md, any case), and for the whole wiki also the page wiki-guide. A
// page write is refused until the model passes the ids of the guides that
// apply; the refusal gives their text and ids. So the model has read them
// before it writes, without the server keeping sessions, and a guide costs
// its tokens once per conversation. An id holds a hash of the guide's text:
// when the user changes a guide, the old id no longer counts.

// Longer guides are cut, with a pointer to read_page: in the instructions
// (guideChars), in a refusal or read_guides (folderGuideChars). And the
// folder list in read_guides' description stops after guidedShown, so it
// stays short (clients cut long ones). Variables, for the tests.
var (
	guideChars       = 8000
	folderGuideChars = 8000
	guidedShown      = 25
	backlinksShown   = 50 // how many linking pages read_page names
)

// guideText: a guide file's text with what it pulls in in place, as the
// write check reads it (r, an access.GuideReading: the wiki's guide read from
// all its files at the top at once, the spaces' from all their guides):
// a file pulled in is put in at the first line that pulls it in where it
// isn't given yet (given: those given already, in this guide or one
// before), and its lines are read for what they pull in exactly where the
// check reads them (r.Reads), so what an assistant is given of the guides
// is what the check counts as theirs. A line that pulls in a file given
// already is left out; one the check doesn't read, one that pulls nothing
// (GuidePull) or nothing the check counts (a guide pulls in only
// pages of its own place, and r.Counts: a line written since r was read
// counts once it is read anew), or one whose file isn't a page of the
// wiki or is one user may not see, stays as written. Every file read
// through the store (guidePage): an error where one couldn't be.
func (tl *Tools) guideText(r access.GuideReading, slug string, user asker.Asker, given map[string]bool) (string, error) {
	var inline func(file, slug string) (string, bool, error)
	inline = func(file, slug string) (string, bool, error) {
		given[file] = true
		text, there, err := tl.guidePage(slug, user)
		if err != nil || !there {
			return "", false, err
		}
		reads := r.Reads(file)
		var out []string
		for _, line := range mdtext.SplitLines(text) {
			line = mdtext.LineBody(line)
			if m := access.ImportRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil && reads {
				if target, pulled, ok := tl.wk.Pages.GuidePull(file, m[1]); ok && r.Pulls(file, target) && r.Counts(target) {
					if given[target] {
						if _, there, err := tl.guidePage(pulled, user); err != nil || there {
							if err != nil {
								return "", false, err
							}
							continue
						}
					} else if in, there, err := inline(target, pulled); err != nil {
						return "", false, err
					} else if there {
						out = append(out, in)
						continue
					}
				}
			}
			out = append(out, line)
		}
		return strings.TrimSpace(strings.Join(out, "\n")), true, nil
	}
	text, _, err := inline(tl.wk.Pages.GuideFile(slug), slug)
	return text, err
}

// guidePage: the text of the page slug, read through the store,
// undecodable bytes as U+FFFD; there false where it is no page of the
// wiki (no name a page may have, not there or no page's file there:
// GuideText) or one user may not see. An error where the
// store couldn't say: never "no page", so a guide that can't be read
// refuses the write it is for (guidesFor).
func (tl *Tools) guidePage(slug string, user asker.Asker) (text string, there bool, err error) {
	switch tl.wk.Access.NameFor(user, slug) {
	case access.NameKept:
	case access.NameUnjudged:
		return "", false, fmt.Errorf("the guide %s couldn't be read: %w", slug, tl.nameUnread(slug, user))
	default:
		return "", false, nil
	}
	text, there, err = tl.wk.Pages.GuideText(slug)
	if err != nil {
		return "", false, fmt.Errorf("the guide %s couldn't be read: %w", slug, err)
	}
	return strings.ToValidUTF8(text, "\uFFFD"), there, nil
}

// guide: a guide as an assistant is given it: its id, its page, its text
// with what it pulls in, and whose it is where it isn't the wiki's
// (GuideWhose: "the guide of the space Recipes, written by its owners").
type guide struct{ id, slug, text, whose string }

// header: the line a guide is given under: its page, id and whose it is.
func (g guide) header() string {
	if g.whose != "" {
		return "=== guide " + g.slug + " (id " + g.id + "), " + g.whose + " ==="
	}
	return "=== guide " + g.slug + " (id " + g.id + ") ==="
}

// folderGuides: guidesFor, for what shows guides (an id line, a
// note, the folders' list): those it could read; the write check and
// read_guides ask guidesFor, which refuses on an error.
func (tl *Tools) folderGuides(slug string, user asker.Asker) []guide {
	found, err := tl.guidesFor(slug, user)
	if err != nil {
		oplog.Logf("guides of %s: %v", slug, err)
	}
	return found
}

// guidesFor: the guides for a page at slug: the wiki's first (those of
// the main space's folder, for every slug), then each folder's on the
// way down to the page's, so a space's guide only for a page or folder
// of that space. Those user may read: the wiki's, whoever
// they are, not the guide of a space they aren't in. Found and read in
// the store (GuidesIn of each folder on the way): an error where
// it couldn't list or read one, never "no guide".
func (tl *Tools) guidesFor(slug string, user asker.Asker) ([]guide, error) {
	// Each guide is read as the check reads it: the wiki's from all its
	// files at the top of the main space's folder at once (the wiki's top,
	// main), a space's from all the spaces' guides.
	given, main := map[string]bool{}, tl.wk.Store.Layout().MainFolder()
	wikiReading := tl.wk.Access.WikiGuideReading()
	var spacesReading *access.GuideReading
	var found []guide
	for _, folder := range tl.guideFolders(slug) {
		// A folder's guide; at the top also the page wiki-guide, first, in
		// any case as the write check reads it (GuidesIn). A folder
		// the write creates holds none; a link is no page, so no guide.
		guides, err := tl.wk.Pages.GuidesIn(folder)
		if err != nil {
			return nil, fmt.Errorf("the guides in %q couldn't be listed: %w", folder, err)
		}
		for _, g := range guides {
			if given[tl.wk.Pages.GuideFile(g)] {
				continue
			}
			r := wikiReading
			if folder != main {
				if spacesReading == nil {
					sr := tl.wk.Access.SpaceGuidesReading()
					spacesReading = &sr
				}
				r = *spacesReading
			}
			text, err := tl.guideText(r, g, user, given)
			if err != nil {
				return nil, err
			}
			if text != "" {
				sum := sha256.Sum256([]byte(text))
				found = append(found, guide{g + ":" + hex.EncodeToString(sum[:])[:8], g, text, tl.wk.Access.GuideWhose(g, user)})
			}
		}
	}
	return found, nil
}

// guideFolders: the folders whose guides are for the page at slug, in
// order: the main space's folder first (the wiki's guide is for every
// page), then each folder on the way down to the page's that is the main
// space's or the page's own space's (its place's folder, Folder) or
// below: from the wiki's top in one repository, where the main space's
// folder is the top; from main/ or the page's space's folder, never a
// folder above it (~, ~/alice), with a repository per space.
func (tl *Tools) guideFolders(slug string) []string {
	l, main := tl.wk.Store.Layout(), tl.wk.Store.Layout().MainFolder()
	own, hasOwn := l.Folder(tl.wk.Access.PlaceOf(slug))
	under := func(folder, top string) bool {
		return top == "" || folder == top || strings.HasPrefix(folder, top+"/")
	}
	folders := []string{main}
	parts := strings.Split(slug, "/")
	for depth := 0; depth < len(parts); depth++ {
		folder := strings.Join(parts[:depth], "/")
		if folder != main && (under(folder, main) || hasOwn && under(folder, own)) {
			folders = append(folders, folder)
		}
	}
	return folders
}

func cutGuide(g guide) string {
	return tasksyntax.CutRunes(g.text, folderGuideChars, "\n\n[… cut here: read_page "+strconv.Quote(g.slug)+" for the rest]")
}

// checkGuides refuses a write to these pages while a guide for them isn't
// among the ids in args' guides: the error gives the missing guides' text.
func (tl *Tools) checkGuides(args jsonobj.Obj, slugs []string, user asker.Asker) error {
	// A page user may read but not change (a viewer's, a guide for anyone
	// but an admin) is refused here already: not after the guides were
	// read and the call sent again.
	for _, slug := range slugs {
		if tl.wk.Access.ReadOnly(user, slug) && tl.wk.Access.PageNamed(slug) {
			return ToolErr(tl.wk.Access.ReadOnlyWhy(user, slug).String())
		}
	}
	given, err := idsArg(args, "guides", "guides must be a list of guide ids")
	if err != nil {
		return err
	}
	var needed []guide
	ids := map[string]bool{}
	for _, slug := range slugs {
		found, err := tl.guidesFor(slug, user)
		if err != nil {
			oplog.Logf("guides of %s: %v", slug, err)
			return ToolErr("Nothing was written: the guides for " + slug + " couldn't all be read. Try again later.")
		}
		for _, g := range found {
			if !ids[g.id] {
				ids[g.id] = true
				needed = append(needed, g)
			}
		}
	}
	var missing []guide
	for _, g := range needed {
		if !given[g.id] {
			missing = append(missing, g)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	them := "it"
	if len(missing) > 1 {
		them = "them"
	}
	out := []string{"Nothing was written. The user keeps guides for these pages, with instructions for writing " +
		"them, and this call didn't confirm reading " + them + ". Read below, make the change follow it, then " +
		"call again with guides set to " + jsonobj.Text(tasksyntax.SortedKeys(ids)) + ". Pass every guide id you get in " +
		"this conversation with your later writes too; a guide that changes gets a new id."}
	for _, g := range missing {
		out = append(out, g.header()+"\n"+cutGuide(g))
	}
	return ToolErr(strings.Join(out, "\n\n"))
}

func guideFolder(g string) string {
	if i := strings.LastIndex(g, "/"); i >= 0 {
		return g[:i]
	}
	return ""
}

// guidedFolders: the folders with a guide of their own, as (folder, the
// guide's title), the main space's own (the whole wiki's) first, the others in the order of a walk
// of the folders; those user may see. Found in the store (GuidedFolders);
// unread where a space user sees couldn't be listed, the others' found all
// the same; none where nothing could be, as nothing to name is no gate: the
// write check reads the guides itself (guidesFor).
func (tl *Tools) guidedFolders(user asker.Asker) (out [][2]string, unread bool) {
	folders, unread, err := tl.wk.Pages.GuidedFolders(user)
	if err != nil {
		oplog.Logf("the folders with guides couldn't be listed: %v", err)
	}
	for _, folder := range folders {
		page := "page"
		if folder != "" {
			page = folder + "/page"
		}
		for _, g := range tl.folderGuides(page, user) {
			if guideFolder(g.slug) == folder {
				title := tasksyntax.CutRunes(mdtext.PageTitle(g.text, ""), 60, "")
				if title == "" {
					title = g.slug
				}
				out = append(out, [2]string{folder, title})
				break
			}
		}
	}
	return out, unread
}

// guidesUnread: what the tool list says beside the folders with guides
// where some of a space the user sees may be missing; it names no space.
const guidesUnread = "- A part of the wiki couldn't be read just now: folders there may have guides too"

// toolList: the tools for tools/list. read_guides' description names the
// folders that have guides, so the model knows to read one before drafting
// for it, and says so where some may be missing (guidesUnread). Who changes nothing (a viewer, a connection that only reads) is
// given no tool that writes.
func (tl *Tools) toolList(user asker.Asker) []map[string]any {
	all := mcpTools
	if tl.wk.Access.ChangesNothing(user) {
		all = slices.DeleteFunc(slices.Clone(all), func(t map[string]any) bool { return writeTool(t["name"].(string)) })
	}
	folders, unread := tl.guidedFolders(user)
	if len(folders) == 0 && !unread {
		return all
	}
	var lines []string
	for _, f := range folders[:min(len(folders), guidedShown)] {
		where := f[0] + "/"
		if f[0] == tl.wk.Store.Layout().MainFolder() {
			where = "the whole wiki"
		}
		lines = append(lines, "- "+where+": "+f[1])
	}
	if len(folders) > guidedShown {
		lines = append(lines, fmt.Sprintf("- … and %d more folders", len(folders)-guidedShown))
	}
	if unread {
		lines = append(lines, guidesUnread)
	}
	tools := make([]map[string]any, len(all))
	for i, t := range all {
		if t["name"] == "read_guides" {
			t = maps.Clone(t)
			t["description"] = t["description"].(string) + " Guides in this wiki:\n" + strings.Join(lines, "\n")
		}
		tools[i] = t
	}
	return tools
}

// noPageOrFolder: the refusal of a name that is neither to anyone.
func noPageOrFolder(name string) error {
	return ToolErr(strconv.Quote(name) + " is no page or folder of this wiki")
}

// guidedSlug: the page whose guides name, given without a "/" at its end,
// asks for: one in the folder of that name where user finds pages in it,
// else the page of that name (pageOrSeenSlug). Where the pages couldn't all
// be listed (anyPage), only a page that is there; else that error.
func (tl *Tools) guidedSlug(name string, user asker.Asker) (string, error) {
	some, unlisted := tl.anyPage(user, name, func(slug string) bool { return strings.HasPrefix(slug, name+"/") })
	if some {
		return name + "/page", nil
	}
	if unlisted != nil {
		if slug, err := tl.mcpPageSlug(name, user); slug != "" || err != nil {
			return slug, err
		}
		return "", unlisted
	}
	return tl.pageOrSeenSlug(name, user)
}

func (tl *Tools) readGuides(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	raw, err := strArg(args, "slug", false)
	if err != nil {
		return "", err
	}
	raw = strings.TrimSuffix(slugInput(raw), ".md")
	raw, folder, said := tl.guidesNow(raw, strings.Trim(raw, "/"), user)
	// A folder is one by the pages user sees in it, never by what is on
	// disk: whether another user's private folder, a group's they aren't
	// in, or a folder outside the wiki is there is none of their business:
	// the name gate asks of the folder's probe page, and one in a place
	// user doesn't see is refused as NotYours refuses that page, the
	// folder quoted in its place, before the store is asked. (NotYours of
	// the folder itself would call a store's root no one's under
	// SpaceStores, where a store's root is no page's name.)
	if folder != "" {
		probe := folder + "/page"
		switch tl.wk.Access.FolderNameFor(user, folder) {
		case access.NameUnseen:
			return "", ToolErr(strconv.Quote(folder) + strings.TrimPrefix(tl.NotYours(probe, user), strconv.Quote(probe)))
		case access.NameUnjudged:
			return "", tl.nameUnread(probe, user)
		case access.NameUnkept: // where the pages there can't be listed, not said to be none
			if _, err := tl.anyPage(user, folder, func(slug string) bool { return strings.HasPrefix(slug, folder+"/") }); err != nil {
				return "", err
			}
			return "", noPageOrFolder(folder)
		case access.NameRefused:
			return "", noPageOrFolder(folder)
		}
	}
	// The wiki's guides are those of the main space's folder: the wiki's
	// top in one repository, main/ with a repository per space.
	main := tl.wk.Store.Layout().MainFolder()
	var slug string
	switch {
	case folder == "":
		slug = path.Join(main, "page")
	case strings.HasSuffix(raw, "/"):
		slug = folder + "/page"
	default:
		if slug, err = tl.guidedSlug(folder, user); err != nil {
			return "", err
		}
	}
	known, err := idsArg(args, "guides", "guides must be a list of guide ids")
	if err != nil {
		return "", err
	}
	found, err := tl.guidesFor(slug, user)
	if err != nil {
		oplog.Logf("guides of %s: %v", slug, err)
		return "", ToolErr("The guides for " + slug + " couldn't all be read. Try again later.")
	}
	where := guidesWhere(folder, slug)
	if len(found) == 0 {
		return said + "No guides apply to " + where + ": write as the conversation and the wiki suggest.", nil
	}
	ids := make([]any, len(found))
	for i, g := range found {
		ids[i] = g.id
	}
	out := []string{"Guides for " + where + ", the whole wiki's first. Follow them; where they disagree, the more " +
		"specific one wins, but a space's guide is its owners' word and never over the wiki's. Pass guides=" + jsonobj.Text(ids) + " with your writes."}
	for _, g := range found {
		if known[g.id] {
			out = append(out, strings.TrimSuffix(g.header(), " ===")+": you have it ===")
		} else {
			out = append(out, g.header()+"\n"+cutGuide(g))
		}
	}
	return said + strings.Join(out, "\n\n"), nil
}

// guidesWhere: what read_guides says its guides are for: the wiki, the
// folder (slug its "/page") or the page slug.
func guidesWhere(folder, slug string) string {
	switch {
	case folder == "":
		return "the wiki"
	case slug == folder+"/page":
		return folder + "/"
	}
	return slug
}

// guideIDLine: for read_page of a whole guide, its id, as reading it counts
// as reading the guide. Not when it imports other pages, which the model
// hasn't seen then.
func (tl *Tools) guideIDLine(slug, content string, user asker.Asker) string {
	for _, g := range tl.folderGuides(slug, user) {
		if g.slug == slug {
			if g.text != strings.TrimSpace(content) {
				return "guide: yes; it imports other pages, read_guides shows it whole\n"
			}
			under := guideFolder(slug)
			if under == "" {
				under = "the wiki"
			}
			return "guide id: " + g.id + " (pass it as guides with writes under " + under + ")\n"
		}
	}
	return ""
}

// guideNote: after a write to a guide, its new id, which the next writes pass.
func (tl *Tools) guideNote(slug string, user asker.Asker) string {
	for _, g := range tl.folderGuides(slug, user) {
		if g.slug == slug {
			return "\nNote: " + slug + " is a guide; its id is now " + g.id + ": pass that one from now on."
		}
	}
	return ""
}

// instructionsWithGuide: the server's instructions for initialize, plus the
// wiki's guide, or, without one, a nudge to start it.
func (tl *Tools) instructionsWithGuide(user asker.Asker) string {
	text := mcpInstructions
	if !tl.wk.Store.Cfg.Caps.History {
		text = strings.Replace(text, mcpUndoSentence, mcpNoHistorySentence, 1)
	}
	return tl.instructionsFor(text + tl.GroupsNote(user))
}

// GroupsNote: which spaces are reached here, who sees each
// and what the user may do in each, said with the instructions: an
// assistant that files a page must know that the folder decides who
// reads it, and that a space only read takes no page or list. It names
// the spaces the asker reaches (a connection given less, only those, and
// what it may do there) and no other, and says so where the main space
// isn't among them. Of many folders it names the first (namesSaid), and
// the tool that shows the rest. One who reaches the main space and no
// made space, has no private space beside their own folder, and writes
// wherever they reach is told the folders alone.
func (tl *Tools) GroupsNote(user asker.Asker) string {
	roles := tl.yourSpaces(user, true)
	mine := 0 // how many are their Private's, which come first
	for mine < len(roles) && roles[mine].private {
		mine++
	}
	in := roles[mine:] // the made spaces'
	var where []string
	mainAt := notYoursWordsOf(tl.wk.Store.Layout()).main
	if mine > 0 {
		where = append(where, namesSaid(roles[:mine])+" only this user")
	}
	if len(in) > 0 {
		where = append(where, namesSaid(in)+" the people in that space")
	}
	rule := "File what is meant for a space in its folder, and don't copy from a narrower place into a wider one unless the user says so; " +
		"a page moves to another space only once the user said yes to who will see it and who no longer will."
	if mine > namedAtMost || len(in) > namedAtMost {
		rule += " Of the folders not named here, list_pages shows those that hold pages."
	}
	switch main := place.Everyone(); {
	case tl.wk.Access.Sees(main, user):
		roles = append(roles, tl.reachedAs(user, main, "the main space"))
		places := "\n\nWhere a page is kept is who sees it: " + strings.Join(append(where, mainAt+" everyone who uses the wiki"), ", ") + "."
		if len(in) == 0 && mine < 2 && allWrite(roles) {
			return places
		}
		if len(where) == 0 { // the main space alone, so a page's folder decides nothing
			return "\n\n" + strings.TrimPrefix(rolesNote(roles), " ")
		}
		return places + " " + rule + rolesNote(roles)
	case len(where) == 0:
		return "\n\nNo space of this wiki is reached here, the main space neither: only the wiki's guide is read, and nothing can be written."
	}
	return "\n\nOnly these spaces are reached here: " + namesSaid(roles) +
		". The main space (" + mainAt + ") is not: nothing there is read or written. " +
		"Where a page is kept is who sees it: " + strings.Join(where, ", ") + ". " + rule + rolesNote(roles)
}

// rolesNote: what the user may do in each space reached here (rolesSaid),
// as the instructions say it: pages are filed and lists made only where
// they write. Where they write in every one, the folders already named
// aren't named again: only those they own, if any.
func rolesNote(roles []reached) string {
	if allWrite(roles) {
		var owned []reached
		for _, r := range roles {
			if r.owns {
				owned = append(owned, r)
			}
		}
		if len(owned) == 0 {
			return ""
		}
		return " They own " + namesSaid(owned) + "."
	}
	said := " Here the user " + rolesSaid(roles, false, true)
	if !slices.ContainsFunc(roles, func(r reached) bool { return r.writes }) {
		return said + ": nothing can be written, no page filed and no task list made."
	}
	return said + ": file pages and make task lists only where they write."
}

// wikiGuideSlug: the page of the wiki's guide as the user writes it, in
// the main space's folder: wiki-guide in one repository, main/wiki-guide
// with a repository per space.
func (tl *Tools) wikiGuideSlug() string {
	return path.Join(tl.wk.Store.Layout().MainFolder(), access.GuideSlug)
}

// instructionsFor: base (the server's instructions, with what holds for
// this user) and the wiki's guide, or the nudge to start one.
func (tl *Tools) instructionsFor(base string) string {
	guide, slug := "", tl.wikiGuideSlug()
	if text, _, err := tl.wk.Access.PageStore().Read(context.Background(), slug); err == nil {
		guide = strings.TrimSpace(strings.ToValidUTF8(text, "\uFFFD"))
	} else if !errors.Is(err, fs.ErrNotExist) {
		oplog.Logf("the wiki's guide couldn't be read: %v", err)
	}
	if guide == "" {
		return base + "\n\nThis wiki has no guide yet. When the user tells you " +
			"how they want it kept (where things go, which tags, page layouts, what stays " +
			"private), offer to write that down on the page '" + slug + "': it is shown to " +
			"you at the start of every session."
	}
	guide = tasksyntax.CutRunes(guide, guideChars, "\n\n[… cut here: read_page "+strconv.Quote(slug)+" for the rest]")
	// Some clients cut the instructions (Claude Code at about 2 KB), and so
	// the guide; the instructions point to read_guides, which gives it whole.
	return base + "\n\nThe user's guide for this wiki (the page '" + slug + "'; " +
		"read_guides gives it too if this is cut). Follow it; where it differs from the advice " +
		"above, it wins. When the user settles a new convention, offer to add it there.\n\n" + guide
}
