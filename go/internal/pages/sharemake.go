// Making and revoking share links, and the dialog and the space's Manage…
// that list them: who may, what a link can show, and which are told to whom. The links themselves are
// access's (sharelinks.go), what one shows openshare.go's.

package pages

import (
	"cmp"
	"context"
	"errors"
	"path"
	"slices"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// ShareLinksPerHour: how many share links a user makes in an hour, revoked
// ones too.
// Open to the doors: the refusal says the number.
//
//zone:door
const ShareLinksPerHour = 10

// ErrShareLinksPerHour: the user made that many in the last hour.
// Open to the doors: answered with a status of its own.
//
//zone:door
var ErrShareLinksPerHour = errors.New("too many share links made in the last hour")

// ShareTarget: what a share link shows: the page Slug, or, a Folder, the
// pages in the folder Slug.
// Open to the doors: a door reads it from its form or page.
//
//zone:door
type ShareTarget struct {
	Slug   string
	Folder bool
}

// ShareRow: a share link as the dialog and a space's Manage… list it. ID: for
// its revoking. Folder: the shared folder ("main/plans/"), "" for a page's
// link. Page: the page of one, in Manage… alone; neither for who may not be
// told what the link shows.
// Open to the doors: the Spaces page lists them.
//
//zone:door
type ShareRow struct {
	ID, Page, Folder, Until, By string
	Revocable                   bool // the asker may revoke it
	// Asleep: why it opens nothing just now, in Manage… and, of a page that
	// isn't for sharing, in its dialog: "moving", "shut" (its maker's right is
	// lost, which isn't written yet, or the clock is set back), or shareAsleep's;
	// "" where it opens, and for who may not be told what it shows.
	Asleep string
}

// ShareOffer: Share link… of a page or a folder, for one asker. Space: its
// space's name, as the routes that make and revoke say it. Named: a folder's
// name ("main/plans/"), "" for a page. May: the asker may make one. Links:
// those that show it, oldest first.
// Open to the doors: the dialog draws it.
//
//zone:door
type ShareOffer struct {
	Target       ShareTarget
	Space, Named string
	May          bool
	Links        []ShareRow
}

// sharePlaceOf: the place t is in, whose links would show it.
func (pg *Pages) sharePlaceOf(t ShareTarget) place.Place {
	if t.Folder {
		return pg.PlaceIn(t.Slug)
	}
	return pg.PlaceOf(t.Slug)
}

// shareTold: user may be told of t and its share links: they have an
// account, are in its space and see it. Of a folder a page in it is asked, by
// a name that is no guide's.
func (pg *Pages) shareTold(user access.Asker, t ShareTarget) bool {
	slug := t.Slug
	if t.Folder {
		slug += "/index"
	}
	clean, ok := pg.SafeSlug(slug)
	return ok && clean == slug && pg.ToldOfShares(user, slug) && pg.CanSee(user, slug)
}

// shareWrites: user writes t, as its link's maker has to.
func (pg *Pages) shareWrites(user access.Asker, t ShareTarget) bool {
	if t.Folder {
		return pg.MayMakePageIn(user, t.Slug)
	}
	return pg.CanWrite(user, t.Slug)
}

// mayRevokeShare: user may revoke l as a link of the space: they made it or
// own the space, in it, or are an admin, who needn't be. It locks nothing.
func (pg *Pages) mayRevokeShare(user access.Asker, space string, l access.ShareLink) bool {
	t := ShareTarget{l.Target, l.Folder}
	at := pg.sharePlaceOf(t)
	if space == "" || at.LimitName() != space {
		return false
	}
	return pg.managesShares(user, at) || pg.UnderBoth(user, func(u access.Asker) bool { return l.By == u.Name && pg.shareTold(u, t) })
}

// managesShares: user ends any share link into the space at, whoever made
// it, and is listed them all: they own it, in it, or are an admin, who
// needn't be, where what they ask by reaches it (AdminAt).
func (pg *Pages) managesShares(user access.Asker, at place.Place) bool {
	return pg.AdminAt(user, at) || pg.UnderBoth(user, func(u access.Asker) bool { return pg.Sees(at, u) && pg.OwnedBy(at, u) })
}

// ShareOfferTo: Share link… as user is offered it on t: nil where share links
// are off, where user may not be told of them (a visitor, an admin outside),
// and where they may neither make one nor see one. Of a page that isn't for
// sharing, which no link shows, whoever made links to it is given those, each
// Asleep, to revoke. An error: which links show it can't be told.
func (pg *Pages) ShareOfferTo(user access.Asker, t ShareTarget) (offer *ShareOffer, err error) {
	if !pg.Cfg.ShareLinks {
		return nil, nil
	}
	pg.UnderOneSet(user, func(s *people.Settings) {
		offer, err = nil, nil
		at, ok := pg.SharePlace(t.Slug, t.Folder)
		if !ok || !pg.shareTold(user, t) {
			return
		}
		shows := t.Folder || pg.shareShows(at, t.Slug)
		var links []access.ShareLink
		if links, err = pg.sharesOfTarget(s, t, user.Name, shows); err != nil {
			return
		}
		o := &ShareOffer{Target: t, Space: at.LimitName(), May: pg.shareWrites(user, t) && shows}
		if t.Folder {
			o.Named = t.Slug + "/"
		}
		for _, l := range links {
			row := ShareRow{ID: l.ID, Until: pg.ShareDay(l.Until), By: l.By, Revocable: pg.mayRevokeShare(user, o.Space, l)}
			if l.Folder {
				row.Folder = shared.ShareTargetNamed(l)
			}
			if !shows {
				row.Asleep = "noshare"
			}
			o.Links = append(o.Links, row)
		}
		if o.May || len(o.Links) > 0 {
			offer = o
		}
	})
	return offer, err
}

// sharesOfTarget: the open links that show t: a page's sharesShowing; a
// folder's own and those of the folders above it, whatever is in it now. Of a
// page that isn't for sharing (not shows) those to it alone that by made,
// which would show it otherwise.
func (pg *Pages) sharesOfTarget(s *people.Settings, t ShareTarget, by string, shows bool) ([]access.ShareLink, error) {
	if !t.Folder {
		if links, err := pg.sharesShowing(t.Slug); err != nil || shows {
			return links, err
		}
	}
	links, err := pg.OpenShares(s)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(links, func(l access.ShareLink) bool {
		if !t.Folder {
			return l.Folder || l.Target != t.Slug || l.By != by
		}
		return !l.Folder || !shareNames(l.Target, true, t.Slug+"/index")
	}), nil
}

// SpaceShares: for Manage… of the spaces named, the share links into each, by
// its name, oldest first: those that open nothing just now too. Each page or
// folder is looked at once, however many links lead to it. nil where share links are off; no space that user doesn't
// manage (managesShares). What a link shows, and why it opens nothing, is left
// out for who may not be told of it, an admin outside. An error: which links
// there are can't be told; none for who manages none of them.
func (pg *Pages) SpaceShares(ctx context.Context, user access.Asker, spaces []string) (rows map[string][]ShareRow, err error) {
	if !pg.Cfg.ShareLinks {
		return nil, nil
	}
	pg.UnderOneSet(user, func(s *people.Settings) {
		rows, err = nil, nil
		managed := slices.DeleteFunc(slices.Clone(spaces), func(name string) bool {
			at := place.Everyone()
			if name != at.LimitName() {
				at = access.SpacePlace(name)
			}
			return !pg.managesShares(user, at)
		})
		if len(managed) == 0 {
			return
		}
		links, opens, unread := pg.SharesToList(s)
		if unread != nil {
			err = unread
			return
		}
		rows = map[string][]ShareRow{}
		looked := map[ShareTarget]string{}
		asleep := func(l access.ShareLink, t ShareTarget) string {
			switch why, known := looked[t]; {
			case l.Moving:
				return "moving"
			case !opens(l):
				return "shut"
			case known:
				return why
			}
			looked[t] = pg.shareAsleep(ctx, l)
			return looked[t]
		}
		for _, l := range links {
			t := ShareTarget{l.Target, l.Folder}
			name := pg.sharePlaceOf(t).LimitName()
			if !slices.Contains(managed, name) {
				continue
			}
			row := ShareRow{ID: l.ID, Until: pg.ShareDay(l.Until), By: l.By, Revocable: pg.mayRevokeShare(user, name, l)}
			if pg.shareTold(user, t) {
				row.Asleep = asleep(l, t)
				if l.Folder {
					row.Folder = shared.ShareTargetNamed(l)
				} else {
					row.Page = shared.ShareTargetNamed(l)
				}
			}
			rows[name] = append(rows[name], row)
		}
	})
	return rows, err
}

// shareAsleep: why the page or folder of the link l, whose address opens,
// shows nothing just now: "noshare" (its page is tagged or set so), "gone" (its
// page isn't there), "none" (no page of its folder shows: gone, hidden or a
// guide), "unread" (that can't be told); else "".
func (pg *Pages) shareAsleep(ctx context.Context, l access.ShareLink) string {
	if l.Folder {
		shows, unread := pg.shareShowsAny(ctx, l)
		switch {
		case shows:
			return ""
		case unread != nil:
			return "unread"
		}
		return "none"
	}
	shows, unread := pg.shareShowsText(ctx, pg.PlaceOf(l.Target), l.Target)
	there, err := storage.Exists(ctx, pg.PageStore(), l.Target)
	switch {
	case err != nil || unread != nil:
		return "unread"
	case !there:
		return "gone"
	case !shows:
		return "noshare"
	}
	return ""
}

// shareShowsAny: a page of the folder of the link l shows, looked at as for a
// stranger, to the first that does; where none does, why one may that couldn't
// be read, or the folder couldn't (unread).
func (pg *Pages) shareShowsAny(ctx context.Context, l access.ShareLink) (shows bool, unread error) {
	if err := pg.shareUnread(ctx, l); err != nil {
		return false, err
	}
	slugs, unread, err := pg.shareListed(ctx, l)
	if err != nil {
		return false, err
	}
	for _, slug := range slugs {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		shows, err := pg.shareShowsText(ctx, pg.PlaceIn(l.Target), slug)
		if shows {
			return true, nil
		}
		unread = cmp.Or(unread, err)
	}
	return false, unread
}

// shareShowsText: shareShowsTold, and the page's text can be read, which that
// needn't try. One that isn't there doesn't show.
func (pg *Pages) shareShowsText(ctx context.Context, at place.Place, slug string) (shows bool, unread error) {
	if shows, unread = pg.shareShowsTold(at, slug); !shows {
		return false, unread
	}
	_, _, err := pg.PageStore().Read(ctx, slug)
	if errors.Is(err, storage.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// shareRefused: why no link can show t, which its asker sees; nil where one
// can: the page is there and for sharing, the folder has such a page. What
// couldn't be read is an error of its own.
func (pg *Pages) shareRefused(ctx context.Context, t ShareTarget) error {
	at, ok := pg.SharePlace(t.Slug, t.Folder)
	if !ok {
		if own, is := pg.sharePlaceOf(t).Folder(); t.Folder && is && own == t.Slug {
			return refusal.Refuse(msgShareWholeSpace)
		}
		if !t.Folder && pg.GuidePage(t.Slug) {
			return refusal.Refuse(msgShareGuide)
		}
		return refusal.Refuse(msgShareNotThere)
	}
	if t.Folder {
		reached, err := pg.shareReach(ctx, "", access.ShareLink{Target: t.Slug, Folder: true}, at, "")
		if err == nil && len(reached.all()) == 0 {
			err = refusal.Refuse(msgShareNoPage, t.Slug+"/")
		}
		return err
	}
	there, err := storage.Exists(ctx, pg.PageStore(), t.Slug)
	if err != nil {
		return err
	}
	if !there {
		return refusal.ErrNotFound
	}
	shows, unread := pg.shareShowsTold(at, t.Slug)
	if !shows && unread == nil {
		return refusal.Refuse(msgShareHidden)
	}
	return unread
}

// shareNotWritten: why user, who doesn't write t, makes no link to it, in the
// words of any write refused there (WriteRefused); not found for who may not
// be told of t, or no longer.
func (pg *Pages) shareNotWritten(user access.Asker, t ShareTarget) error {
	if !pg.shareTold(user, t) {
		return refusal.ErrNotFound
	}
	return refusal.RefuseSaid(refusal.RefusedReadOnly, pg.WriteRefused(user, pg.PlaceIn(shareFolderOf(t))))
}

// shareFolderOf: the folder t is, or its page is in: whose place says whether
// its pages are written, a guide apart.
func shareFolderOf(t ShareTarget) string {
	if t.Folder {
		return t.Slug
	}
	return path.Dir(t.Slug)
}

// MakeShareOp makes a share link to t, in the space named, for days, and
// gives the token of its address, which is kept nowhere: to show once, never
// to log. made: its ID and the day it ends. Not found, whatever is there: for who may
// not be told of t, and for a space that isn't t's. Who doesn't write there is
// told why as at any write (shareNotWritten); a guide is refused as one to
// whoever does (shareRefused). Whether user writes t is asked again as the
// link is written (MakeShare); the page lock ph keeps t where it is until then.
func (pg *Pages) MakeShareOp(ctx context.Context, ph shared.PagesHeld, user access.Asker, space string, t ShareTarget, days int) (token string, made ShareRow, err error) {
	if err := pg.CheckHeld(ph, "MakeShareOp"); err != nil {
		return "", made, err
	}
	if !pg.Cfg.ShareLinks || space == "" || pg.sharePlaceOf(t).LimitName() != space || !pg.shareTold(user, t) {
		return "", made, refusal.ErrNotFound
	}
	if !pg.MayMakePageIn(user, shareFolderOf(t)) {
		return "", made, pg.shareNotWritten(user, t)
	}
	if err := pg.shareRefused(ctx, t); err != nil {
		return "", made, err
	}
	if !pg.sharesMade.Take(pg, user.Name) {
		return "", made, ErrShareLinksPerHour
	}
	token, l, err := pg.MakeShare(user, t.Slug, t.Folder, days)
	switch {
	case errors.Is(err, access.ErrShareDays):
		return "", made, refusal.Refuse(msgShareDays)
	case errors.Is(err, access.ErrShareRefused) && pg.MayMakePageIn(user, shareFolderOf(t)):
		// Not the right: a new password since the request was let in, or a
		// right given back by now.
		return "", made, refusal.RefuseAs(refusal.RefusedConflict, msgShareChanged)
	case errors.Is(err, access.ErrShareRefused): // the right went meanwhile
		return "", made, pg.shareNotWritten(user, t)
	case errors.Is(err, access.ErrSharesFull):
		return "", made, refusal.RefuseAs(refusal.RefusedConflict, msgShareFull)
	case err != nil:
		return "", made, err
	}
	pg.logShare(user, space, people.ShareMade)
	return token, ShareRow{ID: l.ID, Until: pg.ShareDay(l.Until), By: l.By}, nil
}

// RevokeShareOp ends the share link id of the space named, for its maker, an
// owner of the space or an admin; not found for anyone else, and for no such
// link there. Any other error: it isn't known to be revoked.
func (pg *Pages) RevokeShareOp(user access.Asker, space, id string) error {
	if !pg.Cfg.ShareLinks {
		return refusal.ErrNotFound
	}
	_, err := pg.RevokeShare(id, func(l access.ShareLink) bool { return pg.mayRevokeShare(user, space, l) })
	if errors.Is(err, access.ErrNoShare) {
		return refusal.ErrNotFound
	}
	if err != nil {
		return err
	}
	pg.logShare(user, space, people.ShareRevoked)
	return nil
}

// logShare: a line in the spaces' log that user made or revoked (did) a
// share link of the space: not of what, nor its address. One that can't be
// written changes nothing of the link (RecordSpaceChange).
func (pg *Pages) logShare(user access.Asker, space, did string) {
	pg.RecordSpaceChange(people.SpaceLogLine{At: pg.Now().UTC().Format("2006-01-02T15:04:05Z"), By: user.Name, Space: space, Share: did})
}
