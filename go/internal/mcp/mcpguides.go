// The MCP tools' guides: the wiki's guide and a folder's AGENTS.md or CLAUDE.md,
// which a write must have read (their ids as guides), and read_guides.

package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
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
// write check reads it (r, a wiki.GuideReading: the wiki's guide read from
// all its files at the top at once, the spaces' from all their guides):
// a file pulled in is put in at the first line that pulls it in where it
// isn't given yet (given: those given already, in this guide or one
// before), and its lines are read for what they pull in exactly where the
// check reads them (r.Reads), so what an assistant is given of the guides
// is what the check counts as theirs. A line that pulls in a file given
// already is left out; one the check doesn't read, one that pulls nothing
// (wiki.PullTarget) or nothing the check counts (a guide pulls in only
// pages of its own place, and r.Counts: a line written since r was read
// counts once it is read anew), or one whose file isn't a page of the
// wiki or is one user may not see, stays as written.
func (tl *Tools) guideText(r wiki.GuideReading, path string, user asker.Asker, given map[string]bool) string {
	root := pagefiles.ResolvePath(tl.wk.Cfg.Data)
	page := func(target string) bool {
		rel, ok := pagefiles.RelInside(root, target)
		if !ok {
			return false
		}
		slug := strings.TrimSuffix(filepath.ToSlash(rel), ".md")
		st, err := os.Stat(target)
		return err == nil && st.Mode().IsRegular() && tl.wk.SafePath(slug) == target && tl.wk.CanSee(user, slug)
	}
	var inline func(file string) string
	inline = func(file string) string {
		given[file] = true
		text, err := readPageText(file)
		if err != nil {
			return ""
		}
		reads := r.Reads(file)
		var out []string
		for _, line := range mdtext.SplitLines(text) {
			line = mdtext.LineBody(line)
			if m := wiki.ImportRE.FindStringSubmatch(strings.TrimSpace(line)); m != nil && reads {
				if target, ok := wiki.PullTarget(root, file, m[1]); ok && r.Pulls(file, target) && r.Counts(target) && page(target) {
					if !given[target] {
						out = append(out, inline(target))
					}
					continue
				}
			}
			out = append(out, line)
		}
		return strings.TrimSpace(strings.Join(out, "\n"))
	}
	return inline(path)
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

// folderGuides: the guides for a page at slug: the wiki's first, then each
// folder's on the way down to the page's, so a space's guide only for a
// page or folder of that space. Those user may read: the wiki's, whoever
// they are, not the guide of a space they aren't in.
func (tl *Tools) folderGuides(slug string, user asker.Asker) []guide {
	root := pagefiles.ResolvePath(tl.wk.Cfg.Data)
	parts := strings.Split(slug, "/")
	parts = parts[:len(parts)-1]
	// Each guide is read as the check reads it: the wiki's from all its
	// files at the top at once, a space's from all the spaces' guides.
	given := map[string]bool{}
	wikiReading := tl.wk.WikiGuideReading()
	var spacesReading *wiki.GuideReading
	var found []guide
	for depth := 0; depth <= len(parts); depth++ {
		folder := filepath.Join(append([]string{root}, parts[:depth]...)...)
		entries, err := os.ReadDir(folder)
		if err != nil {
			break // a folder the write creates: no guides below
		}
		// A folder's guide; at the top also the page wiki-guide, first, in
		// any case as the write check reads it (wiki.GuideAtTop).
		var files, first []string
		for _, e := range entries {
			p := filepath.Join(folder, e.Name())
			if st, err := os.Lstat(p); err != nil || !st.Mode().IsRegular() {
				continue // a symlink is no guide, as it is no page (SafePath)
			}
			switch {
			case depth == 0 && strings.EqualFold(e.Name(), wiki.GuideSlug+".md"):
				first = append(first, p)
			case wiki.GuideFiles[strings.ToLower(e.Name())]:
				files = append(files, p)
			}
		}
		for _, p := range append(first, files...) {
			p = pagefiles.ResolvePath(p)
			rel, ok := pagefiles.RelInside(root, p)
			if !ok {
				continue // a link to a file outside the wiki
			}
			g := strings.TrimSuffix(filepath.ToSlash(rel), filepath.Ext(rel))
			if given[p] || tl.wk.SafePath(g) != p || !tl.wk.CanSee(user, g) {
				continue
			}
			r := wikiReading
			if depth > 0 {
				if spacesReading == nil {
					sr := tl.wk.SpaceGuidesReading()
					spacesReading = &sr
				}
				r = *spacesReading
			}
			if text := tl.guideText(r, p, user, given); text != "" {
				sum := sha256.Sum256([]byte(text))
				found = append(found, guide{g + ":" + hex.EncodeToString(sum[:])[:8], g, text, tl.wk.GuideWhose(g)})
			}
		}
	}
	return found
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
		if tl.wk.ReadOnly(user, slug) && tl.wk.SafePath(slug) != "" {
			return ToolErr(tl.wk.ReadOnlyWhy(user, slug).String())
		}
	}
	given, err := idsArg(args, "guides", "guides must be a list of guide ids")
	if err != nil {
		return err
	}
	var needed []guide
	ids := map[string]bool{}
	for _, slug := range slugs {
		for _, g := range tl.folderGuides(slug, user) {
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
// guide's title), the root ("") first; those user may see.
func (tl *Tools) guidedFolders(user asker.Asker) [][2]string {
	root := pagefiles.ResolvePath(tl.wk.Cfg.Data)
	var folders []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if p != root && (strings.HasPrefix(d.Name(), "_") || strings.HasPrefix(d.Name(), ".")) {
			return filepath.SkipDir
		}
		entries, _ := os.ReadDir(p)
		for _, e := range entries {
			if !e.IsDir() && (wiki.GuideFiles[strings.ToLower(e.Name())] || p == root && wiki.GuideAtTop(e.Name())) {
				rel, _ := filepath.Rel(root, p)
				folders = append(folders, strings.TrimPrefix(filepath.ToSlash(rel), "."))
				break
			}
		}
		return nil
	})
	var out [][2]string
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
	return out
}

// toolList: the tools for tools/list. read_guides' description names the
// folders that have guides, so the model knows to read one before drafting
// for it. Who changes nothing (a viewer, a connection that only reads) is
// given no tool that writes.
func (tl *Tools) toolList(user asker.Asker) []map[string]any {
	all := mcpTools
	if tl.wk.ChangesNothing(user) {
		all = slices.DeleteFunc(slices.Clone(all), func(t map[string]any) bool { return writeTool(t["name"].(string)) })
	}
	folders := tl.guidedFolders(user)
	if len(folders) == 0 {
		return all
	}
	var lines []string
	for _, f := range folders[:min(len(folders), guidedShown)] {
		where := "the whole wiki"
		if f[0] != "" {
			where = f[0] + "/"
		}
		lines = append(lines, "- "+where+": "+f[1])
	}
	if len(folders) > guidedShown {
		lines = append(lines, fmt.Sprintf("- … and %d more folders", len(folders)-guidedShown))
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

func (tl *Tools) readGuides(args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	raw, err := strArg(args, "slug", false)
	if err != nil {
		return "", err
	}
	raw = strings.TrimSuffix(slugInput(raw), ".md")
	folder := strings.Trim(raw, "/")
	// A folder is one by the pages user sees in it, never by what is on
	// disk: whether another user's private folder, a group's they aren't
	// in, or a folder outside the wiki is there is none of their business.
	if folder != "" && tl.wk.SafePath(folder+"/page") == "" {
		return "", ToolErr(strconv.Quote(folder) + " is no page or folder of this wiki")
	}
	var slug string
	switch {
	case folder == "":
		slug = "page"
	case strings.HasSuffix(raw, "/") || slices.ContainsFunc(tl.wk.VisiblePages(user), func(p wiki.PageFile) bool {
		return strings.HasPrefix(p.Slug, folder+"/")
	}):
		slug = folder + "/page"
	default:
		if slug, err = tl.pageOrSeenSlug(folder, user); err != nil {
			return "", err
		}
	}
	// The wiki's guides are asked of the wiki's guide, which every user
	// reads, whatever the main space's list says; a folder's of the page.
	asked := slug
	if folder == "" {
		asked = wiki.GuideSlug
	}
	if !tl.wk.CanSee(user, asked) {
		return "", ToolErr(tl.NotYours(folder+"/", user))
	}
	known, err := idsArg(args, "guides", "guides must be a list of guide ids")
	if err != nil {
		return "", err
	}
	found := tl.folderGuides(slug, user)
	where := "the wiki"
	if folder != "" && slug == folder+"/page" {
		where = folder + "/"
	} else if folder != "" {
		where = slug
	}
	if len(found) == 0 {
		return "No guides apply to " + where + ": write as the conversation and the wiki suggest.", nil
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
	return strings.Join(out, "\n\n"), nil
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
	if !tl.wk.Cfg.Caps.History {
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
// isn't among them. Nothing for one who reaches the main space and no
// made space and writes wherever they reach.
func (tl *Tools) GroupsNote(user asker.Asker) string {
	roles := tl.yourSpaces(user, true)
	in := roles // the made spaces'
	var where []string
	if own := tl.wk.PrivateFolder(user); own != "" && !tl.wk.LacksPrivate(user) {
		where = append(where, own+"/ only this user")
		in = roles[1:]
	}
	if len(in) > 0 {
		where = append(where, strings.Join(reachedNames(in), ", ")+" the people in that space")
	}
	rule := "File what is meant for a space in its folder, and don't copy from a narrower place into a wider one unless the user says so; " +
		"a page moves to another space only once the user said yes to who will see it and who no longer will."
	switch main := place.Everyone(); {
	case tl.wk.Sees(main, user):
		roles = append(roles, tl.reachedAs(user, main, "the main space"))
		if len(in) == 0 && allWrite(roles) {
			return ""
		}
		if len(where) == 0 { // the main space alone, so a page's folder decides nothing
			return "\n\n" + strings.TrimPrefix(rolesNote(roles), " ")
		}
		return "\n\nWhere a page is kept is who sees it: " + strings.Join(append(where, "anywhere else everyone who uses the wiki"), ", ") + ". " + rule + rolesNote(roles)
	case len(where) == 0:
		return "\n\nNo space of this wiki is reached here, the main space neither: only the wiki's guide is read, and nothing can be written."
	}
	return "\n\nOnly these spaces are reached here: " + strings.Join(reachedNames(roles), ", ") +
		". The main space, every page outside the spaces' folders, is not: nothing there is read or written. " +
		"Where a page is kept is who sees it: " + strings.Join(where, ", ") + ". " + rule + rolesNote(roles)
}

// rolesNote: what the user may do in each space reached here (rolesSaid),
// as the instructions say it: pages are filed and lists made only where
// they write. Where they write in every one, the folders already named
// aren't named again: only those they own, if any.
func rolesNote(roles []reached) string {
	if allWrite(roles) {
		var owned []string
		for _, r := range roles {
			if r.owns {
				owned = append(owned, r.name)
			}
		}
		if len(owned) == 0 {
			return ""
		}
		return " They own " + strings.Join(owned, ", ") + "."
	}
	said := " Here the user " + rolesSaid(roles, false, true)
	if !slices.ContainsFunc(roles, func(r reached) bool { return r.writes }) {
		return said + ": nothing can be written, no page filed and no task list made."
	}
	return said + ": file pages and make task lists only where they write."
}

// instructionsFor: base (the server's instructions, with what holds for
// this user) and the wiki's guide, or the nudge to start one.
func (tl *Tools) instructionsFor(base string) string {
	guide := ""
	if p := tl.wk.SafePath(wiki.GuideSlug); p != "" {
		if text, err := readPageText(p); err == nil {
			guide = strings.TrimSpace(text)
		}
	}
	if guide == "" {
		return base + "\n\nThis wiki has no guide yet. When the user tells you " +
			"how they want it kept (where things go, which tags, page layouts, what stays " +
			"private), offer to write that down on the page 'wiki-guide': it is shown to " +
			"you at the start of every session."
	}
	guide = tasksyntax.CutRunes(guide, guideChars, "\n\n[… cut here: read_page \"wiki-guide\" for the rest]")
	// Some clients cut the instructions (Claude Code at about 2 KB), and so
	// the guide; the instructions point to read_guides, which gives it whole.
	return base + "\n\nThe user's guide for this wiki (the page 'wiki-guide'; " +
		"read_guides gives it too if this is cut). Follow it; where it differs from the advice " +
		"above, it wins. When the user settles a new convention, offer to add it there.\n\n" + guide
}
