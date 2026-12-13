// Notes: quick notes with a timestamped name,
// kept in Notes module until moved into the wiki or appended to a
// page. The web routes and the MCP tools share these, so both make the same
// files and commits; suffix follows a commit's message (the MCP tools'
// summary and "(MCP)").

package content

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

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
// hyphen), with content, or just `# title`; returns its slug. It goes in
// the user's private folder: notes are your own; who has none (Zonewiki
// itself, a visitor) makes none. Two notes of one name in the same
// second: the second gets the next second's stamp; one made at its name
// between the look and the write (storage.ErrChanged: it isn't
// overwritten) too, once (a second time: refused as the name taken).
func (cn *Content) CreateQuicknote(user access.Asker, title string, content *string, suffix string) (string, error) {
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
	folder := cn.PrivateFolder(user)
	if folder == "" {
		return "", refusal.Refuse(msgNoPrivate)
	}
	folder += "/"
	text := "# " + title + "\n\n"
	if content != nil {
		text = store.TrimNewlines(*content) + "\n"
	}
	at := cn.Now()
	for tries := 1; ; tries++ {
		slug, path, err := cn.freeNoteName(user, folder, name, title, at)
		if err != nil {
			return "", err
		}
		if err := cn.CheckRoom(int64(len(text))); err != nil {
			return "", err
		}
		written, _, err := cn.landFiles(user, []fileLand{{path: path, text: &text}}, FileWrites{},
			store.Landing{User: user.Name, Message: commitwords.PageCreated.Say(slug) + suffix})
		if len(written) > 0 {
			cn.Added(int64(len(text)))
		}
		if retry, err := noteLanded(slug, err, tries); !retry {
			return slug, err
		}
	}
}

// noteLanded: what the landing of a note at slug on its tries'th try
// answered (err): a note made at its name meanwhile (storage.ErrChanged)
// is tried again on the first, at the next free second's name (retry),
// and refused as the name taken on the second (msgPageExists), nothing
// written: not the store's error.
func noteLanded(slug string, err error, tries int) (retry bool, _ error) {
	switch {
	case pagefiles.WrittenAnyway(err) || !errors.Is(err, storage.ErrChanged): // written all the same: never tried again
		return false, err
	case tries == 1:
		return true, nil
	}
	return false, refusal.RefuseAs(refusal.RefusedExists, msgPageExists, slug)
}

// freeNoteName: the first name of a note of name from at on, second by
// second, that no page has in folder (user's private one), and its file.
func (cn *Content) freeNoteName(user access.Asker, folder, name, title string, at time.Time) (slug, path string, err error) {
	for {
		slug = folder + at.Format("2006-01-02_15-04-05") + "_" + name
		if path = cn.SafePath(slug); path == "" {
			if err := cn.pathUnjudged(user, slug, slug); err != nil {
				return "", "", err
			}
			return "", "", refusal.Refuse(msgNoteNameInvalid, title)
		}
		// A note is a page in its user's folder, and made by who may write
		// there: not a viewer, nor an asker that wasn't given the folder.
		if !cn.CanWrite(user, slug) {
			if cn.LacksPrivate(user) {
				return "", "", refusal.Refuse(msgNoPrivate)
			}
			return "", "", cn.RefuseNotWritable(user, slug, msgNoteNotMade.With(title))
		}
		if there, err := cn.pageThere(context.Background(), slug); err != nil {
			return "", "", err
		} else if !there {
			return slug, path, nil
		}
		at = at.Add(time.Second)
	}
}

// NotePath: the file of a note user may change.
func (cn *Content) NotePath(user access.Asker, slug string) (string, error) {
	p, err := cn.WritablePage(user, slug)
	if err != nil {
		return "", refusal.RefuseAs(refusal.RefusedNotFound, msgNoNote, slug)
	}
	if !cn.IsQuicknote(slug) {
		return "", refusal.Refuse(msgNotNote, slug)
	}
	return p, nil
}

// MoveQuicknote moves a note into the wiki (Move to wiki): a rename
// to folder/name, links following, with its own commit message, what the
// note held uncommitted committed first (keepPending). Out of the personal
// space it is a move to another space, asked first as any is (yes, as for
// CheckRename). Returns the new slug, and whether it kept any.
func (cn *Content) MoveQuicknote(user access.Asker, slug, folder, name string, keepDate bool, suffix, yes string) (string, bool, error) {
	oldPath, err := cn.NotePath(user, slug)
	if err != nil {
		return "", false, err
	}
	date := ""
	if keepDate {
		date = NoteDate(slug)
	}
	newSlug := mdtext.PromotedSlug(folder, name, date)
	if err := cn.CheckQuicknoteMove(user, slug, newSlug, yes); err != nil {
		return "", false, err
	}
	kept := false
	keep := func() (err error) {
		kept, err = cn.KeepPending(oldPath, slug)
		return err
	}
	_, err = cn.movePage(user, oldPath, cn.SafePath(newSlug), slug, newSlug, commitwords.NotePromoted.Say(slug, newSlug)+suffix, keep)
	if _, ok := err.(*LinksLeft); err != nil && !ok {
		return "", kept, err
	}
	// Filed into a space: its links pointed there, as a save of the page
	// points them (a commit of its own; a page there changed meanwhile
	// keeps them as they are, the move made).
	if text, _ := cn.readPage(context.Background(), newSlug); text != "" {
		if _, to := cn.pointIntoSpace(newSlug, text); to != nil {
			if _, _, _, _, perr := cn.ChangePagePointsOp(user, newSlug, "Link into its space", suffix, func(old string) (string, error) { return old, nil }); perr != nil {
				oplog.Logf("note %s moved to %s, its links not pointed: %v", slug, newSlug, perr)
			}
		}
	}
	return newSlug, kept, err // moved, links left or not
}

// CheckQuicknoteMove: why the note slug, which user may change (the door
// asked: NotePath), can't move into the wiki as newSlug (mdtext.PromotedSlug
// of the dialog's folder and name; "" for no name), if not: no name, a name
// that is still a note's, any reason a rename gives (checkTarget, yes as
// for CheckRename). The page view puts Move to wiki's refusal and question
// again from it, of the name alone.
func (cn *Content) CheckQuicknoteMove(user access.Asker, slug, newSlug, yes string) error {
	switch {
	case newSlug == "":
		return refusal.Refuse(msgNotePageNameMissing)
	case cn.IsQuicknote(newSlug):
		return refusal.Refuse(msgNoteNameStillNote)
	}
	return cn.checkTarget(user, slug, newSlug, yes)
}

var headingTextRE = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*$`)

// appendAsked: the heading (cleaned), the file of the page target the note
// slug (its file oldPath) is to be appended to, and the page's text with the
// note appended, as AppendQuicknote asks; refused where it can't be: no
// page user may change of that name, the note itself, no heading, one the
// page has, or a text a guide's pull refuses (GuidePullRefused).
func (cn *Content) appendAsked(user access.Asker, slug, oldPath, target, heading string) (string, string, string, error) {
	if err := headingRefused(heading); err != nil {
		return "", "", "", err
	}
	// [ ] | would break the wikilinks that now point at the section.
	heading = strings.TrimSpace(mdtext.WikilinkBreakers.ReplaceAllString(heading, ""))
	targetPath, there := "", false
	if target != "" && cn.CanWrite(user, target) {
		targetPath = cn.SafePath(target)
	}
	if targetPath != "" {
		var err error
		if there, err = cn.pageThere(context.Background(), target); err != nil {
			return "", "", "", err
		}
	}
	switch {
	case !there:
		if target == "" {
			return "", "", "", refusal.Refuse(msgNoteTargetMissing)
		}
		return "", "", "", refusal.Refuse(msgNoteNoTarget, target)
	case target == slug:
		return "", "", "", refusal.Refuse(msgNoteTargetIsNote)
	case heading == "":
		return "", "", "", refusal.Refuse(msgNoteHeadingMissing)
	}
	pageText, err := cn.readPage(context.Background(), target)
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
	note, err := cn.readPage(context.Background(), slug)
	if err != nil {
		return "", "", "", err
	}
	section, tags := mdtext.NoteAsSection(note, heading)
	section = cn.listsKept(section, slug, target) // read where the page is, it shows the note's lists
	// The note's links, filed into a space, pointed there; the page's own
	// stay as its writer left them (a section starts a block of its own).
	section, _ = cn.pointIntoSpace(target, section)
	pageText = store.TrimNewlines(mdtext.AddFrontmatterTags(pageText, tags)) + "\n\n" + section
	if err := cn.GuidePullRefused(user, targetPath, pageText); err != nil {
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
func (cn *Content) CheckAppend(user access.Asker, slug, target, heading string) error {
	oldPath, err := cn.NotePath(user, slug)
	if err != nil {
		return err
	}
	_, _, _, err = cn.appendAsked(user, slug, oldPath, target, heading)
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
func (cn *Content) AppendQuicknote(user access.Asker, slug, target, heading, suffix string) (anchor string, kept, keptPage bool, err error) {
	oldPath, err := cn.NotePath(user, slug)
	if err != nil {
		return "", false, false, err
	}
	heading, targetPath, pageText, err := cn.appendAsked(user, slug, oldPath, target, heading)
	if err != nil {
		return "", false, false, err
	}
	anchor = mdtext.SectionAnchor(heading)
	// The page, the note taken away, and the pages whose links to the note
	// point at the section now, the page's own among them: all asked at
	// once (WriteFiles).
	into := cn.linksInto(user, map[string]string{slug: target})
	refs, errs := cn.referenceWrites(user, into, slug, target, heading, map[string]*string{targetPath: &pageText, oldPath: nil})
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
	rewrite := cn.taskReferences(into, slug, target, heading)
	var written []string
	for _, f := range files {
		written = append(written, f.Path)
	}
	keep := cn.othersFirst(user, func() (err error) {
		if keptPage, err = cn.KeepPending(targetPath, target); err == nil {
			kept, err = cn.KeepPending(oldPath, slug)
		}
		return err
	}, cn.writtenBy(append(written, cn.taskFilesRewritten(rewrite)...)))
	written, failed, err := cn.WriteFiles(user, FileWrites{Files: files, First: keep})
	if err == nil && !slices.Contains(written, oldPath) {
		err = failed // the page or the note, which stop the rest
	}
	if err != nil {
		return "", kept, keptPage, err
	}
	tasks, taskErr := cn.RenamePageRefs(rewrite)
	linkErr := cn.linkErrors(user, append(errs, failed, taskErr))
	// The links elsewhere than beside the page, or that user doesn't
	// write, are re-pointed in Zonewiki's commits right after theirs
	// (repointedApart, commitRepointed).
	mine, theirs := cn.repointedApart(user, cn.placesOf(target), []string{targetPath, oldPath}, append(written, tasks...))
	if _, err := cn.Land(store.Landing{User: user.Name, Message: commitwords.NoteAppended.Say(slug, target) + suffix, Paths: mine}); err != nil {
		return anchor, kept, keptPage, pagefiles.NotCommitted(err)
	}
	return anchor, kept, keptPage, moreLinksLeft(linkErr, cn.commitRepointed(user, target, theirs))
}
