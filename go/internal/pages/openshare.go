// What a share link reaches (access/sharelinks.go keeps the links): the one
// place that says which pages whoever has a link's address reads, and that
// reads them. The door hands in the address's token and the name asked for
// and gets what to show, or nothing; no function answers "may be seen" and
// leaves the reading to a caller, who could forget to ask, or read another
// page than the one asked about. The members' side is here too, by the same
// rule: which links show a page (ShareSaidTo), and which a move would let
// show it (sharesGained).

package pages

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"syscall"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// OpenedShare: what a share link shows for one address of its own
// (OpenShare), all a door may answer with. Rel and Place name what lies
// above the shared folder: for the render alone, never in an answer. One
// request's own, asked by one goroutine at a time.
// Open to the doors as only OpenShare makes one.
//
//zone:door
type OpenedShare struct {
	// ID: the link's, for the log; it opens nothing.
	ID string
	// Until: when the link ends.
	Until time.Time
	// Folder: the link shows a folder's pages, not one page alone.
	Folder bool
	// Rel: the page shown, as Reaches spells it; "" at the start of a folder
	// that has no index in reach, where the Entries are all there is.
	Rel string
	// Place: the space the link leads into, where Rel's links resolve from
	// and whose files alone may be shown.
	Place place.Place
	// Hosts: every name the wiki is known to answer at, for its own
	// addresses to be told in a text (shareHosts).
	Hosts []string
	// Title, Tldr: the page's, as plain words fit for strangers (not
	// escaped); "" where Rel is.
	Title, Tldr string
	// Text, Sources: markdown fit for strangers that still holds its links'
	// targets: for the share's own render, which asks Reaches of them, and
	// never in an answer as it is.
	Text    string
	Sources []string
	// Files: the files Text and Sources link to and may show, each name with
	// its place: what the render may give an address. One is served only where
	// it did (OpenFile).
	Files map[string]place.Place
	// Entries: at a folder's start each page in reach, A–Z, its index too;
	// else none.
	Entries []ShareEntry

	target  string          // the page or folder the link leads to
	reached *shareReached   // the pages in reach
	named   map[string]bool // those Reaches said yes to: the answer may name them
	holds   func() bool
	open    func(name string) (fs.File, error) // OpenFile's, for one of Files
	opened  string                             // the file OpenFile opened, which Holds asks about
	shows   ShareShows                         // whether the page shows it, as OpenFile was given it
}

// ShareEntry: a page of a shared folder in its list. Rest: its address
// below the link's (OpenShare's rest), so its name from the folder on.
// Title: as OpenedShare's.
type ShareEntry struct{ Rest, Title string }

// Reaches: the link shows the page rel (a slug, in this very spelling). A
// page it says yes to is one Holds asks about.
func (o *OpenedShare) Reaches(rel string) bool {
	if !o.reached.has(rel) {
		return false
	}
	o.named[rel] = true
	return true
}

// shareReached: the pages a link reaches in one answer. in: what is known of a
// page, by slug; look: asked once of any other, nil where all there are are
// known. What was said of a page stays said, but for one that goes out.
// failed: why the shared folder itself can't be looked at, so that no page of
// it could be told.
type shareReached struct {
	in     map[string]bool
	look   func(slug string) bool
	failed error
}

func (r *shareReached) has(slug string) bool {
	has, known := r.in[slug]
	if !known && r.look != nil {
		has = r.look(slug)
		r.in[slug] = has
	}
	return has
}

// out: slug is hidden, gone or unreadable by now.
func (r *shareReached) out(slug string) { r.in[slug] = false }

// all: those known to be in reach, A–Z.
func (r *shareReached) all() []string {
	return slices.DeleteFunc(slices.Sorted(maps.Keys(r.in)), func(slug string) bool { return !r.in[slug] })
}

// RestOf: where the page rel opens below the link's address: "" for the page
// of a page's link; ok false for a page the link doesn't reach (Reaches).
func (o *OpenedShare) RestOf(rel string) (rest string, ok bool) {
	if !o.Reaches(rel) {
		return "", false
	}
	return o.below(rel), true
}

// below: the name of rel, a page in reach, from the link's page or folder on.
func (o *OpenedShare) below(rel string) string {
	return strings.TrimPrefix(strings.TrimPrefix(rel, o.target), "/")
}

// Holds: the link is still the one opened, and the page shown, each of the
// Entries and each page Reaches or RestOf said yes to still in its reach,
// asked of the settings, the links and the pages as they are now: once the
// answer is made and before any of it is sent. So are the Files, or, where
// OpenFile opened one, that file alone, and that the page as it is now still
// shows it. False too where it can't be told.
func (o *OpenedShare) Holds() bool { return o.holds() }

// OpenShare: what the link of token shows at rest, the name after the token
// in its address ("" the link's start: its page, or its folder's index and
// list). rest is looked up among the pages in reach as it is spelled, never
// made a path of. host: the request's own (Hosts).
//
// access.ErrNoShare: nothing to show, for whatever reason: a wrong or ended
// link, and a page hidden, gone, unreadable or never written alike. Any
// other error: it couldn't be told (the links or the folder can't be read);
// it may name a path or a page, so it is for the log alone, which has it by
// then; that the links can't be read it says once while it lasts.
func (pg *Pages) OpenShare(ctx context.Context, token, rest, host string) (o *OpenedShare, err error) {
	pg.UnderOneSet(access.Nobody(), func(s *people.Settings) {
		o, err = pg.openShareUnder(ctx, s, token, rest, host)
	})
	return o, err
}

// openShareUnder: OpenShare under the one set of settings s.
func (pg *Pages) openShareUnder(ctx context.Context, s *people.Settings, token, rest, host string) (*OpenedShare, error) {
	l, err := pg.shareFound(token, s)
	if err != nil {
		return nil, err
	}
	at, ok := pg.SharePlace(l.Target, l.Folder)
	if !ok || !l.Folder && rest != "" {
		return nil, access.ErrNoShare
	}
	reached, err := pg.shareReach(ctx, token, l, at, rest)
	if err != nil {
		return nil, shareUntold(ctx, err)
	}
	o := &OpenedShare{ID: l.ID, Until: l.Until, Folder: l.Folder, Place: at, Hosts: shareHosts(s, host), target: l.Target, reached: reached, named: map[string]bool{}}
	asked, start := l.Target, l.Folder && rest == ""
	switch {
	case start:
		asked += "/index"
	case l.Folder:
		asked += "/" + rest
	}
	view := shareView{reaches: o.Reaches, kinds: pg.Kinds, own: mdtext.AddressesOf(o.Hosts)}
	text, _ := pg.readShared(ctx, s, reached, asked)
	if start {
		o.Entries = pg.shareEntries(ctx, s, o, view)
	}
	if reached.has(asked) { // still, the entries read
		w := view.of(text, asked)
		o.Rel, o.Title, o.Tldr, o.Text, o.Sources = asked, w.Title, w.Tldr, w.Text, w.Sources
	}
	files := pg.giveFiles(o, view)
	if err := cmp.Or(ctx.Err(), reached.failed); err != nil { // what wasn't read for it isn't hidden
		return nil, shareUntold(ctx, err)
	}
	if o.Rel == "" && len(o.Entries) == 0 {
		return nil, access.ErrNoShare
	}
	page, listed := o.Rel, slices.Clone(o.Entries)
	o.holds = func() bool { return pg.shareHolds(token, l, at, page, listed, o.named, files) }
	return o, nil
}

// shareFound: FindShare, which the log is told once can't be asked while that
// lasts: any stranger can ask, without a link too.
func (pg *Pages) shareFound(token string, s *people.Settings) (access.ShareLink, error) {
	l, err := pg.FindShare(token, s)
	if err == nil || errors.Is(err, access.ErrNoShare) {
		pg.shareSaid.Answered("", "links")
	} else {
		pg.shareSaid.Failed("", "links", fmt.Sprintf("a share link can't be looked up: %v", err))
	}
	return l, err
}

// shareUntold: err, why what a live link shows can't be told, logged but for
// a caller who has gone.
func shareUntold(ctx context.Context, err error) error {
	if ctx.Err() == nil {
		oplog.Logf("a share link can't be looked up: %v", err)
	}
	return err
}

// shareEntries: o's Entries, each page in reach read for its title as the
// page shown is: one hidden or gone by now is out of the list and of reach.
// A title may name another page of the folder, so where one went out, all
// are read again: none names a page that isn't in reach at the end. One text
// at a time is held.
func (pg *Pages) shareEntries(ctx context.Context, s *people.Settings, o *OpenedShare, view shareView) (entries []ShareEntry) {
	for all := -1; all != len(o.reached.all()); {
		slugs := o.reached.all()
		all, entries = len(slugs), nil
		clear(o.named)
		for _, slug := range slugs {
			if ctx.Err() != nil {
				return nil
			}
			if text, ok := pg.readShared(ctx, s, o.reached, slug); ok {
				entries = append(entries, ShareEntry{Rest: o.below(slug), Title: view.titleOf(text, slug)})
			}
		}
	}
	return entries
}

// shareReach: the pages the link l, which leads into the place at, shows:
// its page, or those the store lists below its folder, each that shareShows.
// One the listing couldn't read is out; a folder that can't be read
// (shareUnread), or whose listing failed, is an error. For one page of a
// folder, rest, no other is looked at before it is asked for (shareReachOne).
func (pg *Pages) shareReach(ctx context.Context, token string, l access.ShareLink, at place.Place, rest string) (*shareReached, error) {
	if l.Folder && rest != "" {
		return pg.shareReachOne(ctx, token, l, at, l.Target+"/"+rest), nil
	}
	slugs := []string{l.Target}
	if l.Folder {
		err := pg.shareUnread(ctx, l)
		if err != nil {
			return nil, err
		}
		if slugs, _, err = pg.shareListed(ctx, l); err != nil {
			return nil, err
		}
	}
	reached := &shareReached{in: map[string]bool{}}
	for _, slug := range slugs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if pg.shareShows(at, slug) {
			reached.in[slug] = true
		}
	}
	return reached, nil
}

// shareListed: the pages the store lists below the folder of the link l, and
// the error of shareReach. skipped: what in it the listing couldn't read and
// left out. With nothing left out, the log is told again of the next page of it
// that can't be looked at.
func (pg *Pages) shareListed(ctx context.Context, l access.ShareLink) (slugs []string, skipped, err error) {
	files, err := pg.folderPages(ctx, l.Target)
	if sk, only := storage.SkippedOf(err); err != nil && (!only || slices.Contains(sk.Folders, l.Target)) {
		return nil, nil, err
	}
	if err == nil {
		pg.shareSaid.Answered(l.Target, "page")
	}
	for _, f := range files {
		slugs = append(slugs, f.Slug)
	}
	return slugs, err, nil
}

// shareUnread: why the folder of the link l can't be read, nil where it can:
// asked at its index, there or not, whichever page a stranger asks for, so
// that no name is told from another by it. An index that is itself a link that
// can't be followed (ELOOP) says nothing of the folder it is in.
func (pg *Pages) shareUnread(ctx context.Context, l access.ShareLink) error {
	_, err := storage.Exists(ctx, pg.PageStore(), l.Target+"/index")
	if storage.NoPageFile(err) || errors.Is(err, syscall.ELOOP) {
		return nil
	}
	return err
}

// shareReachOne: shareReach where one page of the folder is asked for, each
// page looked at as it is asked of (shareHas). With the first that is out of
// reach, asked, or can't be looked at, the folder is asked whether it can be
// read (shareUnread): where not, none could be told (failed), as at the link's
// start; else that page alone is out, which only the log says: another answer
// for it would tell a stranger that something is there. The log has the name
// as a stranger typed it: cut short, without the link's token, and one asked
// for again isn't said again (shareSaid, by the folder: names are endless).
func (pg *Pages) shareReachOne(ctx context.Context, token string, l access.ShareLink, at place.Place, asked string) *shareReached {
	reached, folderAsked := &shareReached{in: map[string]bool{}}, false
	askFolder := func() { folderAsked, reached.failed = true, pg.shareUnread(ctx, l) }
	reached.look = func(slug string) bool {
		has, err := pg.shareHas(ctx, l, at, slug)
		if err != nil && ctx.Err() == nil && !folderAsked {
			safe := func(s string) string { return strings.ReplaceAll(s, token, "…") }
			pg.shareSaid.Failed(l.Target, "page", fmt.Sprintf("the page %.200s of a shared folder can't be looked at: %.200s", safe(slug), safe(atomicfile.WithoutPath(err).Error())))
			askFolder()
		}
		return has
	}
	if !reached.has(asked) && !folderAsked {
		askFolder()
	}
	return reached
}

// shareHas: whether the page slug is one of shareReach's, asked of that page
// alone, so that a folder's page, and each file of it, doesn't cost a look at
// the whole folder. In this very spelling, as a listing has it: no name that
// the rules would clean. Both questions are asked of any name, so that a page
// that isn't there takes the time of one that is hidden; one that can't be
// looked at, the error, is out, as in a listing.
func (pg *Pages) shareHas(ctx context.Context, l access.ShareLink, at place.Place, slug string) (bool, error) {
	if clean, ok := pg.SafeSlug(slug); !ok || clean != slug || !shareNames(l.Target, l.Folder, slug) {
		return false, nil
	}
	there, err := storage.Exists(ctx, pg.PageStore(), slug)
	shows := pg.shareShows(at, slug)
	if storage.NoPageFile(err) {
		err = nil
	}
	return there && shows, err
}

// shareShows: a link that leads into the place at may show the page slug: it
// is of that place and no guide (SharePlace), and is for sharing. The link's
// own reach is the "who sees it" here: who asks, nobody, sees no page.
func (pg *Pages) shareShows(at place.Place, slug string) bool {
	shows, _ := pg.shareShowsTold(at, slug)
	return shows
}

// shareShowsTold: shareShows, and where the page isn't shown only because it
// couldn't be read, why (unread). One that isn't there is asked by its name.
func (pg *Pages) shareShowsTold(at place.Place, slug string) (shows bool, unread error) {
	seen, hidden, unread := pg.shownTold(access.Nobody(), true, slug, func() bool {
		p, ok := pg.SharePlace(slug, false)
		return ok && p == at
	})
	return seen && !hidden, unread
}

// shareNames: a link to target (a folder's or a page's) is one to the page
// slug, by the names alone.
func shareNames(target string, folder bool, slug string) bool {
	return !folder && target == slug || folder && strings.HasPrefix(slug, target+"/")
}

// sharesShowing: the open links that show the page slug to strangers now,
// its own and those of the folders above it, oldest first; for a page not
// made yet, those that would. None, nothing read, with share links off. An
// error: it can't be told whether strangers read it, which is never "none".
// Whom a link is told to is the caller's to ask (ShareSaidTo asks it).
func (pg *Pages) sharesShowing(slug string) (links []access.ShareLink, err error) {
	at, ok := pg.SharePlace(slug, false)
	if !pg.Cfg.ShareLinks || !ok {
		return nil, nil
	}
	pg.UnderOneSet(access.Nobody(), func(s *people.Settings) {
		if links, err = pg.OpenShares(s); err != nil {
			return
		}
		links = slices.DeleteFunc(links, func(l access.ShareLink) bool { return !shareNames(l.Target, l.Folder, slug) })
		if len(links) == 0 {
			return
		}
		shows, unread := pg.shareShowsTold(at, slug)
		if !shows {
			links, err = nil, unread
		}
	})
	return links, err
}

// ShareSaid: the open share links that show a page to strangers, as its
// members are told of them. Never an ID, a hash or an address.
// Open to the doors, which draw the line above the page from it.
//
//zone:door
type ShareSaid struct {
	// Count: how many; at least one.
	Count int
	// Folders: the shared folders above the page, each once, with its slash;
	// none: the links are the page's own alone.
	Folders []string
	// Until: the day the last of them ends ("30 January").
	Until string
	// By: who made it, where it is one; else "".
	By string
}

// ShareSaidTo: the links that show the page slug (sharesShowing) as user may
// be told of them, nil for none: whoever has an account and is in the page's
// space, and sees the page. Anyone else (a visitor, an admin outside) is told
// of no link, nor that it can't be told, the error. The folders are above
// the page, their names in the page's own.
func (pg *Pages) ShareSaidTo(user access.Asker, slug string) (*ShareSaid, error) {
	if !pg.Cfg.ShareLinks {
		return nil, nil
	}
	var links []access.ShareLink
	var err error
	pg.UnderOneSet(user, func(*people.Settings) {
		links, err = nil, nil
		if pg.ToldOfShares(user, slug) && pg.CanSee(user, slug) {
			links, err = pg.sharesShowing(slug)
		}
	})
	if err != nil || len(links) == 0 {
		return nil, err
	}
	said, last := &ShareSaid{Count: len(links)}, links[0].Until
	if len(links) == 1 {
		said.By = links[0].By
	}
	for _, l := range links {
		if l.Until.After(last) {
			last = l.Until
		}
		if name := shared.ShareTargetNamed(l); l.Folder && !slices.Contains(said.Folders, name) {
			said.Folders = append(said.Folders, name)
		}
	}
	said.Until = pg.ShareDay(last)
	return said, nil
}

// sharesGained: what the moves (old → new slug) let the open links show
// that they don't show now, for the move's question (shared.MoveQuestion):
// each link asked by itself, so a page one shows already isn't asked of for
// it, and is for another. folder: the folder that moves, and its new name
// ("" for none); its links are asked under their new names, as they follow
// within a space (Shared.liftShares), and a page a setting hid by its old
// name may be shown there. That a folder's link ends where the new folder
// holds pages isn't looked at: asked too much. landed: the text a page will
// have, by its old slug, asked for its noshare tags; not the disk's, which
// for an append is the page before it. A failure is an error, which refuses
// the move, never "none".
func (pg *Pages) sharesGained(moves map[string]string, folder [2]string, landed func(old string) (string, error)) (gains []shared.ShareGain, err error) {
	if !pg.Cfg.ShareLinks {
		return nil, nil
	}
	pg.UnderOneSet(access.Nobody(), func(s *people.Settings) {
		gains = nil
		var links []access.ShareLink
		if links, err = pg.OpenShares(s); err != nil {
			oplog.Logf("a move is refused, which share links are open can't be told (where .zone/share-links is damaged, taking it away ends every link and mends that): %v", err)
			err = refusal.Refuse(msgSharesUnread)
			return
		}
		for _, l := range links {
			var pages []string
			target := pg.shareTargetAfter(l, moves, folder)
			for _, old := range slices.Sorted(maps.Keys(moves)) {
				if target == "" || !shareNames(target, l.Folder, moves[old]) {
					continue
				}
				gained := false
				if gained, err = pg.shareGains(s, l, old, moves[old], landed); err != nil {
					return
				}
				if gained {
					pages = append(pages, old)
				}
			}
			if len(pages) > 0 {
				l.Target = target
				gains = append(gains, shared.ShareGain{Link: l, Pages: pages})
			}
		}
	})
	return gains, err
}

// shareTargetAfter: what the link l leads to once the moves are made
// (sharesGained): its page or folder where that stays, the new name where it
// goes, "" where the link ends, out of its space.
func (pg *Pages) shareTargetAfter(l access.ShareLink, moves map[string]string, folder [2]string) string {
	to := l.Target
	if new, ok := moves[l.Target]; ok && !l.Folder {
		to = new
	} else if l.Folder && folder[0] != "" && (l.Target == folder[0] || strings.HasPrefix(l.Target, folder[0]+"/")) {
		to = folder[1] + strings.TrimPrefix(l.Target, folder[0])
	}
	from, _ := pg.SharePlace(l.Target, l.Folder)
	if at, ok := pg.SharePlace(to, l.Folder); !ok || at != from {
		return ""
	}
	return to
}

// shareGains: l, which will lead to the page new, will show it, and doesn't
// show old now (sharesGained).
func (pg *Pages) shareGains(s *people.Settings, l access.ShareLink, old, new string, landed func(old string) (string, error)) (bool, error) {
	at, _ := pg.SharePlace(l.Target, l.Folder)
	if shows, err := pg.shareShowsTold(at, new); !shows {
		return false, err
	}
	text, err := landed(old)
	if err != nil || noshareTagged(s.NoshareTags, text) {
		return false, err
	}
	if !shareNames(l.Target, l.Folder, old) {
		return true, nil
	}
	shows, err := pg.shareShowsTold(at, old)
	return !shows, err
}

// moveQuestion: MoveQuestion of user's moves, with what they let share links
// show (sharesGained: folder, landed): every question of a page's move is put
// through it.
func (pg *Pages) moveQuestion(user access.Asker, moves map[string]string, folder [2]string, copied map[place.Place]map[string]string, plain map[string][]string, landed func(old string) (string, error)) (*shared.AskError, error) {
	gains, err := pg.sharesGained(moves, folder, landed)
	if err != nil {
		return nil, err
	}
	return pg.MoveQuestion(user, moves, copied, plain, gains)
}

// textNow: a moving page's text as the store has it, whose tags its move
// takes along unchanged (sharesGained's landed).
func (pg *Pages) textNow(slug string) (string, error) {
	return pg.ReadPage(context.Background(), slug)
}

// readShared: the text of the page slug, one of reached, read once and that
// very text asked for its noshare tags: since it was found in reach, a
// secret may have been saved together with its tag. ok false, and out of
// reached: not in reach, hidden by now, gone or unreadable.
func (pg *Pages) readShared(ctx context.Context, s *people.Settings, reached *shareReached, slug string) (text string, ok bool) {
	if !reached.has(slug) {
		return "", false
	}
	text, _, err := pg.PageStore().Read(ctx, slug)
	if err != nil || noshareTagged(s.NoshareTags, text) {
		reached.out(slug)
		return "", false
	}
	return text, true
}

// shareHolds: Holds of the link l as it was opened by token, into the place
// at, showing page ("" none) and the list listed: the folder is listed again
// for it, so that a page gone from it, or a folder that can't be read, is
// seen too. named: the pages it may name besides, each asked by itself, that
// it is there too: one moved out is hidden by nothing;
// files: whether its files still hold, the page's text being this one. A page
// that came since is no matter.
func (pg *Pages) shareHolds(token string, l access.ShareLink, at place.Place, page string, listed []ShareEntry, named map[string]bool, files func(text string) bool) (holds bool) {
	pg.UnderOneSet(access.Nobody(), func(s *people.Settings) {
		holds = false
		if now, err := pg.FindShare(token, s); err != nil || now != l {
			return
		}
		reached := &shareReached{in: map[string]bool{page: page != "" && pg.shareShows(at, page)}}
		if len(listed) > 0 {
			var err error
			if reached, err = pg.shareReach(context.Background(), token, l, at, ""); err != nil {
				return
			}
		}
		if slices.ContainsFunc(listed, func(e ShareEntry) bool { return !reached.has(l.Target + "/" + e.Rest) }) {
			return
		}
		for rel := range named {
			if has, _ := pg.shareHas(context.Background(), l, at, rel); !has {
				return
			}
		}
		holds = true
		if page != "" {
			text, ok := pg.readShared(context.Background(), s, reached, page)
			holds = ok && files(text)
		}
	})
	return holds
}

// shareHosts: every name the wiki is known to answer at, each once, as
// written, with its port where it has one: the request's host, base-url's,
// the hosts setting's and its own machine's (people.LocalHosts). Not known:
// the other addresses of a wiki that answers at any IP address, its hosts
// not set (hostAllowed in web).
func shareHosts(s *people.Settings, host string) []string {
	_, base, ok := strings.Cut(s.BaseURL, "://")
	if !ok {
		base = s.BaseURL
	}
	base, _, _ = strings.Cut(base, "/")
	all := append(slices.Collect(maps.Keys(s.Hosts)), people.LocalHosts()...)
	all = append(all, strings.ToLower(host), strings.ToLower(base))
	slices.Sort(all)
	return slices.DeleteFunc(slices.Compact(all), func(h string) bool { return h == "" })
}
