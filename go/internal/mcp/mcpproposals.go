// A guide no assistant writes (MayProposeGuide, go/internal/access: the
// wiki's, a space's): what its writer's assistant makes of it with write_page,
// edit_page or append_to_page is kept as a proposal, which is confirmed in
// the browser (ProposeGuideOp, in pages; Guides in docs/spec/mcp.md).

package mcp

import (
	"errors"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// guideProposalsURL: the address of the browser's page where the changes
// proposed to guides are confirmed, of the wiki at base.
func guideProposalsURL(base string) string { return base + "/guide-proposals" }

// checkGuidesToPropose: checkGuides for a tool that proposes a change of
// a guide where it can't write it (proposeGuide): refused only for
// who may do neither, and while a guide isn't confirmed.
func (tl *Tools) checkGuidesToPropose(args jsonobj.Obj, slug string, user asker.Asker) error {
	if tl.wk.Access.MayProposeGuide(user, slug) {
		return tl.guidesGiven(args, []string{slug}, user)
	}
	return tl.checkGuides(args, []string{slug}, user)
}

// newOrProposedSlug: newSlug, for write_page: a guide too, where
// user's assistant proposes it.
func (tl *Tools) newOrProposedSlug(raw string, user asker.Asker) (string, error) {
	slug, err := tl.pageName(raw, user)
	if err != nil || tl.wk.Access.MayProposeGuide(user, slug) {
		return slug, err
	}
	return tl.writableSlug(slug, user)
}

// existingOrProposed: existingPage of slug, for edit_page and
// append_to_page: a guide too where there is none yet and user's
// assistant proposes it, as a proposal of theirs may wait to be built on
// (ProposeGuideOp refuses it where none does).
func (tl *Tools) existingOrProposed(args jsonobj.Obj, user asker.Asker) (string, error) {
	raw, err := strArg(args, "slug", true)
	if err != nil {
		return "", err
	}
	if slug, err := tl.mcpPageSlug(raw, user); err == nil && slug == "" {
		if slug, err = tl.pageName(raw, user); err == nil && tl.wk.Access.MayProposeGuide(user, slug) {
			return slug, nil
		}
	}
	return tl.namedPage(raw, user)
}

// guideChange: the call args as a proposal keeps it: its summary and source
// as a commit's message has them, its connection and now.
func guideChange(args jsonobj.Obj) (pages.GuideChange, error) {
	c := pages.GuideChange{Via: history.TokenVia, At: time.Now()}
	if via, _ := jsonobj.As[string](args[ViaArg]); via != "" {
		c.Via = history.ClientName(via)
	}
	source, err := strArg(args, "source", false)
	if err != nil {
		return c, err
	}
	c.Source = history.OnOneLine(source, history.SourceMax)
	c.Summary, err = summaryArg(args)
	return c, err
}

// proposeGuide: what change makes of the guide slug, proposed
// (ProposeGuideOp), and the answer: that nothing is changed yet, where it
// is confirmed, and what became of a change proposed before. None of
// what a write's answer says (the page's address, its new id): it would
// read as one.
func (tl *Tools) proposeGuide(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker, slug string, whole bool, change func(old string) (string, error)) (string, error) {
	c, err := guideChange(args)
	if err != nil {
		return "", err
	}
	earlier, unchanged, err := tl.wk.Pages.ProposeGuideOp(ph, user, slug, c, whole, change)
	where := guideProposalsURL(base)
	if err != nil {
		return "", proposalRefused(err, earlier, where)
	}
	if unchanged {
		out := "Nothing is changed and nothing was proposed: " + slug + " already reads so."
		if earlier != pages.EarlierNone {
			out += " The change you proposed before no longer waits."
		}
		return out, nil
	}
	out := "NOTHING IS CHANGED YET. " + slug + " is " + tl.wk.Access.GuideWhose(slug, user) + ", which every assistant given it follows, so this is a proposal: " +
		"the page stays as it is until " + tl.wk.Access.GuideConfirmedBy(slug) + " confirms it in the browser. The user may: tell them to read and confirm it there:\n" + where
	switch earlier {
	case pages.EarlierKept:
		out += "\nIt was made from your change that already waited, and holds both: one proposal."
	case pages.EarlierReplaced:
		out += "\nIt replaces your change that already waited, which is gone."
	case pages.EarlierOutdated:
		out += "\nYour change that waited was dropped, as the page was changed since: this one is made from the page as it is now. Propose again what it still lacks."
	}
	return out, nil
}

// proposalRefused: err of ProposeGuideOp, a refusal with what the assistant
// can't see: that the text it was made from is its waiting proposal's, which
// read_page doesn't show; or where one that couldn't be read is dismissed.
func proposalRefused(err error, earlier pages.Earlier, where string) error {
	rf, refused := refusal.RefusalOf(err)
	var told *toolError
	switch {
	case !refused && !errors.As(err, &told):
		return err
	case earlier == pages.EarlierKept:
		return ToolErr(err.Error() + " This was asked of the text you proposed before, which still waits as it was to be confirmed in the browser (" +
			where + "), not of the page's. write_page with overwrite=true and no base_hash replaces it whole.")
	case refused && rf.Kind == refusal.RefusedConflict:
		return ToolErr(err.Error() + " There: " + where)
	}
	return err
}
