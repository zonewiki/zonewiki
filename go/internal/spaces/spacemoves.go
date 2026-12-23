// Where Move to space… offers a page to go (ShareTargets), each space with its
// move's question (movequestions.go), and pagesSaid.

package spaces

import (
	"context"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// pagesSaid: how many pages, "1 page" for one ("12 pages"), the value of
// a text's %s: what an end of a space asks of its pages (endAsk), and
// what narrowing the main space says goes dark (sightSaid).
func pagesSaid(n int) said {
	if n == 1 {
		return msgOnePage.With()
	}
	return msgPagesCount.With(n)
}

// ShareTarget: a space a page can go to by Move to space…, as the page menu's
// dialog offers it: the name it would have there, the space's title, and
// the move's question (MoveAsk), which the dialog shows beside it, so
// that choosing it is the yes.
type ShareTarget struct {
	Slug  string // where the page goes ("spaces/dev/notes/x", "notes/x")
	Title string // the space's title, a made one's with its name ("Dev (dev)", "the main space")
	Sign  string // the sign beside it (access.PlaceSign), a private space's alone
	Ask   string // what the move asks: who will see it, who no longer will, the files it copies
	// Refused: why the move can't be made, where the files it would copy
	// can't be worked out (uploadsRefused); "" otherwise. The dialog says
	// it in place of the question, which it can't ask.
	Refused string
	// Confirm: the yes to that question (AskError.Confirm), which choosing it
	// sends: a question changed since is asked again.
	Confirm string
}

// ShareTargets: where the page menu's Move to space… would move slug for user
// (docs/spec/users.md, Who may move a page to another space): the spaces
// they write in but the page's own (the made spaces they are in, their
// private ones, the main space where they write there), each time the
// same path below the space's folder, each with its question (none
// between two of their private spaces, Place.SamePeople). A move to
// another space is one rule whichever way it goes, so the page may be
// shared or taken back alike; none where there is no page to move: no
// users, a page user may not write, a home, or a note, which Move to wiki
// takes out of the folder. A new page is made where it belongs from the
// start (SharedNewOffer). The spaces, their titles and the questions'
// people are all of one set of settings (UnderOneSet).
func (sps *Spaces) ShareTargets(user access.Asker, slug string) (targets []ShareTarget) {
	sps.UnderOneSet(user, func(s *people.Settings) { targets = sps.shareTargets(s, user, slug) })
	return targets
}

// shareTargets: ShareTargets, once, under the settings s.
func (sps *Spaces) shareTargets(s *people.Settings, user access.Asker, slug string) []ShareTarget {
	l, from := sps.Layout(), sps.PlaceOf(slug)
	if s.Users[user.Name] == nil || sps.IsProtected(slug) || sps.IsQuicknote(slug) || !sps.CanWrite(user, slug) {
		return nil
	}
	rest, in := pathInPlace(l, from, slug)
	if !in {
		return nil
	}
	var folders []string
	for _, p := range append(sps.SpacePlaces(user), sps.PrivatePlaces(user)...) {
		folders = append(folders, l.LinkedFolder(p))
	}
	top := rest // the main space's: the wiki's top under OneStore
	if main := l.MainFolder(); main != "" {
		top = main + "/" + rest
	}
	var out []ShareTarget
	for _, t := range append(access.Prefixed(folders, rest), top) {
		to := sps.PlaceOf(t)
		// Not onto a page that is there, nor where they may not write (a guide's
		// name), nor into a space a page's path inside its folder names; the
		// name judged for user without a file (NameFor), on every store, before
		// the store is asked whether a page is there.
		if to == from || sps.NameFor(user, t) != access.NameKept || !sps.CanWrite(user, t) || sps.pageThere(t) ||
			(t == top) != to.Shared() {
			continue
		}
		out = append(out, sps.shareTarget(user, slug, t, to))
	}
	return out
}

// pathInPlace: slug's path inside its place from's folder under l (the
// whole slug in the main space's at the wiki's top, OneStore's); ok false
// for no one's, which has no folder, and for a slug that is the folder
// itself or outside it.
func pathInPlace(l place.StoreLayout, from place.Place, slug string) (string, bool) {
	f, kept := l.Folder(from)
	if !kept {
		return "", false
	}
	if f == "" { // the wiki's top (the main space's folder today): the whole slug
		return slug, true
	}
	rest := strings.TrimPrefix(slug, f+"/")
	return rest, rest != slug && rest != ""
}

// shareTarget: user's Move to space… of slug to t in the place to, with the move's
// question (MoveAsk: with the files it copies) and its yes, or why it
// can't be made where its copies can't be worked out (Refused); between
// two private spaces of one user it asks
// nothing (Place.SamePeople), and the yes is the name alone.
func (sps *Spaces) shareTarget(user access.Asker, slug, t string, to place.Place) ShareTarget {
	title, sign := sps.OfferedTitle(to)
	target := ShareTarget{Slug: t, Title: title, Sign: sign, Confirm: t}
	ask, err := sps.MoveAsk(user, map[string]string{slug: t})
	if err != nil {
		target.Refused = shareRefused(slug, t, err)
	} else if ask != nil {
		target.Ask, target.Confirm = ask.Text(), ask.Confirm(t)
	}
	return target
}

// shareRefused: what Move to space… says of the move of slug to t whose
// copies can't be worked out (err, of MoveAsk): a refusal's text; for any
// other cause that it can't be looked at, the cause logged.
func shareRefused(slug, t string, err error) string {
	if re, ok := refusal.RefusalOf(err); ok {
		return re.Text()
	}
	oplog.Logf("Move to space… of %s to %s can't work out its copies: %v", slug, t, err)
	return msgShareCopiesUnknown.With().String()
}

// pageThere: the store holds a page at slug, or couldn't say.
func (sps *Spaces) pageThere(slug string) bool {
	there, err := storage.Exists(context.Background(), sps.PageStore(), slug)
	return there || err != nil
}
