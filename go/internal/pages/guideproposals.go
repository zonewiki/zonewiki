// Changes of a guide that an assistant proposed (ProposeGuideOp) and who
// writes the guide confirms or dismisses in the browser (ConfirmGuideOp,
// DismissGuideOp; Guides in docs/spec/users.md): each a file of its own in
// .zone/guide-proposals/, one a user and page. Nothing but ConfirmGuideOp
// writes a guide from one. Which guides, who proposes, who confirms and
// what they are called is the access code's (MayProposeGuide,
// ProposerKeepsGuide, CanWrite, GuideConfirmedBy), asked of the page.

package pages

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
)

// guideProposalMost: how many bytes the guide's text a proposal makes, and
// the one it is made from, may have: who confirms it is shown the whole change
// first, and an assistant chooses the text, which the diff
// (textmerge.DiffLines) has no cap for.
const guideProposalMost = 256 << 10

// guideProposalsWaiting: how many proposals of one user may wait, one a
// guide, so that no assistant fills the list they are confirmed from. Those
// nobody can confirm now don't count (proposalsCounted).
const guideProposalsWaiting = 20

// guideChangesKept: how many of the changes a proposal is made of are kept,
// the latest; of those before them their number (GuideProposal.Older), so
// that no assistant fills the page above the text.
const guideChangesKept = 50

// GuideChange: one change an assistant made to a proposal: the summary and
// the source it gave, each on one line ("" none), the connection it came
// through (history.TokenVia for an MCP token) and when.
// Open to the doors: mcp makes it of a call's arguments.
//
//zone:door
type GuideChange struct {
	Summary string    `json:"summary,omitempty"`
	Source  string    `json:"source,omitempty"`
	Via     string    `json:"via"`
	At      time.Time `json:"at"`
}

// GuideProposal: a change of a guide that waits for who writes it: its
// id, new at every write, so that a yes is to the text that was shown; whose
// assistant proposed it; the changes it is made of, oldest first, and how
// many older ones are no longer kept (guideChangesKept); the whole
// text it gives the page, and the one it was made from (New: there was no
// page).
type GuideProposal struct {
	ID      string        `json:"id"`
	Page    string        `json:"page"`
	Who     string        `json:"who"`
	Changes []GuideChange `json:"changes"`
	Older   int           `json:"older,omitempty"`
	Text    string        `json:"text"`
	Base    string        `json:"base"`
	New     bool          `json:"new,omitempty"`
}

// WaitingGuide: a proposal as who may confirm it is shown it: with the
// page's text as it is now ("" with no page), which the change is shown against, and why
// it can't be confirmed (a refusal, RefusedUnchanged where the page already
// reads so, RefusedTooLarge where the page is too large to show the change
// against), nil where it can: it is dismissed then.
// Open to the doors: the web shows it to who confirms it.
//
//zone:door
type WaitingGuide struct {
	GuideProposal
	Now     string
	Refused error
}

// UnreadGuideProposal: whose proposal for which page couldn't be read: it
// has no id, and is dismissed by these two (DismissGuideOp).
// Open to the doors, as WaitingGuide.
//
//zone:door
type UnreadGuideProposal struct{ Who, Page string }

// Earlier: what became of the change of theirs that waited as a user's
// assistant proposed another.
// Open to the doors, and its values: mcp says it in a tool's answer.
//
//zone:door
type Earlier int

const (
	// EarlierNone: none waited. Open to the doors, as Earlier.
	//
	//zone:door
	EarlierNone Earlier = iota
	// EarlierKept: the new one is made from its text and holds it. Open to the doors, as Earlier.
	//
	//zone:door
	EarlierKept
	// EarlierReplaced: the new one gives the whole text, and replaced it. Open to the doors, as Earlier.
	//
	//zone:door
	EarlierReplaced
	// EarlierOutdated: the page was changed since it was proposed, so it was
	// dropped and the new one is made from the page. Open to the doors, as
	// Earlier.
	//
	//zone:door
	EarlierOutdated
)

// guideProposalsDir: the folder of the proposals, one folder a user.
func (pg *Pages) guideProposalsDir() string { return pg.StatePath("guide-proposals") }

// guideProposalPath: the file of who's proposal for the page slug: in their
// folder by the page's name in lowercase, so one a user and page where file
// names don't tell case apart; an error for a name no user has, or a page
// that is no guide.
func (pg *Pages) guideProposalPath(who, slug string) (string, error) {
	clean, ok := pg.SafeSlug(slug)
	if !ok || !folderUser(who) || !pg.GuidePage(clean) {
		return "", fmt.Errorf("no change of %q by %q is kept: no guide, or no user's name", slug, who)
	}
	return filepath.Join(pg.guideProposalsDir(), who, filepath.FromSlash(strings.ToLower(clean)+proposalExt)), nil
}

// proposalExt: the end of a proposal's file, after its page's name.
const proposalExt = ".json"

// proposedPages: the pages who has a proposal for, by their files' names
// (lowercase), A–Z, none without a folder. An error where one of theirs
// can't be listed.
func (pg *Pages) proposedPages(who string) (slugs []string, err error) {
	top := filepath.Join(pg.guideProposalsDir(), who)
	err = filepath.WalkDir(top, func(file string, d fs.DirEntry, err error) error {
		if file == top && errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil || d.IsDir() {
			return err
		} else if file == top {
			return fmt.Errorf("%s is no folder", top)
		}
		rel, _ := filepath.Rel(top, file)
		if slug, ok := strings.CutSuffix(filepath.ToSlash(rel), proposalExt); ok {
			if _, err := pg.guideProposalPath(who, slug); err == nil {
				slugs = append(slugs, slug)
			}
		}
		return nil
	})
	return slugs, err
}

// guideProposal: who's proposal for the page slug, nil where none waits; an
// error where that couldn't be read, or what is there is none of theirs for
// that page: never taken for none.
func (pg *Pages) guideProposal(who, slug string) (*GuideProposal, error) {
	file, err := pg.guideProposalPath(who, slug)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var p GuideProposal
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if of, err := pg.guideProposalPath(p.Who, p.Page); err != nil || of != file || p.ID == "" || len(p.Changes) == 0 {
		return nil, fmt.Errorf("%s isn't whole, or is another's", file)
	}
	return &p, nil
}

// guideNow: the text of the page slug as it is now, and whether there is a
// page.
func (pg *Pages) guideNow(slug string) (text string, there bool, err error) {
	if text, there, err = pg.GuideText(slug); err != nil {
		return "", false, fmt.Errorf("the guide %s couldn't be read: %w", slug, err)
	}
	return text, there, nil
}

// ProposeGuideOp keeps, for user's assistant (access.MayProposeGuide), what
// change makes of the guide slug as a proposal, and writes nothing to
// the page. change is given the text of the proposal of theirs that waits,
// while the page is still what that was made from, so that several changes
// in a row are one proposal; else the page's. whole: change takes nothing
// from the text it is given, so what waited is replaced. The new proposal
// takes the other's place, with a new id. Where the text is the page's
// (unchanged), none waits any more. An error keeps what waited as it was,
// also where that couldn't be read, or is of another guide, whose name
// differs in case alone.
func (pg *Pages) ProposeGuideOp(ph shared.PagesHeld, user access.Asker, slug string, c GuideChange, whole bool, change func(old string) (string, error)) (earlier Earlier, unchanged bool, err error) {
	if err := pg.CheckHeld(ph, "ProposeGuideOp"); err != nil {
		return EarlierNone, false, err
	}
	if !pg.MayProposeGuide(user, slug) {
		return EarlierNone, false, refusal.RefuseSaid(refusal.RefusedReadOnly, pg.ReadOnlyWhy(user, slug))
	}
	waiting, err := pg.proposalBefore(user.Name, slug)
	if err != nil {
		return EarlierNone, false, err
	}
	now, there, err := pg.guideNow(slug)
	if err != nil {
		return EarlierNone, false, err
	}
	p := GuideProposal{ID: rand.Text(), Page: slug, Who: user.Name, Base: now, New: !there}
	old := now
	if earlier = waiting.before(p, whole); earlier == EarlierKept {
		old, p.Changes, p.Older = waiting.Text, waiting.Changes, waiting.Older
	}
	if !there && !whole && earlier != EarlierKept {
		return EarlierNone, false, refusal.RefuseAs(refusal.RefusedNotFound, access.MsgNoPage, slug)
	}
	if p.Text, err = change(old); err != nil {
		return earlier, false, err
	}
	if there && p.Text == now {
		if waiting != nil {
			err = pg.removeGuideProposal(user.Name, slug)
		}
		return earlier, true, err
	}
	p.Changes = append(p.Changes, c)
	if more := len(p.Changes) - guideChangesKept; more > 0 {
		p.Changes, p.Older = p.Changes[more:], p.Older+more
	}
	return earlier, false, pg.keepGuideProposal(p, waiting == nil)
}

// proposalBefore: who's proposal for the page slug that the next takes the
// place of, nil for none; refused where what is there can't be read, or is
// of another guide, whose name differs in case alone and which so has the
// same place (guideProposalPath): neither is ever written over.
func (pg *Pages) proposalBefore(who, slug string) (*GuideProposal, error) {
	p, err := pg.guideProposal(who, slug)
	switch {
	case err != nil:
		oplog.Logf("the change of %s proposed for %s couldn't be read: %v", slug, who, err)
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgGuideProposalUnread, slug, pg.GuideConfirmedBy(slug))
	case p != nil && p.Page != slug:
		return nil, refusal.RefuseAs(refusal.RefusedConflict, msgGuideProposalOther, p.Page, slug, pg.GuideConfirmedBy(p.Page))
	}
	return p, nil
}

// before: what becomes of p, a user's proposal that waits (nil: none), as
// next of theirs is made from the page as it is now (whole: from no text).
func (p *GuideProposal) before(next GuideProposal, whole bool) Earlier {
	switch {
	case p == nil:
		return EarlierNone
	case p.New != next.New || p.Base != next.Base:
		return EarlierOutdated
	case whole:
		return EarlierReplaced
	}
	return EarlierKept
}

// proposalsCounted: how many of the proposals of the user who, for the
// pages waiting (proposedPages), count as waiting (guideProposalsWaiting):
// those of a guide who still keeps (ProposerKeepsGuide), and those that
// can't be read; not one nobody can confirm now, of a closed space, say.
func (pg *Pages) proposalsCounted(who string, waiting []string) (n int) {
	for _, slug := range waiting {
		if p, err := pg.guideProposal(who, slug); err != nil || p != nil && pg.ProposerKeepsGuide(who, p.Page) {
			n++
		}
	}
	return n
}

// keepGuideProposal: p written in the place of its user's for the page;
// refused where who confirms it couldn't be shown all of it, or, one more
// than waited (more), where as many wait as may.
func (pg *Pages) keepGuideProposal(p GuideProposal, more bool) error {
	wait, err := pg.proposedPages(p.Who)
	if err != nil {
		return fmt.Errorf("the changes proposed to guides can't be listed: %w", err)
	}
	counted := 0
	if more && len(wait) >= guideProposalsWaiting {
		counted = pg.proposalsCounted(p.Who, wait)
	}
	switch {
	case len(p.Text) > guideProposalMost || len(p.Base) > guideProposalMost:
		return refusal.RefuseAs(refusal.RefusedTooLarge, msgGuideProposalTooLarge, p.Page, fmt.Sprintf("%d KB", guideProposalMost>>10))
	case !utf8.ValidString(p.Text) || !utf8.ValidString(p.Base): // JSON would keep another text
		return refusal.Refuse(msgGuideProposalNoText, p.Page)
	case counted >= guideProposalsWaiting:
		return refusal.RefuseAs(refusal.RefusedConflict, msgGuideProposalsFull, counted)
	}
	file, err := pg.guideProposalPath(p.Who, p.Page)
	if err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return fmt.Errorf("the proposed change couldn't be kept: %w", err)
	}
	if err := atomicfile.WriteOwnerOnly(file, string(b)); err != nil {
		return fmt.Errorf("the proposed change couldn't be kept: %w", err)
	}
	return nil
}

// removeGuideProposal: who's proposal for the page slug taken away.
func (pg *Pages) removeGuideProposal(who, slug string) error {
	file, err := pg.guideProposalPath(who, slug)
	if err != nil {
		return err
	}
	if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the proposed change couldn't be taken away: %w", err)
	}
	return nil
}

// WaitingGuides: the changes that wait for user: of the guides they write
// (CanWrite, so never what asks with a token), by whose assistant proposed
// them, A–Z, and those that couldn't be read; of any other guide they are
// told nothing. An error where they couldn't all be looked for, or a guide
// couldn't be read: never as if none waited.
func (pg *Pages) WaitingGuides(user access.Asker) (waiting []WaitingGuide, unread []UnreadGuideProposal, err error) {
	users, err := os.ReadDir(pg.guideProposalsDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil
	} else if err != nil {
		return nil, nil, fmt.Errorf("the changes proposed to guides can't be listed: %w", err)
	}
	for _, u := range users {
		if !folderUser(u.Name()) {
			continue // no user's: none is kept there (guideProposalPath)
		}
		slugs, err := pg.proposedPages(u.Name())
		if err != nil {
			return nil, nil, fmt.Errorf("the changes proposed to guides can't be listed: %w", err)
		}
		for _, slug := range slugs {
			if !pg.CanWrite(user, slug) {
				continue
			}
			p, err := pg.guideProposal(u.Name(), slug)
			if err != nil {
				oplog.Logf("a change proposed to a guide couldn't be read: %v", err)
				unread = append(unread, UnreadGuideProposal{u.Name(), slug})
				continue
			} else if p == nil {
				continue // taken away since it was listed
			}
			now, there, err := pg.guideNow(p.Page)
			if err != nil {
				return nil, nil, err
			}
			waiting = append(waiting, WaitingGuide{*p, now, pg.guideStands(*p, now, there)})
		}
	}
	return waiting, unread, nil
}

// WaitingGuideByID: the one of WaitingGuides of that id, a RefusedNotFound
// where none that could be read has it.
func (pg *Pages) WaitingGuideByID(user access.Asker, id string) (WaitingGuide, error) {
	waiting, _, err := pg.WaitingGuides(user)
	if err != nil {
		return WaitingGuide{}, err
	}
	for _, w := range waiting {
		if w.ID == id {
			return w, nil
		}
	}
	return WaitingGuide{}, refusal.RefuseAs(refusal.RefusedNotFound, msgGuideProposalGone)
}

// guideStands: nil where p can be confirmed while its page reads now (there:
// there is one), else the refusal: the page reads so already, asked first
// as a stop between ConfirmGuideOp's two writes leaves it so; the page is
// too large by now to show the change against it (RefusedTooLarge,
// guideProposalMost), asked before the rest, so that whoever shows it knows;
// the proposer doesn't write it any more; or the page isn't what it was
// made from.
func (pg *Pages) guideStands(p GuideProposal, now string, there bool) error {
	switch {
	case there && now == p.Text:
		return refusal.RefuseAs(refusal.RefusedUnchanged, msgGuideProposalThere, p.Page)
	case len(now) > guideProposalMost:
		return refusal.RefuseAs(refusal.RefusedTooLarge, msgGuideProposalPageLarge, p.Page, fmt.Sprintf("%d KB", guideProposalMost>>10))
	case !pg.ProposerKeepsGuide(p.Who, p.Page):
		return refusal.RefuseAs(refusal.RefusedConflict, msgGuideProposalNotTheirs, p.Who, p.Page)
	case there == p.New || now != p.Base:
		return refusal.RefuseAs(refusal.RefusedConflict, msgGuideProposalChanged, p.Page)
	}
	return nil
}

// GuideChangeTold: c, a change of the guide slug, as user is shown it: its
// summary and source without the names of places they don't see, as the
// history says a commit's. What the commit says is made of the proposal
// itself (saidInCommit).
func (pg *Pages) GuideChangeTold(user access.Asker, slug string, c GuideChange) GuideChange {
	c.Summary = pg.HideCommitNames(user, c.Summary, nil, slug+".md")
	c.Source = pg.HideSourceNames(user, c.Source, slug+".md")
	return c
}

// ConfirmGuideOp writes the proposal of that id to its page, as user, who
// writes that guide (WaitingGuides), and takes it away: one operation under
// the page lock, where everything is asked again. The page is compared with
// what the proposal was made from in the read the write rests on
// (ChangePageOp), so a change by hand between the two is never written
// over. already: the page read so before, nothing was written, and the
// proposal is gone. An error leaves the proposal; one that can't be taken
// away after the page was written is logged, and shown as what the page
// reads already. The commit is user's own and says whose assistant proposed
// it.
func (pg *Pages) ConfirmGuideOp(ph shared.PagesHeld, user access.Asker, id string) (slug string, already bool, err error) {
	if err := pg.CheckHeld(ph, "ConfirmGuideOp"); err != nil {
		return "", false, err
	}
	p, err := pg.WaitingGuideByID(user, id)
	if err != nil {
		return "", false, err
	}
	switch {
	case p.Refused != nil:
		err = p.Refused
	case p.New: // one made meanwhile is refused as there
		err = pg.CreatePageOp(ph, user, p.Page, p.Text, p.saidInCommit())
	default:
		_, _, _, err = pg.ChangePageOp(ph, user, p.Page, "Update", p.saidInCommit(), false, func(old string) (string, error) {
			return p.Text, pg.guideStands(p.GuideProposal, old, true)
		})
	}
	if rf, ok := refusal.RefusalOf(err); ok && rf.Kind == refusal.RefusedUnchanged {
		return p.Page, true, pg.removeGuideProposal(p.Who, p.Page)
	} else if err != nil {
		return p.Page, false, err
	}
	if err := pg.removeGuideProposal(p.Who, p.Page); err != nil {
		oplog.Logf("the change of %s is confirmed: %v", p.Page, err)
	}
	return p.Page, false, nil
}

// saidInCommit: what the commit of p says after its page: whose assistant
// proposed it, and the summaries it gave, as long as one may be.
func (p GuideProposal) saidInCommit() commitwords.Subject {
	var said []string
	for _, c := range p.Changes {
		if c.Summary != "" {
			said = append(said, c.Summary)
		}
	}
	if len(said) == 0 {
		return commitwords.AsProposed.Say(p.Who)
	}
	return commitwords.AsProposedText.Say(p.Who, history.OnOneLine(tasksyntax.CutRunes(strings.Join(said, "; "), history.SourceMax-1, "…"), history.SourceMax))
}

// DismissGuideOp takes away who's proposal for the page slug, as user, who
// writes that guide (CanWrite): the one of that id, or with no id one
// that can't be read (UnreadGuideProposal). Refused where another waits
// there by now, or none.
func (pg *Pages) DismissGuideOp(ph shared.PagesHeld, user access.Asker, who, slug, id string) error {
	if err := pg.CheckHeld(ph, "DismissGuideOp"); err != nil {
		return err
	}
	gone := refusal.RefuseAs(refusal.RefusedNotFound, msgGuideProposalGone)
	if _, err := pg.guideProposalPath(who, slug); err != nil || !pg.CanWrite(user, slug) {
		return gone
	}
	p, unread := pg.guideProposal(who, slug)
	if unread == nil && (p == nil || p.ID != id) || unread != nil && id != "" {
		return gone
	}
	return pg.removeGuideProposal(who, slug)
}
