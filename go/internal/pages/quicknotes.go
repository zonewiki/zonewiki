// Notes: quick notes with a timestamped name,
// kept in Notes module until moved into the wiki or appended to a
// page. The web routes and the MCP tools share these, so both make the same
// files and commits; suffix follows a commit's message (the MCP tools'
// summary and "(MCP)").

package pages

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/embeds"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// NoteDate: the day a note was created (YYYY-MM-DD), its slug read as
// the wiki's layout files notes (place.QuicknoteRE).
func (pg *Pages) NoteDate(slug string) string { return noteDate(place.QuicknoteRE(), slug) }

// noteDate: the day in a note's slug as re reads it (its first group the
// note's timestamp); "" for a slug no note's.
func noteDate(re *regexp.Regexp, slug string) string {
	m := re.FindStringSubmatch(slug)
	if m == nil {
		return ""
	}
	return mdtext.RunePrefix(m[1], 10)
}

// AppendHeading: the section heading a note gets on the page it is
// appended to: its title and its day (Pages.NoteDate).
func (pg *Pages) AppendHeading(slug, title string) string {
	return title + " (" + pg.NoteDate(slug) + ")"
}

// CreateQuicknote makes a note named after title (a / in it is a
// hyphen), with content, or just `# title`; returns its slug. It goes in
// the user's private folder: notes are your own; who has none (Zonewiki
// itself, a visitor) makes none. Two notes of one name in the same
// second: the second gets the next second's stamp; one made at its name
// between the look and the write (storage.ErrChanged: it isn't
// overwritten) too, once (a second time: refused as the name taken).
func (pg *Pages) CreateQuicknote(ph shared.PagesHeld, user access.Asker, title string, content *string, suffix commitwords.Subject) (string, error) {
	if err := pg.CheckHeld(ph, "CreateQuicknote"); err != nil {
		return "", err
	}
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
	folder := pg.PrivateFolder(user)
	if folder == "" {
		return "", refusal.Refuse(msgNoPrivate)
	}
	folder += "/"
	text := "# " + title + "\n\n"
	if content != nil {
		text = store.TrimNewlines(*content) + "\n"
	}
	at := pg.Now()
	for tries := 1; ; tries++ {
		slug, path, err := pg.freeNoteName(user, folder, name, title, at)
		if err != nil {
			return "", err
		}
		if err := pg.CheckRoom(int64(len(text))); err != nil {
			return "", err
		}
		written, _, err := pg.LandFiles(ph, []shared.FileLand{{Path: path, Text: &text}}, shared.FileWrites{},
			store.Landing{User: user.Name, Message: commitwords.PageCreated.Say(slug) + suffix})
		if len(written) > 0 {
			pg.Added(int64(len(text)))
		}
		if retry, err := noteLanded(slug, err, tries); !retry {
			return slug, err
		}
	}
}

// noteLanded: what the landing of a note at slug on its tries'th try
// answered (err): a note made at its name meanwhile (storage.ErrChanged)
// is tried again on the first, at the next free second's name (retry),
// and refused as the name taken on the second (MsgPageExists), nothing
// written: not the store's error. One placed and then changed or taken away
// by hand before its commit is never tried again: said to be checked
// (heldByHand).
func noteLanded(slug string, err error, tries int) (retry bool, _ error) {
	switch {
	case pagefiles.WrittenAnyway(err) || !errors.Is(err, storage.ErrChanged): // written all the same: never tried again
		return false, err
	case heldByHand(err) != nil:
		return false, heldByHand(err)
	case tries == 1:
		return true, nil
	}
	return false, refusal.RefuseAs(refusal.RefusedExists, msgPageExists, slug)
}

// freeNoteName: the first name of a note of name from at on, second by
// second, that no page has in folder (user's private one), and its file.
func (pg *Pages) freeNoteName(user access.Asker, folder, name, title string, at time.Time) (slug, path string, err error) {
	for {
		slug = folder + at.Format("2006-01-02_15-04-05") + "_" + name
		// A note is a page in its user's folder, and made by who may write
		// there: not a viewer, nor an asker that wasn't given the folder.
		// Asked before the store is of the name (design 6e-probe).
		if !pg.CanWrite(user, slug) {
			if pg.LacksPrivate(user) {
				return "", "", pg.PrivateRefused(user)
			}
			return "", "", pg.RefuseNotWritable(user, slug, msgNoteNotMade.With(title))
		}
		if path = pg.PagePathKey(slug); path == "" {
			if err := pg.pathUnjudged(user, slug, slug); err != nil {
				return "", "", err
			}
			return "", "", refusal.Refuse(msgNoteNameInvalid, title)
		}
		if there, err := pg.PageInStore(context.Background(), slug); err != nil {
			return "", "", err
		} else if !there {
			return slug, path, nil
		}
		at = at.Add(time.Second)
	}
}

// NotePath: the file of a note user may change.
func (pg *Pages) NotePath(user access.Asker, slug string) (string, error) {
	p, err := pg.WritablePage(user, slug)
	if err != nil {
		return "", refusal.RefuseAs(refusal.RefusedNotFound, msgNoNote, slug)
	}
	if !pg.IsQuicknote(slug) {
		return "", refusal.Refuse(msgNotNote, slug)
	}
	return p, nil
}

// NoteFolder: where Move to wiki puts a note of user's with no folder
// named: the main space's, and while nobody is in that (NobodyInMain),
// their private folder. Somebody in the main space since then makes it a
// move to another space, which is asked.
func (pg *Pages) NoteFolder(user access.Asker) string {
	if folder := pg.PrivateFolder(user); folder != "" && pg.Settings().NobodyInMain() {
		return folder
	}
	return place.MainFolder()
}

// MoveQuicknote moves a note into the wiki (Move to wiki): a rename
// to folder/name (no folder: NoteFolder's), links following, with its own commit message, what the
// note held uncommitted committed first (keepPending). Out of the personal
// space it is a move to another space, asked first as any is (yes, as for
// CheckRename). Into another store it lands as a page's move does, in
// the page-move words (movedAcross: the note's name in its own store's
// commit alone); within one, in one commit, NotePromoted. Returns the new
// slug, and whether it kept any.
func (pg *Pages) MoveQuicknote(ph shared.PagesHeld, user access.Asker, slug, folder, name string, keepDate bool, suffix commitwords.Subject, yes string) (string, bool, error) {
	if err := pg.CheckHeld(ph, "MoveQuicknote"); err != nil {
		return "", false, err
	}
	slug, folder = entryName(slug), entryName(folder)
	oldPath, err := pg.NotePath(user, slug)
	if err != nil {
		return "", false, err
	}
	date := ""
	if keepDate {
		date = pg.NoteDate(slug)
	}
	newSlug := place.PromotedSlug(folder, name, date, pg.NoteFolder(user))
	if err := pg.CheckQuicknoteMove(user, slug, newSlug, yes); err != nil {
		return "", false, err
	}
	kept := false
	keep := func() (err error) {
		kept, err = pg.KeepPending(ph, oldPath, slug)
		return err
	}
	across := pg.movedAcross(false, slug, newSlug)
	_, err = pg.MovePage(ph, user, oldPath, pg.PagePathKey(newSlug), slug, newSlug, commitwords.NotePromoted.Say(slug, newSlug)+suffix, keep, across, yes)
	if _, ok := err.(*LinksLeft); err != nil && !ok {
		return "", kept, err
	}
	return newSlug, kept, err // moved, links left or not
}

// CheckQuicknoteMove: why the note slug, which user may change (the door
// asked: NotePath), can't move into the wiki as newSlug (place.PromotedSlug
// of the dialog's folder and name; "" for no name), if not: no name, a name
// that is still a note's, any reason a rename gives (CheckTarget, yes as
// for CheckRename). The page view puts Move to wiki's refusal and question
// again from it, of the name alone. A name the gate doesn't keep for user
// (NameFor) gets CheckTarget's refusal before it is asked whether it is a
// note's: whose home a note's name is in would tell a user that is there
// from one that isn't.
func (pg *Pages) CheckQuicknoteMove(user access.Asker, slug, newSlug, yes string) error {
	switch {
	case newSlug == "":
		return refusal.Refuse(msgNotePageNameMissing)
	case pg.NameFor(user, newSlug) != access.NameKept:
		return pg.CheckTarget(user, slug, newSlug, yes)
	case pg.IsQuicknote(newSlug):
		return refusal.Refuse(msgNoteNameStillNote)
	}
	return pg.CheckTarget(user, slug, newSlug, yes)
}

var headingTextRE = regexp.MustCompile(`(?m)^#{1,6}[ \t]+(.+?)[ \t]*#*[ \t]*$`)

// appendPlan: what a note's append writes (AppendAsked): the heading
// (cleaned), the file of the page appended to (path), its text with the
// note appended, and the stamps the page and the note were read at,
// which the append's landing expects.
type appendPlan struct {
	heading, path, text string
	at, noteAt          storage.Stamp
	uploads             UploadPlan // the copies of the uploads the section shows (PlanUploads)
}

// appendAsked: what appending the note slug (its file oldPath) to the
// page target writes (appendPlan), as AppendQuicknote asks; refused
// where it can't be: no page user may change of that name, the note
// itself, no heading, or one the page has. Into another place it is the note's move there
// (appendUploads; asked first, yes as for CheckRename, the question
// naming the copies and the links the section writes plain, of the very
// text written), the uploads the section shows copied as Move to wiki's
// are (TakenText).
func (pg *Pages) appendAsked(user access.Asker, slug, oldPath, target, heading, yes string) (appendPlan, error) {
	if err := headingRefused(heading); err != nil {
		return appendPlan{}, err
	}
	// [ ] | would break the wikilinks that now point at the section.
	heading = strings.TrimSpace(mdtext.WikilinkBreakers.ReplaceAllString(heading, ""))
	targetPath, there := "", false
	if target != "" && pg.CanWrite(user, target) {
		targetPath = pg.PagePathKey(target)
	}
	if targetPath != "" {
		var err error
		if there, err = pg.PageInStore(context.Background(), target); err != nil {
			return appendPlan{}, err
		}
	}
	switch {
	case !there:
		if target == "" {
			return appendPlan{}, refusal.Refuse(msgNoteTargetMissing)
		}
		return appendPlan{}, pg.unreadOr(user, target, refusal.Refuse(msgNoteNoTarget, target))
	case target == slug:
		return appendPlan{}, refusal.Refuse(msgNoteTargetIsNote)
	case heading == "":
		return appendPlan{}, refusal.Refuse(msgNoteHeadingMissing)
	}
	pageText, at, err := pg.PageStore().Read(context.Background(), target)
	if err != nil {
		return appendPlan{}, err
	}
	if hasSection(pageText, heading) {
		return appendPlan{}, refusal.Refuse(msgNoteSectionExists, target, heading)
	}
	pageText, noteAt, uploads, err := pg.appendTextAsked(user, slug, target, heading, pageText, yes)
	if err != nil {
		return appendPlan{}, err
	}
	return appendPlan{heading: heading, path: targetPath, text: pageText, at: at, noteAt: noteAt, uploads: uploads}, nil
}

// appendTextAsked: the text of the page target, pageText so far, with
// appendSection of the uploads appendUploads plans at its end and the note's
// tags, once yes is the digest of the move's question of it as it is
// written (shared.MoveQuestion: who sees it, the copies, the links it
// writes plain, the share links that show the page; within one place those
// last two alone), else that question, nothing
// written: a link put into the note since asks again. With the plan.
func (pg *Pages) appendTextAsked(user access.Asker, slug, target, heading, pageText, yes string) (text string, noteAt storage.Stamp, uploads UploadPlan, err error) {
	if uploads, err = pg.appendUploads(slug, target); err != nil {
		return "", noteAt, uploads, err
	}
	section, plain, tags, noteAt, err := pg.appendSection(user, slug, target, heading, uploads)
	if err != nil {
		return "", noteAt, uploads, err
	}
	text = store.TrimNewlines(mdtext.AddFrontmatterTags(pageText, tags)) + "\n\n" + section
	ask, err := pg.moveQuestion(user, map[string]string{slug: target}, [2]string{}, uploads.copied(), map[string][]string{slug: plain},
		func(string) (string, error) { return text, nil })
	if err == nil {
		err = pg.LeavesAsked(ask, yes)
	}
	return text, noteAt, uploads, err
}

// appendSection: the note slug as the section heading of the page
// target, the links it writes plain (noteLinksFiled), its tags and the
// note's version read; its lists, links and links to uploads (into
// another place, at uploads' copies, as Move to wiki's; within one, as
// written) read where the page is.
func (pg *Pages) appendSection(user access.Asker, slug, target, heading string, uploads UploadPlan) (section string, plain, tags []string, noteAt storage.Stamp, err error) {
	note, noteAt, err := pg.PageStore().Read(context.Background(), slug)
	if err != nil {
		return "", nil, nil, noteAt, err
	}
	section, tags = mdtext.NoteAsSection(note, heading)
	section = pg.Kinds.Rewrite(section, embeds.Move{Slug: slug, NewSlug: target}) // read where the page is, it shows the note's lists
	// The note's links, filed into a space, pointed there (noteLinksFiled);
	// the page's own stay as its writer left them (a section starts a block
	// of its own).
	section, plain = pg.noteLinksFiled(user, slug, target, section)
	if from, to := pg.PlaceOf(slug), pg.PlaceOf(target); from != to {
		section, err = TakenText(uploads, slug, target, from, to, pg.SettingsUnder(user).WithinIn(to, uploadsPlace(from)), section)
	}
	return section, plain, tags, noteAt, err
}

// appendUploads: the note slug's append to the page target as the note's
// move there, refused as CheckTarget refuses a move of it (the checks of
// a target's name left to appendAsked, the page being there): the copies
// of the uploads it shows can't be planned (uploadsRefused), or a store
// without history at either end (historyAcrossRefused). The plan of those
// copies, which the move's question names (appendAsked asks it, with the
// links the section writes plain, as checkReaders asks a move's).
func (pg *Pages) appendUploads(slug, target string) (UploadPlan, error) {
	plan, err := pg.PlanUploads(map[string]string{slug: target})
	if err != nil {
		return UploadPlan{}, err
	}
	return plan, pg.historyAcrossRefused(slug, target)
}

// hasSection: whether text has a heading outside code whose anchor is
// heading's (a heading's own code counts), so a section of that name
// would take the anchor of one already there.
func hasSection(text, heading string) bool {
	anchor := mdtext.SectionAnchor(heading)
	masked, stash := mdtext.MaskCode(text)
	for _, m := range headingTextRE.FindAllStringSubmatch(masked, -1) {
		if mdtext.SectionAnchor(mdtext.UnmaskCode(m[1], stash)) == anchor {
			return true
		}
	}
	return false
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
// written. Into another place, the question it asks first (an AskError,
// yes as for CheckRename). Append to page's dialog says its refusal and
// its question again from it, of the page and heading alone.
func (pg *Pages) CheckAppend(user access.Asker, slug, target, heading, yes string) error {
	slug, target = entryName(slug), entryName(target)
	oldPath, err := pg.NotePath(user, slug)
	if err != nil {
		return err
	}
	_, err = pg.appendAsked(user, slug, oldPath, target, heading, yes)
	return err
}

// entryName: the name of a page, a note or a folder an operation is
// given, cleaned (path.Clean; "" kept, as no name): the append
// (AppendQuicknote, CheckAppend), a rename and a move (CheckRename,
// RenamePageOp, CheckFolderMove, checkFolderPages, MoveFolderOp,
// MoveQuicknote) clean theirs where they enter, so every
// check, comparison, read, link re-pointed and commit message uses the one
// name ("./<note>" is the note; a name through ".." writes no ".." nor the
// words on the way into another place's links), whatever the door did.
func entryName(name string) string {
	if name == "" {
		return ""
	}
	return path.Clean(name)
}
