// The MCP tools that write pages: write_page (also a
// note), edit_page, append_to_page, rename_page (also a folder),
// delete_page, restore_page, file_note, rename_task_tag (replace_in_pages
// is in mcpreplace.go). Each write
// is a git commit, refused while a guide for the page isn't confirmed
// (checkGuides).
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
)

func unixNano(n int64) time.Time { return time.Unix(0, n) }

func (wk *Wiki) writePage(args jsonObj, base string, user asker) (string, error) {
	content, err := strArg(args, "content", true)
	if err != nil {
		return "", err
	}
	quicknote, err := boolArg(args, "note")
	if err != nil {
		return "", err
	} else if quicknote {
		return wk.writeQuicknote(args, content, base, user)
	}
	overwrite := jsonobj.True(args["overwrite"])
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	existing := wk.mcpPageSlug(raw, user)
	if existing != "" && !overwrite {
		return "", toolErr("Page " + strconv.Quote(existing) + " already exists. Change it with edit_page or append_to_page, " +
			"or set overwrite=true to replace all of it.")
	}
	slug := existing
	if slug == "" {
		if slug, err = wk.newSlug(raw, user); err != nil {
			return "", err
		}
	}
	if err := wk.checkGuides(args, []string{slug}, user); err != nil {
		return "", err
	}
	path := wk.safePath(slug)
	content = trimNewlines(content) + "\n"
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	pending, old, merged := "", "", ""
	if existing == "" {
		if err := wk.createPageOp(user, slug, content, suffix); err != nil {
			return "", err
		}
	} else {
		var kept bool
		old, content, kept, err = wk.changePageOp(user, slug, "Update", suffix, func(old string) (string, error) {
			if baseHash, _ := jsonobj.As[string](args["base_hash"]); baseHash != "" && baseHash != mdtext.ContentHash(old) {
				merged = "\nThe page had changed since you read it; your changes were merged with the others (they touched different lines)."
				return wk.mergeWrite(slug, path, old, content, baseHash, user)
			}
			return content, nil
		})
		if err != nil {
			return "", err
		}
		pending = pendingNote(slug, kept)
	}
	out := "Created page " + slug + ".\n" + wk.pageInfo(slug, base)
	if existing != "" {
		out = "Replaced page " + slug + "." + merged + "\n" + wk.pageInfo(slug, base)
	} else {
		similar := wk.similarPages(slug, mdtext.PageTitle(content, slug), user)
		named := map[string]bool{}
		if len(similar) > 0 {
			out += "\nNote: pages with similar names exist; if this one repeats one of them, " +
				"merge it there (edit_page) and delete_page this one:"
			for _, p := range similar {
				out += "\n- " + p.Slug + " | " + p.Title
				named[p.Slug] = true
			}
		}
		out += wk.closeInContent(slug, content, named, user)
	}
	return out + pending + wk.linkWarning(slug, old, content, user) + wk.guideNote(slug, user), nil
}

// mergeWrite: write_page's content for a page that changed since the
// model read it (base_hash, from read_page), merged as the editor's saves
// are; an error the model sees when the lines clash (with them) or there
// is nothing to merge from.
func (wk *Wiki) mergeWrite(slug, path, current, content, baseHash string, user asker) (string, error) {
	again := " Read it again with read_page and write from that, or change the lines you mean with edit_page."
	base, kept := wk.baseText(baseHash)
	if !kept {
		return "", toolErr("Nothing written: " + slug + " changed since you read it (hash " + baseHash +
			"), and Zonewiki no longer has that version to merge from." + again)
	}
	label := wk.otherAuthor(path, user.Name)
	if label == "" {
		label = "theirs"
	}
	merged, clean, err := wk.mergeText(base, current, content, label)
	if err != nil {
		return "", toolErr("Nothing written: " + slug + " changed since you read it, and Zonewiki can't merge (" +
			err.Error() + ")." + again)
	}
	if !clean {
		return "", toolErr("Nothing written: " + slug + " changed since you read it, in lines you changed too. " +
			"Where they clash (yours, then the page's now):\n\n" + conflictBlocks(merged) + "\n" + again)
	}
	return merged, nil
}

// writeQuicknote: write_page with quicknote, a new note, named by slug
// (any words; Zonewiki puts the time in front) or else by the content's title.
func (wk *Wiki) writeQuicknote(args jsonObj, content, base string, user asker) (string, error) {
	if jsonobj.True(args["overwrite"]) {
		return "", toolErr("A note is always a new one: overwrite doesn't apply. " +
			"Change an existing note with edit_page.")
	}
	name, err := strArg(args, "slug", false)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	title := mdtext.PageTitle(content, "")
	if strings.TrimSpace(title) == "" && name == "" {
		return "", toolErr("Give the note a title: start content with '# Title', or set slug.")
	}
	if strings.TrimSpace(title) == "" { // the title goes under the frontmatter, if any
		_, body := mdtext.ParseFrontmatter(content)
		content = content[:len(content)-len(body)] + "# " + name + "\n\n" + strings.TrimLeftFunc(body, unicode.IsSpace)
	}
	// Notes sit at the wiki's root, with users in the user's
	// private folder: the guides of that folder apply.
	where := "note"
	if own := wk.privateFolder(user); own != "" {
		where = own + "/" + where
	}
	if err := wk.checkGuides(args, []string{where}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = title
	}
	slug, err := wk.createQuicknote(user, name, &content, suffix)
	if err != nil {
		return "", err
	}
	return "Created note " + slug + " (in Notes, not yet in the wiki; file_note " +
		"moves it there or appends it to a page).\n" + wk.pageInfo(slug, base) + wk.linkWarning(slug, "", content, user), nil
}

// fileNote: the note's Move to wiki (name, folder,
// keep_date) or Append to page (page, heading), as in the browser.
func (wk *Wiki) fileNote(args jsonObj, base string, user asker) (string, error) {
	slug, path, err := wk.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	if !wk.isQuicknote(slug) {
		return "", toolErr(slug + " is not a note. rename_page moves a page, append_to_page adds text to one.")
	}
	page, err := strArg(args, "page", false)
	if err != nil {
		return "", err
	}
	name, err := strArg(args, "name", false)
	if err != nil {
		return "", err
	}
	page, name = strings.TrimSpace(page), strings.TrimSpace(name)
	if (page == "") == (name == "") {
		return "", toolErr("Give either name (to move the note into the wiki as its own page) " +
			"or page (to append it to that page as a section), not both.")
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	if page != "" {
		target := wk.mcpPageSlug(page, user)
		if target == "" {
			return "", toolErr("No page " + strconv.Quote(page) + ". Use search_wiki or list_pages to find its slug.")
		}
		heading, err := strArg(args, "heading", false)
		if err != nil {
			return "", err
		}
		if heading = strings.TrimSpace(heading); heading == "" {
			text, err := readText(path)
			if err != nil {
				return "", err
			}
			heading = appendHeading(slug, mdtext.PageTitle(text, slug))
		}
		if err := wk.checkGuides(args, []string{target}, user); err != nil {
			return "", err
		}
		anchor, kept, keptTarget, err := wk.appendQuicknote(user, slug, target, heading, suffix)
		left, err := partly(err)
		if err != nil {
			return "", err
		}
		pending := pendingNote(slug, kept) + pendingNote(target, keptTarget)
		return "Appended note " + slug + " to " + target + " as the section “" + heading + "”, and deleted " +
			"the note; links to it now point at that section.\nurl: " + base + mdtext.PathURL("page", target) + "#" + anchor +
			"\nfile: " + wk.hostFile(target) + pending + left, nil
	}
	keepDate, err := boolArg(args, "keep_date")
	if err != nil {
		return "", err
	}
	folder, err := strArg(args, "folder", false)
	if err != nil {
		return "", err
	}
	date := ""
	if keepDate {
		date = noteDate(slug)
	}
	if s := mdtext.PromotedSlug(folder, name, date); s != "" {
		if err := wk.checkGuides(args, []string{s}, user); err != nil {
			return "", err
		}
	}
	moved, kept, err := wk.moveQuicknote(user, slug, folder, name, keepDate, suffix)
	left, err := partly(err)
	if err != nil {
		return "", err
	}
	pending := pendingNote(slug, kept) + left
	return "Moved note " + slug + " into the wiki as " + moved + "; links to it were updated. " +
		"No page links to it yet: add a link where it belongs (edit_page).\n" + wk.pageInfo(moved, base) + pending, nil
}

// applyEdit: content with one edit applied (old_string → new_string,
// replace_all), and how many places it changed. which names the edit in
// errors.
func applyEdit(content, slug string, edit jsonObj, which string) (string, int, error) {
	old, err := strArg(edit, "old_string", true)
	if err != nil {
		return "", 0, err
	}
	repl, err := strArg(edit, "new_string", false)
	if err != nil {
		return "", 0, err
	}
	if old == repl {
		return "", 0, toolErr(which + "old_string and new_string are the same: nothing to change")
	}
	count := strings.Count(content, old)
	if count == 0 {
		return "", 0, toolErr(which + "old_string was not found in " + slug + ". It must match the page exactly, line breaks " +
			"and whitespace included; read_page shows the current text.")
	}
	if count > 1 && !jsonobj.True(edit["replace_all"]) {
		return "", 0, toolErr(fmt.Sprintf("%sold_string occurs %d times in %s. Include more of the surrounding text "+
			"to make it unique, or set replace_all=true to change every one.", which, count, slug))
	}
	return strings.ReplaceAll(content, old, repl), count, nil
}

func (wk *Wiki) editPageTool(args jsonObj, base string, user asker) (string, error) {
	slug, _, err := wk.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	if err := wk.checkGuides(args, []string{slug}, user); err != nil {
		return "", err
	}
	edits := []jsonObj{args}
	several := !args.Null("edits")
	if several {
		l, ok := jsonobj.As[[]json.RawMessage](args["edits"])
		if !ok || len(l) == 0 {
			return "", toolErr("edits must be a non-empty list of {old_string, new_string, replace_all}")
		}
		edits = nil
		for _, e := range l {
			o, ok := jsonobj.As[jsonObj](e)
			if !ok {
				return "", toolErr("edits must be a non-empty list of {old_string, new_string, replace_all}")
			}
			edits = append(edits, o)
		}
		if args.Has("old_string") {
			return "", toolErr("give either old_string/new_string or edits, not both")
		}
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	// All or nothing: each edit applies to the text the ones before it left,
	// and the page is written only when every one of them matched.
	total := 0
	content, text, kept, err := wk.changePageOp(user, slug, "Update", suffix, func(text string) (string, error) {
		for i, e := range edits {
			which := ""
			if several {
				which = fmt.Sprintf("Edit %d: ", i+1)
			}
			var n int
			var err error
			if text, n, err = applyEdit(text, slug, e, which); err != nil {
				return "", err
			}
			total += n
		}
		return text, nil
	})
	if err != nil {
		return "", err
	}
	pending := pendingNote(slug, kept)
	what := "1 occurrence"
	if total > 1 {
		what = fmt.Sprintf("%d occurrences", total)
	}
	done := "replaced " + what
	if several {
		done = fmt.Sprintf("applied %d edits, %s", len(edits), what)
	}
	return "Edited page " + slug + ": " + done + ".\n" + wk.pageInfo(slug, base) + pending +
		wk.linkWarning(slug, content, text, user) + wk.guideNote(slug, user), nil
}

// appendAt: content with addition at the end of the section under heading;
// ok false when the page has no such heading.
func (wk *Wiki) appendAt(content, addition, heading string) (string, bool) {
	lines := mdtext.SplitLines(content)
	_, end, ok := wk.sectionLines(lines, heading)
	if !ok {
		return "", false
	}
	out := trimNewlines(strings.Join(lines[:end], "")) + "\n\n" + addition + "\n"
	if rest := strings.Join(lines[end:], ""); rest != "" {
		out += "\n" + rest
	}
	return out, true
}

func (wk *Wiki) appendToPage(args jsonObj, base string, user asker) (string, error) {
	slug, _, err := wk.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	addition, err := strArg(args, "content", true)
	if err != nil {
		return "", err
	}
	addition = strings.Trim(addition, "\n")
	heading, err := strArg(args, "under_heading", false)
	if err != nil {
		return "", err
	}
	heading = strings.TrimSpace(heading)
	if err := wk.checkGuides(args, []string{slug}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	where := ""
	content, text, kept, err := wk.changePageOp(user, slug, "Append to", suffix, func(content string) (string, error) {
		if heading == "" {
			return trimNewlines(content) + "\n\n" + addition + "\n", nil
		}
		text, ok := wk.appendAt(content, addition, heading)
		if !ok {
			return "", toolErr(wk.noHeading(slug, content, heading) +
				" To start a new section, put its heading in content and leave out under_heading.")
		}
		where = " under " + strconv.Quote(heading)
		return text, nil
	})
	if err != nil {
		return "", err
	}
	pending := pendingNote(slug, kept)
	return "Appended to page " + slug + where + ".\n" + wk.pageInfo(slug, base) + pending +
		wk.linkWarning(slug, content, text, user) + wk.guideNote(slug, user), nil
}

// folderArg: the folder rename_page's slug names, if it names one: a
// trailing "/" ("projects/"), or no page by that name but pages below it.
// "" for a page.
func (wk *Wiki) folderArg(raw string, user asker) string {
	folder := cleanFolder(raw)
	if folder == "" || !strings.HasSuffix(strings.TrimSpace(raw), "/") && wk.mcpPageSlug(raw, user) != "" {
		return ""
	}
	for _, p := range wk.visiblePages(user) {
		if strings.HasPrefix(p.Slug, folder+"/") {
			return folder
		}
	}
	return ""
}

// A list of moved pages in rename_page's result stops after this many.
const movesShown = 20

func (wk *Wiki) renameFolder(folder string, args jsonObj, base string, user asker) (string, error) {
	raw, err := strArg(args, "new_slug", true)
	if err != nil {
		return "", err
	}
	newFolder, err := wk.newSlug(raw, user)
	if err != nil {
		return "", err
	}
	asked, err := moveArg(args)
	if err != nil {
		return "", err
	}
	if _, err := wk.checkFolderMove(user, folder, newFolder, asked); err != nil {
		return "", narrowHint(err)
	}
	if err := wk.checkGuides(args, []string{folder + "/page", newFolder + "/page"}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	moves, changed, kept, err := wk.moveFolderOp(user, folder, newFolder, suffix, asked)
	left, err := partly(err)
	if err != nil {
		return "", err
	}
	head := fmt.Sprintf("Moved folder %s/ to %s/: %d pages.", folder, newFolder, len(moves))
	if len(changed) > 0 {
		head += fmt.Sprintf(" Links to them were updated in %d files.", len(changed))
	}
	out := []string{head}
	for _, m := range moves[:min(len(moves), movesShown)] {
		out = append(out, "- "+m[0]+" → "+m[1])
	}
	if len(moves) > movesShown {
		out = append(out, fmt.Sprintf("… and %d more", len(moves)-movesShown))
	}
	return strings.Join(out, "\n") + pendingPagesNote(kept, folder+"/") + left, nil
}

// renameTaskTag: the Rename… of /tasks?list=<name>, a list or a plain tag.
func (wk *Wiki) renameTaskTag(args jsonObj, base string, user asker) (string, error) {
	tag, err := strArg(args, "tag", true)
	if err != nil {
		return "", err
	}
	name, err := strArg(args, "new_tag", true)
	if err != nil {
		return "", err
	}
	merge, err := boolArg(args, "merge")
	if err != nil {
		return "", err
	}
	plan, err := wk.checkTagRename(user, tag, name, merge)
	if err != nil {
		return "", err
	}
	if err := wk.checkGuides(args, plan.visibleSlugs(wk, user), user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	done, err := wk.renameTagOp(user, tag, name, merge, suffix)
	if err != nil {
		return "", err
	}
	verb := "Renamed tag #" + plan.old + " to #" + done.Name
	if done.Merged {
		verb = "Merged tag #" + plan.old + " into #" + done.Name
	}
	out := fmt.Sprintf("%s, in one commit: %d %s", verb, done.Tasks, plural(done.Tasks, "task"))
	if len(done.Pages) > 0 {
		out += fmt.Sprintf(", %d %s (%s)", len(done.Pages), plural(len(done.Pages), "page"), strings.Join(done.Pages, ", "))
	}
	return out + ".", nil
}

// moveArg: what a rename_page has been asked already: a move to more people
// is what its user asked for; one to fewer wants narrow=true, said by who
// knows whom it takes the page from (the refusal names them).
func moveArg(args jsonObj) (moveSure, error) {
	narrow, err := boolArg(args, "narrow")
	return moveSure{wider: true, narrower: narrow}, err
}

// narrowHint: a move that asks first (askError), as a tool says it.
func narrowHint(err error) error {
	if ask := (*askError)(nil); errors.As(err, &ask) {
		return toolErr("Not moved: " + ask.text() + " To move it all the same, ask the user, then call again with narrow=true.")
	}
	return err
}

func (wk *Wiki) renamePageTool(args jsonObj, base string, user asker) (string, error) {
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	if folder := wk.folderArg(raw, user); folder != "" {
		return wk.renameFolder(folder, args, base, user)
	}
	slug, _, err := wk.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	rawNew, err := strArg(args, "new_slug", true)
	if err != nil {
		return "", err
	}
	newS, err := wk.newSlug(rawNew, user)
	if err != nil {
		return "", err
	}
	asked, err := moveArg(args)
	if err != nil {
		return "", err
	}
	if _, _, err := wk.checkRename(user, slug, newS, asked); err != nil {
		if pe, ok := refusalOf(err); ok {
			return "", toolErr("Not renamed: " + pe.text())
		}
		return "", narrowHint(err)
	}
	if err := wk.checkGuides(args, []string{slug, newS}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	changed, kept, err := wk.renamePageOp(user, slug, newS, suffix, asked)
	left, err := partly(err)
	if err != nil {
		return "", err
	}
	refs := ""
	if len(changed) > 0 {
		refs = fmt.Sprintf(" Links to it were updated in %d files.", len(changed))
	}
	return "Renamed page " + slug + " to " + newS + "." + refs + "\n" + wk.pageInfo(newS, base) + pendingNote(slug, kept) + left, nil
}

func (wk *Wiki) deletePageTool(args jsonObj, base string, user asker) (string, error) {
	slug, _, err := wk.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	if wk.isProtected(slug) { // before the guides: they'd be asked for in vain
		return "", toolErr(slug + " is the home page; it can't be deleted")
	}
	if err := wk.checkGuides(args, []string{slug}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	var linking []PageRef
	for _, b := range wk.findBacklinks(slug) {
		if wk.canSee(user, b.Slug) {
			linking = append(linking, b)
		}
	}
	kept, err := wk.deletePageOp(user, slug, suffix)
	if err != nil {
		return "", err
	}
	pending := pendingNote(slug, kept)
	out := "Deleted page " + slug + "."
	if wk.cfg.GitEnabled {
		out += " It can be restored from Deleted Pages (git history)."
	}
	if len(linking) > 0 {
		var slugs []string
		for _, b := range linking {
			slugs = append(slugs, b.Slug)
		}
		out += "\nThese pages still link to it: " + strings.Join(slugs, ", ")
	}
	return out + pending, nil
}

func (wk *Wiki) restorePage(args jsonObj, base string, user asker) (string, error) {
	if !wk.cfg.GitEnabled {
		return "", noGit()
	}
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	version, err := strArg(args, "version", true)
	if err != nil {
		return "", err
	}
	version = strings.ToLower(strings.TrimSpace(version))
	slug, err := wk.pageOrNewSlug(raw, user)
	if err != nil {
		return "", err
	}
	entries := wk.pageLog(user, wk.safePath(slug))
	i := versionOf(entries, version)
	if i < 0 {
		return "", toolErr(strconv.Quote(version) + " is not a version of " + slug + "; history(slug) lists them.")
	}
	if err := wk.checkGuides(args, []string{slug}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	sha := entries[i].Sha
	old, kept, err := wk.restorePageOp(user, slug, sha, suffix)
	if err != nil {
		return "", err
	}
	what, before := "Brought back the deleted page", ""
	if old != nil {
		what, before = "Restored", *old
	}
	content, _ := readText(wk.safePath(slug))
	return what + " " + slug + " as of version " + mdtext.RunePrefix(sha, 7) + " (" + entries[i].Time + ").\n" +
		wk.pageInfo(slug, base) + pendingNote(slug, kept) + wk.linkWarning(slug, before, content, user) + wk.guideNote(slug, user), nil
}

// undoPageLines: how many pages put back undo_changes describes, a line
// each (an import undone and redone puts back thousands).
const undoPageLines = 20

// undoChangesTool: undo_changes, the browser's Undo on Changes
// (undoChangesOp): the changes named by their versions undone together.
func (wk *Wiki) undoChangesTool(args jsonObj, base string, user asker) (string, error) {
	if !wk.cfg.GitEnabled {
		return "", noGit()
	}
	versions, err := listArg(args, "versions", "versions must be a list of versions, as history gives them",
		func(s string) []string { return strings.Fields(strings.ReplaceAll(s, ",", " ")) })
	if err != nil {
		return "", err
	}
	if len(versions) == 0 {
		return "", toolErr("versions: name the changes to undo, by their versions (history lists them)")
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	done, err := wk.undoChangesOp(user, versions, suffix, func(slugs []string) error { return wk.checkGuides(args, slugs, user) })
	if err != nil {
		return "", err
	}
	var lines []string
	for _, slug := range done.back[:min(len(done.back), undoPageLines)] {
		lines = append(lines, wk.pageInfo(slug, base)+wk.guideNote(slug, user))
	}
	if more := len(done.back) - undoPageLines; more > 0 {
		lines = append(lines, "… and "+strconv.Itoa(more)+" more pages (history lists them)")
	}
	out := undoneSays(done) + " The undo is a change itself (history), and can be undone."
	if len(lines) > 0 {
		out += "\n" + strings.Join(lines, "\n")
	}
	return out, nil
}
