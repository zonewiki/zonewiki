// Share links: an address that shows one page, or the pages of one folder,
// of a made space or the main one to whoever has it, without an account,
// until a day at most 90 days on. They are kept in .zone/share-links (owner
// only, not committed: state, like the connections in grants.go), each
// token as its hash alone: the address is shown once. Here is the file and
// who may still stand behind a link (makerWrites); what a link reaches is
// the pages' to say, by what FindShare gives.
//
// A link never outlives its maker's right to write where it leads: that is
// asked at each look, and what refuses it takes it out of the file
// (SweepShares), so that a right given back brings no link back.
//
// Locks: the pages' lock, then the task files', then this list's
// (sharesMu, .zone/share-links.lock), under which nothing is locked or
// landed.

package access

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

const (
	shareLongest  = 90 * 24 * time.Hour // no link opens longer after it was made, whatever the file says
	sharesInSpace = 50                  // the most open links that lead into one space
)

// shareDays: how many days a link may be made for.
var shareDays = []int{7, 30, 90}

// ShareLink: a link as .zone/share-links keeps it.
type ShareLink struct {
	// ID: what names the link where it is listed, revoked and logged; it
	// opens nothing.
	ID string `json:"id"`
	// Hash: HashToken of the address's token; the token itself is nowhere.
	Hash string `json:"hash"`
	// Target: the page (its slug) or the folder it shows. Its space is
	// Target's place, kept nowhere beside it.
	Target string `json:"target"`
	// Folder: Target is a folder.
	Folder bool `json:"folder"`
	// By: the user who made it, and whose right to write it hangs on.
	By string `json:"by"`
	// Made: when. Before it (a clock set back) it opens nothing.
	Made time.Time `json:"made"`
	// Until: when it ends, never more than shareLongest after Made as read.
	Until time.Time `json:"until"`
	// Moving: its page or folder is on its way to another name or away
	// (LiftShares). It opens nothing, but is listed, counted, revoked and
	// swept as any other.
	Moving bool `json:"moving"`
}

// shareHashRE: a hash as HashToken writes it.
var shareHashRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// UnmarshalJSON: a link as the file has it, its end cut to shareLongest. An
// entry that lacks what every link has is an error, and with it the whole
// file: what was damaged may have been what ended a link.
func (l *ShareLink) UnmarshalJSON(b []byte) error {
	type kept ShareLink // without this method
	var k struct {
		kept
		Folder *bool `json:"folder"`
		Moving *bool `json:"moving"` // left out, it would be a link that opens
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return err
	}
	if k.ID == "" || !shareHashRE.MatchString(k.Hash) || k.Target == "" || k.By == "" || k.Made.IsZero() || k.Until.IsZero() ||
		k.Folder == nil || k.Moving == nil {
		return errors.New("an entry that is no share link")
	}
	if last := k.Made.Add(shareLongest); k.Until.After(last) {
		k.Until = last
	}
	*l = ShareLink(k.kept)
	l.Folder, l.Moving = *k.Folder, *k.Moving
	return nil
}

// sharesDamaged: why all isn't a list changeShares wrote: null, or two
// entries of one ID or one Hash, of which a revoking would end only one.
func sharesDamaged(all []ShareLink) error {
	if all == nil {
		return errors.New("null, not a list")
	}
	seen := map[string]bool{}
	for _, l := range all {
		if seen[l.ID] || seen[l.Hash] {
			return errors.New("a share link that is there twice")
		}
		seen[l.ID], seen[l.Hash] = true, true
	}
	return nil
}

// The refusals, told from a failure by errors.Is.
var (
	// ErrNoShare: there is no such link, or it opens nothing: wrong, ended,
	// revoked, moving, its maker's right lost. Which one isn't said.
	// Open to the doors for the share links' (web's byShare), which answers it.
	//
	//zone:door
	ErrNoShare = errors.New("no such share link")
	// ErrShareRefused: who asks may not make a link there, or has another
	// password since their request was let in, or nothing there
	// can be shown by one.
	ErrShareRefused = errors.New("no share link may be made there by who asks")
	// ErrShareDays: a link is made for 7, 30 or 90 days, not for those asked.
	ErrShareDays = errors.New("a share link is made for 7, 30 or 90 days")
	// ErrSharesFull: the space has as many open links as it may have.
	ErrSharesFull = fmt.Errorf("the space has %d open share links, the most it may have", sharesInSpace)
)

// errSharesSame: what an edit answers changeShares when it changed nothing,
// so that nothing is written.
var errSharesSame = errors.New("no share link changed")

// errSharesUnswept: which links are open can't be told (OpenShares), and what
// mends it, for the callers' log lines, which speak of a damaged file.
var errSharesUnswept = errors.New("the file isn't damaged, leave it there: a change of the settings or of a space's file isn't carried over to it yet, " +
	"and the next change of the share links that works, or the next start, does that; where it failed, an earlier line says why")

// shares: the links as the list kept in .zone/share-links, each until its
// end.
func (ac *Access) shares() keptList[ShareLink] {
	return keptList[ShareLink]{path: ac.StatePath("share-links"), mu: &ac.sharesMu, cache: &ac.sharesCache, damaged: sharesDamaged,
		live: func(l ShareLink) bool { return ac.Now().Before(l.Until) }}
}

// noShares: no link was ever made, so there is nothing to read, sweep or
// lift, and no file is made for it. A link that leads nowhere is a file.
// Looked at under the links' lock: a first link being written (MakeShare,
// its maker asked under the settings before) is waited for.
func (ac *Access) noShares() bool {
	ac.sharesMu.Lock()
	defer ac.sharesMu.Unlock()
	_, err := os.Lstat(ac.shares().path)
	return errors.Is(err, os.ErrNotExist)
}

// SharePlace: the place target is in, where a link may lead to it: the main
// space or a made one, not a space's own top folder, and no guide. A page
// is named by its slug: a file's name (dev/agents.md) is refused, as it
// would pass for no guide, and with it the rare page kept as x.md.md. The
// settings say nothing in it: such a folder is its space's whoever is in it.
func (ac *Access) SharePlace(target string, folder bool) (p place.Place, ok bool) {
	if ac.KeptNowhere(target) || !folder && (strings.HasSuffix(target, ".md") || ac.GuidePage(target)) {
		return place.Place{}, false
	}
	p = ac.PlaceOf(target)
	if folder { // by the folder, whose name is no page's: one called agents is no guide
		p = ac.PlaceIn(target)
	}
	return p, p.Shared() || p.ForMembers()
}

// makerWrites: under the settings s, l's maker can sign in and writes what l
// shows, the one question a link hangs on: no for who was removed, disabled
// or made a viewer, left the space or only reads there, and in an archived,
// closed or unreadable one. The account is asked apart, as the main space's
// everyone takes in any name. A folder is asked as MayMakePageIn does.
func (ac *Access) makerWrites(s *people.Settings, l ShareLink) bool {
	p, ok := ac.SharePlace(l.Target, l.Folder)
	if !ok || s == nil || AccountGone(s, l.By) {
		return false
	}
	maker := AsUser(l.By)
	maker.Under = s
	if l.Folder {
		return ac.Sees(p, maker) && ac.Writes(p, maker)
	}
	return ac.CanWrite(maker, l.Target)
}

// shareEnds: s ends l for good: its maker doesn't write there (makerWrites),
// and that isn't only because the space's file can't be read just then, or
// isn't there: an editor puts it back anew, a restore the whole folder. The
// look at each request refuses such a one meanwhile. A space deleted for good
// has a file, its tombstone; one whose file was removed by hand keeps its
// links, which open nothing.
func (ac *Access) shareEnds(s *people.Settings, l ShareLink) bool {
	if ac.makerWrites(s, l) {
		return false
	}
	p, ok := ac.SharePlace(l.Target, l.Folder)
	if !ok || AccountGone(s, l.By) || ac.IsViewer(s, l.By) {
		return true
	}
	if p.Shared() && s.Spaces().MainKept() == nil || p.ForMembers() && s.Spaces().Space(p.LimitName()) == nil {
		return false
	}
	return !slices.Contains(s.Spaces().Unreadable(), people.SpaceFileName(p.LimitName()))
}

// unsweptShares: the settings whose sweep of the links isn't written yet,
// under way or failed (sweepShares), oldest first.
func (ac *Access) unsweptShares() []*people.Settings {
	ac.sharesUnswept.Lock()
	defer ac.sharesUnswept.Unlock()
	return slices.Clone(ac.sharesUnswept.sets)
}

// sharesSwept: what the settings in done end is out of the file.
func (ac *Access) sharesSwept(done ...*people.Settings) {
	ac.sharesUnswept.Lock()
	defer ac.sharesUnswept.Unlock()
	ac.sharesUnswept.sets = slices.DeleteFunc(ac.sharesUnswept.sets, func(s *people.Settings) bool { return slices.Contains(done, s) })
}

// changeShares: a change of the links' file, the only way it is written:
// first the links that a set not swept yet ends go (n of them), then edit
// changes the rest, asked under the links' locks: it locks nothing.
// errSharesSame from edit, with the links it was given: nothing of its own
// to write. Written, or nothing to write: those sets are swept.
func (ac *Access) changeShares(edit func(links []ShareLink) ([]ShareLink, error)) (n int, err error) {
	var unswept []*people.Settings
	err = ac.shares().change(func(links []ShareLink) ([]ShareLink, error) {
		unswept = ac.unsweptShares()
		had := len(links)
		links = slices.DeleteFunc(links, func(l ShareLink) bool {
			return slices.ContainsFunc(unswept, func(s *people.Settings) bool { return ac.shareEnds(s, l) })
		})
		n = had - len(links)
		links, err := edit(links)
		if n > 0 && errors.Is(err, errSharesSame) {
			return links, nil
		}
		return links, err
	})
	if err != nil && !errors.Is(err, errSharesSame) {
		return 0, err
	}
	ac.sharesSwept(unswept...)
	return n, nil
}

// passwordStill: under s, whose users it has, user has the password they had
// as their request was let in (Asker.Since): the same hash, whose salt makes
// even the same password set again another. No for who is in only one of the
// two. An asker of no request, without a Since, has none to compare.
func passwordStill(s *people.Settings, user Asker) bool {
	was := since(user)
	if was == nil {
		return true
	}
	had, has := was.Users[user.Name], s.Users[user.Name]
	return had != nil && has != nil && had.PasswordHash == has.PasswordHash
}

// MakeShare: a new link of user's to the page or folder target, for days
// (7, 30 or 90): its token, to show once, and the link. Whether user writes
// there, as they ask and as the link's maker, is asked under the links'
// lock: a right lost meanwhile is seen here, or the link is in the file
// before the sweep that follows the loss reads it. So is a new password since
// the request was let in (passwordStill): a reset ends the user's links once
// more after its password is in effect (UseLink in spaces), under this lock,
// so a link is refused here or in the file by then. The caller holds the
// pages' lock and has seen that target is there and may be shown: that is
// not asked here. Refused: ErrShareDays, ErrShareRefused, ErrSharesFull. No
// token comes with an error.
func (ac *Access) MakeShare(user Asker, target string, folder bool, days int) (token string, l ShareLink, err error) {
	if !slices.Contains(shareDays, days) {
		return "", ShareLink{}, ErrShareDays
	}
	token = store.NewToken()
	made := ac.Now().UTC().Truncate(time.Second)
	l = ShareLink{ID: store.NewToken()[:16], Hash: people.HashToken(token), Target: target, Folder: folder, By: user.Name,
		Made: made, Until: made.Add(time.Duration(days) * 24 * time.Hour)}
	_, err = ac.changeShares(func(links []ShareLink) ([]ShareLink, error) {
		may := ac.CanWrite
		if folder {
			may = ac.MayMakePageIn
		}
		p, ok := ac.SharePlace(target, folder)
		now := ac.Settings()
		if !ok || !may(user, target) || !ac.makerWrites(now, l) || !passwordStill(now, user) {
			return nil, ErrShareRefused
		}
		open := 0
		for _, o := range links {
			if at, _ := ac.SharePlace(o.Target, o.Folder); at == p {
				open++
			}
		}
		if open >= sharesInSpace {
			return nil, ErrSharesFull
		}
		return append(links, l), nil
	})
	if err != nil {
		return "", ShareLink{}, err
	}
	return token, l, nil
}

// FindShare: the link whose token this is, if it opens under the settings s
// (the set the answer is worked out of, UnderOneSet) and under every set not
// swept yet; else ErrNoShare, whatever the reason. Any other error: the
// links can't be read, and it can't be told. Every link is compared, in
// constant time. What it shows is still to be asked of each page
// (noshare, guides): this says only that the link holds.
func (ac *Access) FindShare(token string, s *people.Settings) (ShareLink, error) {
	unswept := ac.unsweptShares() // before the file: a set swept between the two is seen in the file
	links, err := ac.shares().read()
	if err != nil {
		return ShareLink{}, err
	}
	hash, at := people.HashToken(token), -1
	for i := range links {
		if SameHash(links[i].Hash, hash) {
			at = i
		}
	}
	if token == "" || at < 0 {
		return ShareLink{}, ErrNoShare
	}
	if l := links[at]; ac.shareOpens(s, unswept, l) {
		return l, nil
	}
	return ShareLink{}, ErrNoShare
}

// shareOpens: l, one of the links that haven't ended, opens under the
// settings s and under every set of unswept (unsweptShares, taken before the
// file was read).
func (ac *Access) shareOpens(s *people.Settings, unswept []*people.Settings, l ShareLink) bool {
	return !l.Moving && !ac.Now().Before(l.Made) && ac.makerWrites(s, l) &&
		!slices.ContainsFunc(unswept, func(s *people.Settings) bool { return !ac.makerWrites(s, l) })
}

// OpenShares: the links whose address opens under the settings s, as
// FindShare answers it, oldest first: none ended, moving, or whose maker lost
// the right to it. What each shows is still to be asked of each page, and
// whom it is told to is the caller's to ask. An error: it can't be told
// whether there is one, so too while a link is refused only by a set not
// swept yet: it may open again, once swept where that set doesn't end it
// (shareEnds), after a restart, which forgets the set, where it does.
func (ac *Access) OpenShares(s *people.Settings) ([]ShareLink, error) {
	unswept := ac.unsweptShares() // before the file, as FindShare
	links, err := ac.shares().read()
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(links, func(l ShareLink) bool {
		return ac.shareOpens(s, nil, l) && !ac.shareOpens(s, unswept, l)
	}) {
		return nil, errSharesUnswept
	}
	return slices.DeleteFunc(links, func(l ShareLink) bool { return !ac.shareOpens(s, unswept, l) }), nil
}

// ToldOfShares: user may be told which share links show the page slug: they
// have an account and are in the page's space, by its list. Not a visitor,
// whom the main space's everyone takes in too, nor an admin who isn't in it.
func (ac *Access) ToldOfShares(user Asker, slug string) bool {
	return ac.hasAccount(user) && ac.Member(ac.PlaceOf(slug), user).In()
}

// Shares: every link that hasn't ended, oldest first, those moving and those
// about to be swept too; none without the file. Whom a link is shown to,
// and whether with its Target's name, is the caller's to ask.
func (ac *Access) Shares() ([]ShareLink, error) { return ac.shares().read() }

// SharesToList: Shares, for who may end them, and whether the address of each
// opens under the settings s, as FindShare answers it. Unlike OpenShares it
// lists those a set not swept yet refuses, as they can be ended too.
func (ac *Access) SharesToList(s *people.Settings) (links []ShareLink, opens func(ShareLink) bool, err error) {
	unswept := ac.unsweptShares() // before the file, as FindShare
	links, err = ac.shares().read()
	return links, func(l ShareLink) bool { return ac.shareOpens(s, unswept, l) }, err
}

// RevokeShare ends the link id, if may says yes of it as the file has it
// then (asked under the links' lock: it locks nothing), and gives it back
// as it was; else ErrNoShare, for one refused as for one not there. Any
// other error: it isn't known to be revoked.
func (ac *Access) RevokeShare(id string, may func(l ShareLink) bool) (was ShareLink, err error) {
	if ac.noShares() {
		return ShareLink{}, ErrNoShare
	}
	_, err = ac.changeShares(func(links []ShareLink) ([]ShareLink, error) {
		i := slices.IndexFunc(links, func(l ShareLink) bool { return l.ID == id })
		if i < 0 || !may(links[i]) {
			return nil, ErrNoShare
		}
		was = links[i]
		return slices.Delete(links, i, i+1), nil
	})
	if err != nil {
		return ShareLink{}, err
	}
	return was, nil
}

// EndSharesOf ends every link user made, those moving too, and says how
// many: asked before user is removed, whose removal an error refuses, or the
// links opened again for whoever is given the name later, and for a new
// password by a reset link, as someone else may have made them. Written whenever
// the file is there, so that none of user's that ended stays in it either.
func (ac *Access) EndSharesOf(user string) (n int, err error) {
	if ac.noShares() {
		return 0, nil
	}
	_, err = ac.changeShares(func(links []ShareLink) ([]ShareLink, error) {
		had := len(links)
		links = slices.DeleteFunc(links, func(l ShareLink) bool { return l.By == user })
		n = had - len(links)
		return links, nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// liftNames: an error where one of pages, folder or left (LiftShares) is
// spelled as no page or folder in a space is.
func (ac *Access) liftNames(pages []string, folder string, left []string) error {
	for _, page := range pages {
		if ac.KeptNowhere(page) {
			return fmt.Errorf("the share links to the page %q can't be looked for: no page is named so", page)
		}
	}
	for _, f := range append([]string{folder}, left...) {
		if f != "" && ac.KeptNowhere(f) {
			return fmt.Errorf("the share links to the folder %q can't be looked for: no folder in a space is named so", f)
		}
	}
	return nil
}

// shareGoes: l is one LiftShares lifts for pages, folder and left.
func shareGoes(l ShareLink, pages []string, folder string, left []string) bool {
	if folder != "" && (l.Folder && l.Target == folder || strings.HasPrefix(l.Target, folder+"/")) {
		return true
	}
	if l.Folder {
		return slices.Contains(left, l.Target)
	}
	return slices.Contains(pages, l.Target) || slices.Contains(pages, l.Target+".md")
}

// LiftShares marks the links that a landing is about to take the page or
// folder from as moving, before anything of it is written, and gives them
// as they were, for PlaceShares: those to a page of pages (slugs, without
// .md: each deleted, or moved away), and where the folder folder moves ("":
// none does) those to it and to every page and folder below it, and those to
// each folder of left itself: one the landing may leave without a page, whose
// link would open what is put there later. A name x.md
// in pages is the page kept as x.md.md, or x by its file's name: which can't
// be told, so x's links are lifted too. A stop from here on leaves a
// link that opens nothing. Nothing is written where no link is meant; where
// one is, the links an earlier stop left moving go with it. An error: the
// landing is to be refused; so for a name spelled as no page or folder is,
// which would miss its link. The caller holds the pages' lock until
// PlaceShares.
func (ac *Access) LiftShares(pages []string, folder string, left []string) ([]ShareLink, error) {
	if len(pages) == 0 && folder == "" && len(left) == 0 || ac.noShares() {
		return nil, nil
	}
	if err := ac.liftNames(pages, folder, left); err != nil {
		return nil, err
	}
	var lifted []ShareLink
	_, err := ac.changeShares(func(links []ShareLink) ([]ShareLink, error) {
		links = slices.DeleteFunc(links, func(l ShareLink) bool { return l.Moving })
		for i, l := range links {
			if shareGoes(l, pages, folder, left) {
				lifted = append(lifted, l)
				links[i].Moving = true
			}
		}
		if len(lifted) == 0 {
			return links, errSharesSame
		}
		return links, nil
	})
	if err != nil {
		return nil, err
	}
	return lifted, nil
}

// PlaceShares ends what LiftShares began, once the landing is done: each
// link of lifted gets the name names has for its ID, its old one where the
// landing wrote nothing; one without a name there ends. A link follows only
// within its space, and only while its maker still writes there; one
// revoked or swept meanwhile stays gone. For a folder's link the caller
// names one only where the new folder held no page before the landing. An
// error: the links are left moving, and open nothing.
func (ac *Access) PlaceShares(lifted []ShareLink, names map[string]string) error {
	if len(lifted) == 0 {
		return nil
	}
	_, err := ac.changeShares(func(links []ShareLink) ([]ShareLink, error) {
		var kept []ShareLink
		found := false
		for _, l := range links {
			if !l.Moving || !slices.ContainsFunc(lifted, func(o ShareLink) bool { return o.ID == l.ID }) {
				kept = append(kept, l)
				continue
			}
			found = true
			from, _ := ac.SharePlace(l.Target, l.Folder)
			l.Target, l.Moving = names[l.ID], false
			if to, ok := ac.SharePlace(l.Target, l.Folder); ok && to == from && ac.makerWrites(ac.Settings(), l) {
				kept = append(kept, l)
			}
		}
		if !found {
			return links, errSharesSame
		}
		return kept, nil
	})
	return err
}

// sweepTaken: the sweep of the settings s just taken (the store's
// ListsTaken, ReloadMu let go), logged. One that fails is finished by the
// next change of the links that works, or by the next start.
func (ac *Access) sweepTaken(s *people.Settings) {
	if n, err := ac.SweepShares(s); err != nil {
		oplog.Logf("ending the share links whose makers lost the right to them: %v "+
			"(they open nothing; the next change of the share links ends them, or a start while their makers still lack it)", err)
	} else if n > 0 {
		oplog.Logf("share links ended, as their makers lost the right to them: %d", n)
	}
}

// SweepSharesAtStart: the start's sweep (sweepShares): the links a stop left
// moving go too, and those that ended, which a clock set back would open
// again: written whenever the file is there. Only before anything is
// served: a landing under way has its own moving.
func (ac *Access) SweepSharesAtStart(s *people.Settings) (int, error) { return ac.sweepShares(s, true) }

// SweepShares ends the share links that the settings s, read with the spaces'
// lists, refuse for good (sweepShares), for the settings just taken and those
// a command wrote, which are in effect nowhere yet; no file of links is made.
// Settings without a user end nothing: a wiki that has users keeps one, so
// they are a command's that found no settings file, or of a wiki whose naming
// ends every link (EndAllShares).
func (ac *Access) SweepShares(s *people.Settings) (int, error) {
	if s != nil && len(s.Users) == 0 {
		return 0, nil
	}
	return ac.sweepShares(s, false)
}

// sweepShares ends every link whose maker doesn't write there under s, the
// settings just taken (not those in effect by now: who was taken off a
// space and put back right after is still seen), and says how many. A link
// in a space whose file can't be read under s stays, refused meanwhile
// (shareEnds). Until it is written, also where it fails, s is held against
// every link (FindShare), and the next change of the file that succeeds
// does the rest. Called with the store's ReloadMu let go; the caller logs
// the error. start: SweepSharesAtStart.
func (ac *Access) sweepShares(s *people.Settings, start bool) (int, error) {
	if s == nil || s.Spaces() == nil { // else every link would end by lists nobody read
		return 0, errors.New("the share links can't be swept by settings without the spaces' lists")
	}
	ac.sharesUnswept.Lock()
	ac.sharesUnswept.sets = append(ac.sharesUnswept.sets, s)
	ac.sharesUnswept.Unlock()
	if ac.noShares() {
		ac.sharesSwept(s)
		return 0, nil
	}
	left := 0
	n, err := ac.changeShares(func(links []ShareLink) ([]ShareLink, error) {
		had := len(links)
		if start {
			links = slices.DeleteFunc(links, func(l ShareLink) bool { return l.Moving })
		}
		if left = had - len(links); !start {
			return links, errSharesSame
		}
		return links, nil
	})
	if err != nil {
		return 0, err
	}
	return n + left, nil
}

// EndAllShares ends every link by taking their file away, synced, one that
// can't be read too, and says how many there were (-1: it couldn't be read;
// 0 without a file); the number is logged, the error the caller's. An error
// names the file, .zone/share-links: links may be left in it. One that held
// only links past their end counts 0, and the log says so.
func (ac *Access) EndAllShares() (int, error) {
	if ac.noShares() {
		return 0, nil
	}
	links, err := ac.shares().read()
	n := len(links)
	if err != nil {
		n = -1
	}
	unswept := ac.unsweptShares() // before the removal: one that comes after it is swept by itself
	if err := ac.shares().remove(); err != nil {
		return 0, fmt.Errorf("%s/share-links can't be removed: %w", people.StateDirName, atomicfile.WithoutPath(err))
	}
	ac.sharesSwept(unswept...)
	switch {
	case n < 0:
		oplog.Logf("every share link ended; how many isn't known, as their file couldn't be read: %v", err)
	case n == 0:
		oplog.Logf("the share links' file is removed: no link in it was open any more")
	default:
		oplog.Logf("every share link ended: %d", n)
	}
	return n, nil
}
