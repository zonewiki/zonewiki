// Notes: quick notes with a timestamped name,
// kept in Notes module until moved into the wiki or appended to a
// page. The web routes and the MCP tools share these, so both make the same
// files and commits; suffix follows a commit's message (the MCP tools'
// summary and "(MCP)").

package wiki

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// IsQuicknote: slug is a note (QuicknoteRE): at the top level, or (with
// users) at the top of a user's private folder.
func (wk *Wiki) IsQuicknote(slug string) bool {
	if !place.QuicknoteRE.MatchString(slug) {
		return false
	}
	if !place.InUserFolder(slug) {
		return true
	}
	return wk.PlaceOf(slug).Personal()
}

// NoteDate: the day a note was created (YYYY-MM-DD).
func NoteDate(slug string) string {
	m := place.QuicknoteRE.FindStringSubmatch(slug)
	if m == nil {
		return ""
	}
	return mdtext.RunePrefix(m[1], 10)
}

// AppendHeading: the section heading a note gets on the page it is
// appended to: its title and its day.
func AppendHeading(slug, title string) string { return title + " (" + NoteDate(slug) + ")" }

// CreateQuicknote makes a note named after title (a / in it is a
// hyphen), with content, or just `# title`; returns its slug. With users
// it goes in the user's private folder: notes are your own. Two notes of
// one name in the same second: the second gets the next second's stamp.
func (wk *Wiki) CreateQuicknote(user Asker, title string, content *string, suffix string) (string, error) {
	if title = strings.TrimSpace(title); title == "" {
		title = "Untitled"
	}
	if err := pagefiles.TitleRefused(title); err != nil { // the note's first line, "# title"
		return "", err
	}
	name := mdtext.ToSlug(strings.ReplaceAll(title, "/", "-"))
	if name == "" {
		name = "untitled"
	}
	folder := wk.PrivateFolder(user)
	if folder != "" {
		folder += "/"
	}
	at := wk.Now()
	var slug, path string
	for {
		slug = folder + at.Format("2006-01-02_15-04-05") + "_" + name
		if path = wk.SafePath(slug); path == "" {
			return "", refusal.Refuse(msgNoteNameInvalid, title)
		}
		// A note is a page in its user's folder, and made by who may write
		// there: not a viewer, nor an asker that wasn't given the folder.
		if !wk.CanWrite(user, slug) {
			if wk.LacksPrivate(user) {
				return "", refusal.Refuse(msgNoPrivate)
			}
			return "", wk.notWritable(user, slug, msgNoteNotMade.With(title))
		}
		if !pagefiles.Exists(path) {
			break
		}
		at = at.Add(time.Second)
	}
	text := "# " + title + "\n\n"
	if content != nil {
		text = store.TrimNewlines(*content) + "\n"
	}
	if err := wk.CheckRoom(int64(len(text))); err != nil {
		return "", err
	}
	if err := wk.writeFile(user, path, &text, nil); err != nil {
		return "", err
	}
	wk.Added(int64(len(text)))
	return slug, pagefiles.NotCommitted(wk.GitCommit(user.Name, commitwords.PageCreated.Say(slug)+suffix, path))
}

// NotePath: the file of a note user may change.
func (wk *Wiki) NotePath(user Asker, slug string) (string, error) {
	p, err := wk.writablePage(user, slug)
	if err != nil {
		return "", refusal.RefuseAs(refusal.RefusedNotFound, msgNoNote, slug)
	}
	if !wk.IsQuicknote(slug) {
		return "", refusal.Refuse(msgNotNote, slug)
	}
	return p, nil
}

// MoveQuicknote moves a note into the wiki (Move to wiki): a rename
// to folder/name, links following, with its own commit message, what the
// note held uncommitted committed first (keepPending). Out of the personal
// space it is a move to another space, asked first as any is (yes, as for
// CheckRename). Returns the new slug, and whether it kept any.
func (wk *Wiki) MoveQuicknote(user Asker, slug, folder, name string, keepDate bool, suffix, yes string) (string, bool, error) {
	oldPath, err := wk.NotePath(user, slug)
	if err != nil {
		return "", false, err
	}
	date := ""
	if keepDate {
		date = NoteDate(slug)
	}
	newSlug := mdtext.PromotedSlug(folder, name, date)
	if err := wk.CheckQuicknoteMove(user, slug, newSlug, yes); err != nil {
		return "", false, err
	}
	kept := false
	keep := func() (err error) {
		kept, err = wk.keepPending(oldPath, slug)
		return err
	}
	_, err = wk.movePage(user, oldPath, wk.SafePath(newSlug), slug, newSlug, commitwords.NotePromoted.Say(slug, newSlug)+suffix, keep)
	if _, ok := err.(*linksLeft); err != nil && !ok {
		return "", kept, err
	}
	return newSlug, kept, err // moved, links left or not
}

// CheckQuicknoteMove: why the note slug, which user may change (the door
// asked: NotePath), can't move into the wiki as newSlug (mdtext.PromotedSlug
// of the dialog's folder and name; "" for no name), if not: no name, a name
// that is still a note's, any reason a rename gives (checkTarget, yes as
// for CheckRename). The page view puts Move to wiki's refusal and question
// again from it, of the name alone.
func (wk *Wiki) CheckQuicknoteMove(user Asker, slug, newSlug, yes string) error {
	switch {
	case newSlug == "":
		return refusal.Refuse(msgNotePageNameMissing)
	case wk.IsQuicknote(newSlug):
		return refusal.Refuse(msgNoteNameStillNote)
	}
	return wk.checkTarget(user, slug, newSlug, yes)
}

var headingTextRE = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*$`)

// appendAsked: the heading (cleaned), the file of the page target the note
// slug (its file oldPath) is to be appended to, and the page's text with the
// note appended, as AppendQuicknote asks; refused where it can't be: no
// page user may change of that name, the note itself, no heading, one the
// page has, or a text a guide's pull refuses (guidePullRefused).
func (wk *Wiki) appendAsked(user Asker, slug, oldPath, target, heading string) (string, string, string, error) {
	if err := headingRefused(heading); err != nil {
		return "", "", "", err
	}
	// [ ] | would break the wikilinks that now point at the section.
	heading = strings.TrimSpace(mdtext.WikilinkBreakers.ReplaceAllString(heading, ""))
	targetPath := ""
	if target != "" && wk.CanWrite(user, target) {
		targetPath = wk.SafePath(target)
	}
	switch {
	case targetPath == "" || !pagefiles.Exists(targetPath):
		if target == "" {
			return "", "", "", refusal.Refuse(msgNoteTargetMissing)
		}
		return "", "", "", refusal.Refuse(msgNoteNoTarget, target)
	case target == slug:
		return "", "", "", refusal.Refuse(msgNoteTargetIsNote)
	case heading == "":
		return "", "", "", refusal.Refuse(msgNoteHeadingMissing)
	}
	pageText, err := pagefiles.ReadText(targetPath)
	if err != nil {
		return "", "", "", err
	}
	anchor := mdtext.SectionAnchor(heading)
	masked, stash := mdtext.MaskCode(pageText) // no headings in code; a heading's own code counts
	for _, m := range headingTextRE.FindAllStringSubmatch(masked, -1) {
		if mdtext.SectionAnchor(mdtext.UnmaskCode(m[1], stash)) == anchor {
			return "", "", "", refusal.Refuse(msgNoteSectionExists, target, heading)
		}
	}
	note, err := pagefiles.ReadText(oldPath)
	if err != nil {
		return "", "", "", err
	}
	section, tags := mdtext.NoteAsSection(note, heading)
	section = wk.listsKept(section, slug, target) // read where the page is, it shows the note's lists
	pageText = store.TrimNewlines(mdtext.AddFrontmatterTags(pageText, tags)) + "\n\n" + section
	if err := wk.guidePullRefused(user, targetPath, pageText); err != nil {
		return "", "", "", err
	}
	return heading, targetPath, pageText, nil
}

// headingRefused: why heading can't be a note's section's heading, if
// not: one with a line break (mdtext.HasLineBreak) would put lines of its
// own into the page and into every link re-pointed at the section, on
// pages whose writer never typed them.
func headingRefused(heading string) error {
	if mdtext.HasLineBreak(heading) {
		return refusal.Refuse(msgNoteHeadingLines)
	}
	return nil
}

// CheckAppend: why AppendQuicknote of the note slug to the page target
// under heading would be refused, nil when it would go on; nothing is
// written. Append to page's dialog says its refusal again from it, of the
// page and heading alone.
func (wk *Wiki) CheckAppend(user Asker, slug, target, heading string) error {
	oldPath, err := wk.NotePath(user, slug)
	if err != nil {
		return err
	}
	_, _, _, err = wk.appendAsked(user, slug, oldPath, target, heading)
	return err
}

// AppendQuicknote appends a note to the page target as a `## heading`
// section (its tags into the page's frontmatter) and deletes the note;
// links to the note point at that section, all in one commit (those
// elsewhere than beside the page, or that user doesn't write, in
// Zonewiki's: repointedApart); what the
// note and the page held uncommitted is committed first (keepPending), by
// either door, so the commit holds only the append, and only once the
// append may be made: a refused one commits nothing. Returns the section's
// anchor, and whether it kept any of the note's (kept) and of the page's
// (keptPage).
func (wk *Wiki) AppendQuicknote(user Asker, slug, target, heading, suffix string) (anchor string, kept, keptPage bool, err error) {
	oldPath, err := wk.NotePath(user, slug)
	if err != nil {
		return "", false, false, err
	}
	heading, targetPath, pageText, err := wk.appendAsked(user, slug, oldPath, target, heading)
	if err != nil {
		return "", false, false, err
	}
	anchor = mdtext.SectionAnchor(heading)
	// The page, the note taken away, and the pages whose links to the note
	// point at the section now, the page's own among them: all asked at
	// once (writeFiles).
	into := wk.linksInto(user, map[string]string{slug: target})
	refs, errs := wk.referenceWrites(user, into, slug, target, heading, map[string]*string{targetPath: &pageText, oldPath: nil})
	files := []pagefiles.FileWrite{{Path: targetPath, Text: &pageText}, {Path: oldPath}}
	for _, f := range refs {
		if f.Path == targetPath {
			files[0].Text = f.Text
		} else {
			files = append(files, f)
		}
	}
	// Once the append may be made: what the page and the note held
	// uncommitted (another user's draft of the page too), then the other
	// users' drafts of the pages and task files whose links to the note it
	// re-points, and of nothing else.
	rewrite := wk.taskReferences(into, slug, target, heading)
	var written []string
	for _, f := range files {
		written = append(written, f.Path)
	}
	keep := wk.othersFirst(user, func() (err error) {
		if keptPage, err = wk.keepPending(targetPath, target); err == nil {
			kept, err = wk.keepPending(oldPath, slug)
		}
		return err
	}, wk.writtenBy(append(written, wk.taskFilesRewritten(rewrite)...)))
	written, failed, err := wk.writeFiles(user, fileWrites{files: files, first: keep})
	if err == nil && !slices.Contains(written, oldPath) {
		err = failed // the page or the note, which stop the rest
	}
	if err != nil {
		return "", kept, keptPage, err
	}
	tasks, taskErr := wk.RenamePageRefs(rewrite)
	linkErr := wk.linkErrors(user, append(errs, failed, taskErr))
	// The links elsewhere than beside the page, or that user doesn't
	// write, are re-pointed in Zonewiki's commits right after theirs
	// (repointedApart, commitRepointed).
	mine, theirs := wk.repointedApart(user, wk.placesOf(target), []string{targetPath, oldPath}, append(written, tasks...))
	if err := pagefiles.NotCommitted(wk.GitCommit(user.Name, commitwords.NoteAppended.Say(slug, target)+suffix, mine...)); err != nil {
		return anchor, kept, keptPage, err
	}
	return anchor, kept, keptPage, moreLinksLeft(linkErr, wk.commitRepointed(user, target, theirs))
}
