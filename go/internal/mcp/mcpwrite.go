// The MCP tools that write pages: write_page (also a
// note), edit_page, append_to_page, rename_page (also a folder),
// delete_page, restore_page, file_note, rename_task_tag (replace_in_pages
// is in mcpreplace.go). Each write
// is a git commit, refused while a guide for the page isn't confirmed
// (checkGuides).

package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
)

func unixNano(n int64) time.Time { return time.Unix(0, n) }

// pageToWrite: the existing page write_page's slug (raw) names, "" for a
// new one; refused where it is there and overwrite isn't set, and an
// error where whether it is there couldn't be told: no new page is made
// over one that couldn't be looked at.
func (tl *Tools) pageToWrite(raw string, user asker.Asker, overwrite bool) (string, error) {
	existing, err := tl.mcpPageSlug(raw, user)
	if err == nil && existing != "" && !overwrite {
		err = ToolErr("Page " + strconv.Quote(existing) + " already exists. Change it with edit_page or append_to_page, " +
			"or set overwrite=true to replace all of it.")
	}
	return existing, err
}

// writePageArgs: how write_page is to write (note, overwrite, base_hash),
// one of another type refused: a base_hash dropped would replace the page
// without the merge it asks for.
func writePageArgs(args jsonobj.Obj) (quicknote, overwrite bool, baseHash string, err error) {
	if quicknote, err = boolArg(args, "note"); err != nil {
		return false, false, "", err
	}
	if overwrite, err = boolArg(args, "overwrite"); err != nil {
		return false, false, "", err
	}
	baseHash, err = strArg(args, "base_hash", false)
	return quicknote, overwrite, baseHash, err
}

//zone:complex 19
func (tl *Tools) writePage(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	content, err := strArg(args, "content", true)
	if err != nil {
		return "", err
	}
	quicknote, overwrite, baseHash, err := writePageArgs(args)
	if err != nil {
		return "", err
	} else if quicknote {
		return tl.writeQuicknote(ph, args, content, overwrite, base, user)
	}
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	existing, err := tl.pageToWrite(raw, user, overwrite)
	if err != nil {
		return "", err
	}
	slug := existing
	if slug == "" {
		if slug, err = tl.newOrProposedSlug(raw, user); err != nil {
			return "", err
		}
	}
	if err := tl.checkGuidesToPropose(args, slug, user); err != nil {
		return "", err
	}
	path := tl.wk.Access.PagePathKey(slug)
	content = store.TrimNewlines(content) + "\n"
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	pending, old, merged := "", "", ""
	change := func(old string) (string, error) {
		merged = "" // made again of a page changed meanwhile (ChangePageOp)
		if baseHash != "" && baseHash != mdtext.ContentHash(old) {
			merged = "\nThe page had changed since you read it; your changes were merged with the others (they touched different lines)."
			return tl.mergeWrite(slug, path, old, content, baseHash, user)
		}
		return content, nil
	}
	if tl.wk.Access.MayProposeGuide(user, slug) {
		answer, err := tl.proposeGuide(ph, args, base, user, slug, existing == "" || baseHash == "", change)
		return answer + strings.Replace(merged, "The page", "The text it is made from", 1), err // the page's, or a waiting proposal's
	}
	if existing == "" {
		if err = tl.wk.Pages.CreatePageOp(ph, user, slug, content, suffix); err != nil {
			return "", err
		}
	} else {
		var kept bool
		old, content, kept, err = tl.wk.Pages.ChangePageOp(ph, user, slug, "Update", suffix, baseHash == "", change)
		if err != nil {
			return "", overwriteRefused(err)
		}
		pending = pages.PendingNote(slug, kept)
	}
	out := "Created page " + slug + ".\n" + tl.pageInfo(slug, base, user)
	if existing != "" {
		out = "Replaced page " + slug + "." + merged + "\n" + tl.pageInfo(slug, base, user)
	} else {
		out += tl.similarNote(slug, content, user)
	}
	return out + pending + tl.unversionedPages(ph, slug).note() + tl.linkWarning(slug, old, content, user) + tl.guideNote(slug, user), nil
}

// similarNote: after write_page made the page slug: the pages with a name or
// a content like its own.
func (tl *Tools) similarNote(slug, content string, user asker.Asker) string {
	out, named := "", map[string]bool{}
	if similar := tl.similarPages(slug, mdtext.PageTitle(content, slug), user); len(similar) > 0 {
		out = "\nNote: pages with similar names exist; if this one repeats one of them, " +
			"merge it there (edit_page) and delete_page this one:"
		for _, p := range similar {
			out += "\n- " + p.Slug + " | " + p.Title
			named[p.Slug] = true
		}
	}
	return out + tl.closeInContent(slug, content, named, user)
}

// overwriteRefused: err of write_page's overwrite; one refused as git takes
// nothing of the page (access.ErrIgnored: without base_hash alone) with the
// way on.
func overwriteRefused(err error) error {
	if !errors.Is(err, access.ErrIgnored) {
		return err
	}
	return ToolErr(err.Error() + " Read the page with read_page and write again with its hash as base_hash: that replaces the text you read, which no version keeps.")
}

// mergeWrite: write_page's content for a page that changed since the
// model read it (base_hash, from read_page), merged as the editor's saves
// are; an error the model sees when the lines clash (with them) or there
// is nothing to merge from.
func (tl *Tools) mergeWrite(slug, path, current, content, baseHash string, user asker.Asker) (string, error) {
	again := " Read it again with read_page and write from that, or change the lines you mean with edit_page."
	base, kept := tl.wk.Pages.BaseText(baseHash)
	if !kept {
		return "", ToolErr("Nothing written: " + slug + " changed since you read it (hash " + baseHash +
			"), and Zonewiki no longer has that version to merge from." + again)
	}
	label := tl.wk.Pages.OtherAuthor(path, user.Name)
	if label == "" {
		label = "theirs"
	}
	merged, clean, err := tl.wk.Pages.MergeText(base, current, content, label)
	if err != nil {
		return "", ToolErr("Nothing written: " + slug + " changed since you read it, and Zonewiki can't merge (" +
			err.Error() + ")." + again)
	}
	if !clean {
		return "", ToolErr("Nothing written: " + slug + " changed since you read it, in lines you changed too. " +
			"Where they clash (yours, then the page's now):\n\n" + pages.ConflictBlocks(merged) + "\n" + again)
	}
	return merged, nil
}

// writeQuicknote: write_page with quicknote, a new note, named by slug
// (any words; Zonewiki puts the time in front) or else by the content's title.
func (tl *Tools) writeQuicknote(ph shared.PagesHeld, args jsonobj.Obj, content string, overwrite bool, base string, user asker.Asker) (string, error) {
	if overwrite {
		return "", ToolErr("A note is always a new one: overwrite doesn't apply. " +
			"Change an existing note with edit_page.")
	}
	name, err := strArg(args, "slug", false)
	if err != nil {
		return "", err
	}
	name = strings.TrimSpace(name)
	title := mdtext.PageTitle(content, "")
	if strings.TrimSpace(title) == "" && name == "" {
		return "", ToolErr("Give the note a title: start content with '# Title', or set slug.")
	}
	if strings.TrimSpace(title) == "" { // the title goes under the frontmatter, if any
		_, body := mdtext.ParseFrontmatter(content)
		content = content[:len(content)-len(body)] + "# " + name + "\n\n" + strings.TrimLeftFunc(body, unicode.IsSpace)
	}
	// Notes sit in the user's private folder: the guides of that folder
	// apply (CreateQuicknote refuses an asker without one).
	where := "note"
	if own := tl.wk.Access.PrivateFolder(user); own != "" {
		where = own + "/" + where
	}
	if err := tl.checkGuides(args, []string{where}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	if name == "" {
		name = title
	}
	slug, err := tl.wk.Pages.CreateQuicknote(ph, user, name, &content, suffix)
	if err != nil {
		return "", err
	}
	return "Created note " + slug + " (in Notes, not yet in the wiki; file_note " +
		"moves it there or appends it to a page).\n" + tl.pageInfo(slug, base, user) + tl.unversionedPages(ph, slug).note() + tl.linkWarning(slug, "", content, user), nil
}

// fileNote: the note's Move to wiki (name, folder,
// keep_date) or Append to page (page, heading), as in the browser.
//
//zone:complex 22
func (tl *Tools) fileNote(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	slug, err := tl.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	if !tl.wk.Access.IsQuicknote(slug) {
		return "", ToolErr(slug + " is not a note. rename_page moves a page, append_to_page adds text to one.")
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
		return "", ToolErr("Give either name (to move the note into the wiki as its own page) " +
			"or page (to append it to that page as a section), not both.")
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	if page != "" {
		return tl.appendNote(ph, args, slug, page, suffix, base, user)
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
		date = tl.wk.Pages.NoteDate(slug)
	}
	to := place.PromotedSlug(folder, name, date, tl.wk.Pages.NoteFolder(user))
	yes, err := tl.confirmArg(args, to)
	if err != nil {
		return "", err
	}
	if to != "" {
		if err := tl.checkGuides(args, []string{to}, user); err != nil {
			return "", err
		}
	}
	moved, kept, err := tl.wk.Pages.MoveQuicknote(ph, user, slug, folder, name, keepDate, suffix, yes)
	if err != nil {
		err = confirmHint(err, to)
	}
	left, err := pages.Partly(err)
	if err != nil {
		return "", err
	}
	pending := pages.PendingNote(slug, kept) + tl.unversionedPages(ph, moved).note() + left
	return "Moved note " + slug + " into the wiki as " + moved + "; links to it were updated. " +
		"No page links to it yet: add a link where it belongs (edit_page).\n" + tl.pageInfo(moved, base, user) + pending, nil
}

// appendNote: file_note's page, the note slug appended to it as a
// section (quicknote.append); into another space, asked first as Move
// to wiki is.
func (tl *Tools) appendNote(ph shared.PagesHeld, args jsonobj.Obj, slug, page string, suffix commitwords.Subject, base string, user asker.Asker) (string, error) {
	target, err := tl.namedPage(page, user)
	if err != nil {
		return "", err
	}
	heading, err := strArg(args, "heading", false)
	if err != nil {
		return "", err
	}
	if heading = strings.TrimSpace(heading); heading == "" {
		text, err := tl.pageText(slug)
		if err != nil {
			return "", err
		}
		heading = tl.wk.Pages.AppendHeading(slug, mdtext.PageTitle(text, slug))
	}
	if err := tl.checkGuides(args, []string{target}, user); err != nil {
		return "", err
	}
	// Into another space, asked first as Move to wiki is: the yes
	// names the page appended to.
	yes, err := tl.confirmArg(args, target)
	if err != nil {
		return "", err
	}
	anchor, kept, keptTarget, err := tl.wk.Pages.AppendQuicknote(ph, user, slug, target, heading, suffix, yes)
	if err != nil {
		err = confirmHint(err, target)
	}
	left, err := pages.Partly(err)
	if err != nil {
		return "", err
	}
	pending := pages.PendingNote(slug, kept) + pages.PendingNote(target, keptTarget) + tl.unversionedPages(ph, target).note()
	return "Appended note " + slug + " to " + target + " as the section “" + heading + "”, and deleted " +
		"the note; links to it now point at that section.\nurl: " + base + mdtext.PathURL("page", target) + "#" + anchor +
		"\nfile: " + tl.hostFile(target) + pending + left, nil
}

// textEdit: one replacement edit_page makes; which names it in errors
// ("Edit 2: ", "" for the only one).
type textEdit struct {
	which, old, repl string
	all              bool
}

// editNames: what an item of edit_page's edits may have, as its definition
// (mcp_tools.json) says.
var editNames = []string{"old_string", "new_string", "replace_all"}

// editArg: the edit o has (old_string → new_string, replace_all). new_string
// has to be there: only one given as "" deletes the text, never one
// missing or null.
func editArg(o jsonobj.Obj, which string) (textEdit, error) {
	old, err := strArg(o, "old_string", true)
	if err == nil && o.Null("new_string") {
		err = ToolErr("new_string is missing, so nothing was done: give the text to put there, or an empty one to delete old_string")
	}
	if err != nil {
		return textEdit{}, inEdit(which, err)
	}
	repl, err := strArg(o, "new_string", false)
	if err != nil {
		return textEdit{}, inEdit(which, err)
	}
	all, err := boolArg(o, "replace_all")
	if err != nil {
		return textEdit{}, inEdit(which, err)
	}
	return textEdit{which, old, repl, all}, nil
}

// inEdit: err, a tool error of one argument of the edit which names.
func inEdit(which string, err error) error { return ToolErr(which + err.Error()) }

// editsArg: the edits a call of edit_page asks for: its own, or those of
// edits (several), each with no name but editNames, as UnknownArgs has it
// for a tool's arguments: a new_string misspelled is not a deletion.
func editsArg(args jsonobj.Obj) (edits []textEdit, several bool, err error) {
	if args.Null("edits") {
		e, err := editArg(args, "")
		return []textEdit{e}, false, err
	}
	l, ok := jsonobj.As[[]json.RawMessage](args["edits"])
	if !ok || len(l) == 0 {
		return nil, true, ToolErr("edits must be a non-empty list of {old_string, new_string, replace_all}")
	}
	if args.Has("old_string") {
		return nil, true, ToolErr("give either old_string/new_string or edits, not both")
	}
	for i, raw := range l {
		o, ok := jsonobj.As[jsonobj.Obj](raw)
		if !ok {
			return nil, true, ToolErr("edits must be a non-empty list of {old_string, new_string, replace_all}")
		}
		which := fmt.Sprintf("Edit %d: ", i+1)
		for _, k := range otherArgs(o, editNames...) {
			if !o.Null(k) && !strings.HasPrefix(k, "_") {
				return nil, true, ToolErr(which + "an edit has no " + tasksyntax.CutRunes(k, 60, "…") + ", so nothing was done. It takes: " + strings.Join(editNames, ", "))
			}
		}
		e, err := editArg(o, which)
		if err != nil {
			return nil, true, err
		}
		edits = append(edits, e)
	}
	return edits, true, nil
}

// applyEdit: content with e applied, and how many places it changed.
func applyEdit(content, slug string, e textEdit) (string, int, error) {
	if e.old == e.repl {
		return "", 0, ToolErr(e.which + "old_string and new_string are the same: nothing to change")
	}
	count := strings.Count(content, e.old)
	if count == 0 {
		return "", 0, ToolErr(e.which + "old_string was not found in " + slug + ". It must match the page exactly, line breaks " +
			"and whitespace included; read_page shows the current text.")
	}
	if count > 1 && !e.all {
		return "", 0, ToolErr(fmt.Sprintf("%sold_string occurs %d times in %s. Include more of the surrounding text "+
			"to make it unique, or set replace_all=true to change every one.", e.which, count, slug))
	}
	return strings.ReplaceAll(content, e.old, e.repl), count, nil
}

func (tl *Tools) editPageTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	slug, err := tl.existingOrProposed(args, user)
	if err != nil {
		return "", err
	}
	if err := tl.checkGuidesToPropose(args, slug, user); err != nil {
		return "", err
	}
	edits, several, err := editsArg(args)
	if err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	// All or nothing: each edit applies to the text the ones before it left,
	// and the page is written only when every one of them matched.
	total := 0
	change := func(text string) (string, error) {
		total = 0 // made again of a page changed meanwhile (ChangePageOp)
		for _, e := range edits {
			var n int
			var err error
			if text, n, err = applyEdit(text, slug, e); err != nil {
				return "", err
			}
			total += n
		}
		return text, nil
	}
	if tl.wk.Access.MayProposeGuide(user, slug) {
		return tl.proposeGuide(ph, args, base, user, slug, false, change)
	}
	content, text, kept, err := tl.wk.Pages.ChangePageOp(ph, user, slug, "Update", suffix, false, change)
	if err != nil {
		return "", err
	}
	pending := pages.PendingNote(slug, kept)
	what := "1 occurrence"
	if total > 1 {
		what = fmt.Sprintf("%d occurrences", total)
	}
	done := "replaced " + what
	if several {
		done = fmt.Sprintf("applied %d edits, %s", len(edits), what)
	}
	pending += tl.unversionedPages(ph, slug).note()
	return "Edited page " + slug + ": " + done + ".\n" + tl.pageInfo(slug, base, user) + pending +
		tl.linkWarning(slug, content, text, user) + tl.guideNote(slug, user), nil
}

// appendAt: content with addition at the end of the section under heading;
// ok false when the page has no such heading.
func (tl *Tools) appendAt(content, addition, heading string) (string, bool) {
	lines := mdtext.SplitLines(content)
	_, end, ok := tl.sectionLines(lines, heading)
	if !ok {
		return "", false
	}
	out := store.TrimNewlines(strings.Join(lines[:end], "")) + "\n\n" + addition + "\n"
	if rest := strings.Join(lines[end:], ""); rest != "" {
		out += "\n" + rest
	}
	return out, true
}

func (tl *Tools) appendToPage(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	slug, err := tl.existingOrProposed(args, user)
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
	if err := tl.checkGuidesToPropose(args, slug, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	where := ""
	change := func(content string) (string, error) {
		text, ok := store.TrimNewlines(content)+"\n\n"+addition+"\n", true
		if heading != "" {
			if text, ok = tl.appendAt(content, addition, heading); !ok {
				return "", ToolErr(tl.noHeading(slug, content, heading) +
					" To start a new section, put its heading in content and leave out under_heading.")
			}
			where = " under " + strconv.Quote(heading)
		}
		return text, nil
	}
	if tl.wk.Access.MayProposeGuide(user, slug) {
		return tl.proposeGuide(ph, args, base, user, slug, false, change)
	}
	content, text, kept, err := tl.wk.Pages.ChangePageOp(ph, user, slug, "Append to", suffix, false, change)
	if err != nil {
		return "", err
	}
	pending := pages.PendingNote(slug, kept) + tl.unversionedPages(ph, slug).note()
	return "Appended to page " + slug + where + ".\n" + tl.pageInfo(slug, base, user) + pending +
		tl.linkWarning(slug, content, text, user) + tl.guideNote(slug, user), nil
}

// folderArg: the folder rename_page's slug names, if it names one: a
// trailing "/" ("projects/"), or no page by that name but pages below it.
// "" for a page; an error where the pages couldn't all be listed (anyPage).
func (tl *Tools) folderArg(raw string, user asker.Asker) (string, error) {
	folder := pagefiles.CleanFolder(raw)
	if folder == "" {
		return "", nil
	}
	// A page whose being there couldn't be told is taken for the page: the
	// rename then reads it, and says why it can't.
	if slug, err := tl.mcpPageSlug(raw, user); !strings.HasSuffix(strings.TrimSpace(raw), "/") && (slug != "" || err != nil) {
		return "", nil
	}
	some, err := tl.anyPage(user, folder, func(slug string) bool { return strings.HasPrefix(slug, folder+"/") })
	if err != nil || !some {
		return "", err
	}
	return folder, nil
}

// A list of moved pages in rename_page's result stops after this many.
const movesShown = 20

func (tl *Tools) renameFolder(ph shared.PagesHeld, folder string, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	raw, err := strArg(args, "new_slug", true)
	if err != nil {
		return "", err
	}
	// The target is a folder's name, not a page's: where each page lands is
	// judged by CheckFolderMove, by who writes there (so spaces takes a
	// folder's pages into the groups' folders, and nothing into spaces/
	// itself), which asks the name gate of it: here it refuses only what
	// the name rules or the store refuse of a name user sees (unkeptName).
	// What a viewer or a guide's name refuses is said as before.
	newFolder, err := tl.usableSlug(raw)
	if err != nil {
		return "", err
	}
	switch tl.wk.Access.NameFor(user, newFolder) {
	case access.NameRefused, access.NameUnkept:
		return "", tl.unkeptName(newFolder, user)
	case access.NameUnjudged:
		return "", tl.nameUnread(newFolder, user)
	}
	if tl.wk.Access.ReadOnly(user, newFolder) {
		return "", ToolErr(tl.wk.Access.ReadOnlyWhy(user, newFolder).String())
	}
	yes, err := tl.confirmArg(args, newFolder)
	if err != nil {
		return "", err
	}
	if _, err := tl.wk.Pages.CheckFolderMove(user, folder, newFolder, yes); err != nil {
		return "", confirmHint(folderMoveHint(err, folder, base), newFolder)
	}
	if err := tl.checkGuides(args, []string{folder + "/page", newFolder + "/page"}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	moves, changed, kept, err := tl.wk.Pages.MoveFolderOp(ph, user, folder, newFolder, suffix, yes)
	left, err := pages.Partly(err)
	if err != nil {
		return "", folderMoveHint(err, folder, base)
	}
	head := fmt.Sprintf("Moved folder %s/ to %s/: %s.", folder, newFolder, history.Counted(len(moves), "page", "pages"))
	if len(changed) > 0 {
		head += " Links to them were updated in " + history.Counted(len(changed), "file", "files") + "."
	}
	out := []string{head}
	for _, m := range moves[:min(len(moves), movesShown)] {
		out = append(out, "- "+m[0]+" → "+m[1])
	}
	if len(moves) > movesShown {
		out = append(out, fmt.Sprintf("… and %d more", len(moves)-movesShown))
	}
	if said := pages.EmptiedSpaceSaid(tl.wk.Pages.EmptiedSpace(user, folder, moves)); said != "" {
		out = append(out, said)
	}
	return strings.Join(out, "\n") + pages.PendingPagesNote(kept, folder+"/") + tl.unversionedMoves(ph, moves).note() + left, nil
}

// folderMoveHint: err of a folder's move, with the folder's address in the
// browser where the user may have to make the move there themselves (a guide
// no assistant takes along, a space they only read).
func folderMoveHint(err error, folder, base string) error {
	if rf, ok := refusal.RefusalOf(err); ok && rf.Kind == refusal.RefusedReadOnly {
		return ToolErr(rf.Text() + "\nThe folder: " + base + mdtext.PathURL("folder", folder))
	}
	return err
}

// renameTaskTag: the Rename… of /tasks?list=<name>, a list or a plain tag.
func (tl *Tools) renameTaskTag(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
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
	plan, err := tl.wk.Content.CheckTagRename(user, tag, name, merge)
	if err != nil {
		return "", err
	}
	if err := tl.checkGuides(args, plan.VisibleSlugs(tl.wk.Content, user), user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	done, err := tl.wk.Content.RenameTagOp(ph, user, tag, name, merge, suffix)
	if err != nil {
		return "", err
	}
	verb, notAll := "Renamed tag #"+plan.Old+" to #"+done.Name, "Tag #"+plan.Old+" isn't renamed to #"+done.Name+" everywhere"
	if done.Merged {
		verb, notAll = "Merged tag #"+plan.Old+" into #"+done.Name, "Tag #"+plan.Old+" isn't merged into #"+done.Name+" everywhere"
	}
	if done.InPart != "" {
		return tagRenameStopped(notAll, done.Commits, pages.TagRenamedInPartSaid(done.InPart, done.Kept, done.SettingsKept)), nil
	}
	return tagRenameAnswer(verb, done.Tasks, done.Pages, done.Settings, done.Commits, pages.TagRenamedInPartSaid("", done.Kept, done.SettingsKept), tl.unversionedWritten(ph, done.Written...)), nil
}

// tagRenameStopped: rename_task_tag's answer to a rename that stopped: first
// that some keep the old tag (notAll) and why (left,
// pages.TagRenamedInPartSaid's words), then how many commits it made; the
// tasks and pages it was to change aren't counted, as which of them it did
// change isn't known here.
func tagRenameStopped(notAll string, commits int, left string) string {
	return fmt.Sprintf("%s. %s. Commits made: %d.", notAll, left, commits)
}

// tagRenameAnswer: rename_task_tag's answer to a rename made whole: what it
// did (verb), the commits it made (one per store where its files are kept in several:
// content's tagRename.Commits; none said where none was made, or where git
// ignores one of its files), the tasks, the pages and how many tabs' filters and tags of new
// tasks (settings) it changed, and what it left with the old tag (left,
// pages.TagRenamedInPartSaid's words).
func tagRenameAnswer(verb string, tasks int, pageSlugs []string, settings, commits int, left string, unversioned unversioned) string {
	in := ""
	switch {
	case commits == 1:
		in = ", in one commit"
	case commits > 1:
		in = fmt.Sprintf(", in %d commits, one per space kept apart", commits)
	}
	out := verb + unversioned.commits(in) + ": " + history.Counted(tasks, "task", "tasks")
	if len(pageSlugs) > 0 {
		out += fmt.Sprintf(", %d %s (%s)", len(pageSlugs), history.Plural(len(pageSlugs), "page"), strings.Join(pageSlugs, ", "))
	}
	if settings > 0 {
		out += ", " + history.Counted(settings, "filter tab or setting for new tasks", "filter tabs or settings for new tasks")
	}
	if left != "" {
		out += ". " + left
	}
	return out + "." + unversioned.note()
}

// confirmArg: the digest of the question of a move to another space, to the
// name to (a page's slug, a folder's), a rename_page or file_note was told
// yes to: confirm is the name and the digest, as the refusal of the first
// try gave them (confirmHint). "" for none: a yes to another name, or to a
// question changed since, is none, and the move asks again.
func (tl *Tools) confirmArg(args jsonobj.Obj, to string) (string, error) {
	confirm, err := strArg(args, "confirm", false)
	if err != nil || confirm == "" {
		return "", err
	}
	name, digest := shared.SplitConfirm(confirm)
	if tl.pageSlug(name) != to {
		return "", nil
	}
	return digest, nil
}

// confirmHint: a move that asks first (AskError), as a tool says it, with
// the exact yes to pass with the second try: the name and the question's
// digest (shared.AskError.Confirm).
func confirmHint(err error, to string) error {
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		return askedHint(ask, ask.Confirm(to))
	}
	return err
}

// moveHint: a task's or a list's move to another space that asks first,
// as a tool says it (confirmHint), with the yes of the list's address it
// goes to (shared.AskError.Yes).
func moveHint(err error) error {
	if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
		return askedHint(ask, ask.Yes())
	}
	return err
}

// askedHint: the question ask, as a tool's refusal of its first try, and
// yes, the exact confirm to pass with the second.
func askedHint(ask *shared.AskError, yes string) error {
	return ToolErr("Not moved: " + ask.Text() + " To move it all the same, ask the user, then call again with confirm=" +
		strconv.Quote(yes) + " (that exact value: it answers this question only).")
}

func (tl *Tools) renamePageTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	if folder, err := tl.folderArg(raw, user); err != nil {
		return "", err
	} else if folder != "" {
		return tl.renameFolder(ph, folder, args, base, user)
	}
	slug, err := tl.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	rawNew, err := strArg(args, "new_slug", true)
	if err != nil {
		return "", err
	}
	newS, err := tl.newSlug(rawNew, user)
	if err != nil {
		return "", err
	}
	yes, err := tl.confirmArg(args, newS)
	if err != nil {
		return "", err
	}
	if _, _, err := tl.wk.Pages.CheckRename(user, slug, newS, yes); err != nil {
		if pe, ok := refusal.RefusalOf(err); ok {
			return "", ToolErr("Not renamed: " + pe.Text())
		}
		return "", confirmHint(err, newS)
	}
	if err := tl.checkGuides(args, []string{slug, newS}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	changed, kept, err := tl.wk.Pages.RenamePageOp(ph, user, slug, newS, suffix, yes)
	left, err := pages.Partly(err)
	if err != nil {
		return "", err
	}
	refs := ""
	if len(changed) > 0 {
		refs = " Links to it were updated in " + history.Counted(len(changed), "file", "files") + "."
	}
	return "Renamed page " + slug + " to " + newS + "." + refs + "\n" + tl.pageInfo(newS, base, user) + pages.PendingNote(slug, kept) + tl.unversionedPages(ph, newS).note() + left, nil
}

func (tl *Tools) deletePageTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	slug, err := tl.existingPage(args, "slug", user)
	if err != nil {
		return "", err
	}
	if tl.wk.Pages.IsProtected(slug) { // before the guides: they'd be asked for in vain
		return "", ToolErr(slug + " is the home page; it can't be deleted")
	}
	if err := tl.checkGuides(args, []string{slug}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	stats, listed := tl.linkStats(user)
	linking, unread := tl.wk.Pages.FindBacklinks(&shared.Req{User: user}, slug, stats)
	kept, err := tl.wk.Pages.DeletePageOp(ph, user, slug, suffix)
	if err != nil {
		return "", err
	}
	pending := pages.PendingNote(slug, kept)
	out := "Deleted page " + slug + "."
	if tl.wk.Store.Cfg.Caps.History {
		out += unversionedDelete(ph, slug).deleted()
	}
	if len(linking) > 0 {
		out += "\nThese pages still link to it: " + joinSlugs(linking)
	}
	return out + pending + listed.linksNote(unread), nil
}

func (tl *Tools) restorePage(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	if !tl.wk.Store.Cfg.Caps.History {
		return "", noHistory()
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
	if strings.HasSuffix(strings.TrimSpace(raw), "/") {
		return "", ToolErr(raw + " is a folder: restore_page brings back one page. A folder moved out of its space comes back page by page, each from the version before the move (history(slug) lists a page's versions).")
	}
	slug, err := tl.pageOrNewSlug(raw, user)
	if err != nil {
		return "", err
	}
	entries, err := tl.wk.Pages.PageLog(user, false, tl.wk.Access.PagePathKey(slug))
	if err != nil {
		return "", historyErr(err)
	}
	i := tl.versionOf(slug, entries, version)
	if i < 0 {
		return "", ToolErr(strconv.Quote(version) + " is not a version of " + slug + "; history(slug) lists them.")
	}
	if err := tl.checkGuides(args, []string{slug}, user); err != nil {
		return "", err
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	sha := entries[i].Sha
	old, kept, err := tl.wk.Pages.RestorePageOp(ph, user, slug, string(sha.ID), suffix)
	if err != nil {
		return "", err
	}
	what, before := "Brought back the deleted page", ""
	if old != nil {
		what, before = "Restored", *old
	}
	content, err := tl.pageText(slug)
	if err != nil { // restored all the same: only the note on its links is left out
		oplog.Logf("restore_page: the restored %s couldn't be read: %v", slug, err)
	}
	return what + " " + slug + " as of version " + sha.ID.Short() + " (" + entries[i].Time + ").\n" +
		tl.pageInfo(slug, base, user) + pages.PendingNote(slug, kept) + tl.unversionedPages(ph, slug).note() + tl.linkWarning(slug, before, content, user) + tl.guideNote(slug, user), nil
}

// undoPageLines: how many pages put back undo_changes describes, a line
// each (an import undone and redone puts back thousands).
const undoPageLines = 20

// undoChangesTool: undo_changes, the browser's Undo on Changes
// (UndoChangesOp): the changes named by their versions undone together.
func (tl *Tools) undoChangesTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	if !tl.wk.Store.Cfg.Caps.History {
		return "", noHistory()
	}
	versions, err := listArg(args, "versions", "versions must be a list of versions, as history gives them",
		func(s string) []string { return strings.Fields(strings.ReplaceAll(s, ",", " ")) })
	if err != nil {
		return "", err
	}
	if len(versions) == 0 {
		return "", ToolErr("versions: name the changes to undo, by their versions (history lists them)")
	}
	suffix, err := msgSuffix(args)
	if err != nil {
		return "", err
	}
	asked, err := tl.wk.Pages.UndoVersions(versions)
	if err != nil {
		return "", err
	}
	done, err := tl.wk.Content.UndoChangesOp(ph, user, asked, suffix, func(slugs []string) error { return tl.checkGuides(args, slugs, user) })
	if err != nil {
		return "", err
	}
	var lines []string
	for _, slug := range done.Back[:min(len(done.Back), undoPageLines)] {
		lines = append(lines, tl.pageInfo(slug, base, user)+tl.guideNote(slug, user))
	}
	if more := len(done.Back) - undoPageLines; more > 0 {
		lines = append(lines, "… and "+strconv.Itoa(more)+" more pages (history lists them)")
	}
	unversioned := tl.unversionedWritten(ph, done.Written...).and(unversioned{lost: done.Lost})
	out := history.UndoneSays(done) + unversioned.commits(" The undo is a change itself (history), and can be undone.") + unversioned.note()
	if len(lines) > 0 {
		out += "\n" + strings.Join(lines, "\n")
	}
	return out, nil
}
