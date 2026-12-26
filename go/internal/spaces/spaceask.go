// Asking to join a listed space (A listed space in docs/spec/users.md): a
// user who isn't in a listed space presses Ask to join under Listed spaces
// on Spaces, and each of its owners is told who asks: a row on their
// Updates and a mail for who turned on the mail of mentions. Nothing waits
// for an answer: an owner adds the person under Manage… as anyone. The one
// thing kept is the ask in each owner's watch file (Watched.Asks), which is
// both what they are told and what stops a second ask: one a person and
// space until the space's member list changes or a day has passed, and at
// most askDayMost spaces a person a day. Who asks learns nothing but that
// they asked.

package spaces

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/news"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// askDayMost: how many spaces one person asks to join a day, so that no
// one fills owners' Updates.
const askDayMost = 10

// askKey: an ask in an owner's watch file: the space and who asks.
func askKey(space, asker string) string { return space + "/" + asker }

// membersMark: the space's member list as a short digest: an ask made under
// another list stops no second one.
func membersMark(sp people.Space) string {
	h := sha256.New()
	for _, e := range sp.Entries {
		h.Write([]byte(e.String() + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}

// listedTo: under the settings s, the space name is listed to user, who
// may ask to join it: s lists spaces, user can sign in and is no admin
// (who sees every space under Other spaces), and it is a made space marked
// listed, not ended, whose file reads, that user isn't in. Its file and
// place.
func (sps *Spaces) listedTo(s *people.Settings, user access.Asker, name string) (people.Space, place.Place, bool) {
	k := s.Spaces().Space(name)
	p, placed := managedPlace(name)
	if k == nil || !placed || !s.ListedSpaces || access.AccountGone(s, user.Name) || s.IsAdmin(user.Name) {
		return people.Space{}, place.Place{}, false
	}
	user.Under = s
	sp := k.Space
	return sp, p, sp.Listed && !sp.Ended && !sp.Archived && sp.Broken == "" && !sps.Sees(p, user)
}

// listedToBoth: listedTo under the settings user's request was let in under
// and those in effect, as a write is asked (UnderBoth).
func (sps *Spaces) listedToBoth(user access.Asker, name string) bool {
	return sps.UnderBoth(user, func(u access.Asker) bool {
		s := sps.SettingsUnder(u)
		if s == nil {
			return false
		}
		_, _, listed := sps.listedTo(s, u, name)
		return listed
	})
}

// askStands: a, at an owner's, stops a second ask of the space sp: made
// within a day under the member list sp has now.
func (sps *Spaces) askStands(a shared.SpaceAsk, sp people.Space) bool {
	return a.Fresh(sps.Content.Shared) && a.Members == membersMark(sp)
}

// asked: asker asked to join sp, of place p, under s: one of its owners
// holds an ask of theirs that stands. A watch file that can't be read
// holds none.
func (sps *Spaces) asked(s *people.Settings, sp people.Space, p place.Place, asker string) bool {
	return slices.ContainsFunc(sps.PlacePeople(s, p).Owners(), func(owner string) bool {
		a, ok := sps.AskIn(owner, askKey(sp.Name, asker))
		return ok && sps.askStands(a, sp)
	})
}

// asksToday: how many spaces asker asked to join within a day under s, as
// their owners hold it.
func (sps *Spaces) asksToday(s *people.Settings, asker string) int {
	n := 0
	for _, name := range s.Spaces().Names() {
		p, ok := managedPlace(name)
		if ok && slices.ContainsFunc(sps.PlacePeople(s, p).Owners(), func(owner string) bool {
			a, ok := sps.AskIn(owner, askKey(name, asker))
			return ok && a.Fresh(sps.Content.Shared)
		}) {
			n++
		}
	}
	return n
}

// AskToJoin: user asks to join the space name. Who may ask
// (listedToBoth) is told nothing but nil:
// each owner under the settings in effect is told once (on Updates, and by
// mail where they have the mail of mentions), unless an ask of theirs
// stands (askStands), user asked askDayMost spaces today, or the owner's
// watch file can't be read or written: the ask isn't kept then, and a mail
// would go out again with each. To anyone else
// ErrNotFound, as for a space that isn't there.
func (sps *Spaces) AskToJoin(user access.Asker, name string) error {
	if !sps.listedToBoth(user, name) {
		return refusal.ErrNotFound
	}
	s := sps.Settings()
	sp, p, listed := sps.listedTo(s, user, name)
	if !listed { // a change since the question above
		return refusal.ErrNotFound
	}
	if sps.asksToday(s, user.Name) >= askDayMost {
		return nil
	}
	ask, key := shared.SpaceAsk{At: sps.Now().Unix(), Members: membersMark(sp)}, askKey(name, user.Name)
	for _, owner := range sps.PlacePeople(s, p).Owners() {
		told := false
		kept := sps.ChangeWatches(owner, func(w *shared.Watched) bool {
			if a, ok := w.Asks[key]; ok && sps.askStands(a, sp) {
				return false
			}
			if w.Asks == nil {
				w.Asks = map[string]shared.SpaceAsk{}
			}
			w.Asks[key], told = ask, true
			return true
		})
		if kept && told && sps.news.Mails(s, owner, "mentioned") {
			sps.askMail(s, owner, user.Name, sp.Title)
		}
	}
	return nil
}

// askMail: the mail that by asks to join the space titled title, to name,
// one of its owners, sent in the background; a failure is logged.
func (sps *Spaces) askMail(s *people.Settings, name, by, title string) {
	var b strings.Builder
	b.WriteString(by + " asks to join the space " + store.OneLine(title) + " on " + store.AppName + ".\n\n")
	b.WriteString("To let them in, add them under Manage… on Spaces")
	if s.BaseURL != "" {
		b.WriteString(":\n  " + s.BaseURL + "/spaces")
	}
	b.WriteString("\n" + news.MailFooter(s, "when someone mentions you, wants you to see a page or asks to join a space of yours"))
	to, subject, body := s.Users[name].Email, by+" asks to join "+store.OneLine(title), b.String()
	go func() {
		if err := sps.SendMail(sps.Cfg.Mail, to, subject, body); err != nil {
			oplog.Logf("mail to %s about an ask to join: %v", name, err)
		}
	}()
}

// ShownAsk: an ask to join as Updates shows it to an owner: who asks, the
// space's name and title, when.
// Open to the doors as a type they show.
//
//zone:door
type ShownAsk struct {
	Key, Asker, Space, Title string
	At                       time.Time
	sps                      *Spaces
}

// Ago: when it was asked, as a row says it ("2 hours ago").
func (a ShownAsk) Ago() string { return a.sps.RelativeTime(a.At) }

// AsksFor: the asks to join that user hasn't marked read, the latest first:
// those within a day, of a space user owns and that is listed to its asker
// still (listedTo), under the settings in effect; so not a
// space ended or no longer listed, nor an asker removed or in it since, and
// nothing for an owner who was demoted since, whose file keeps the entry
// until its day is out. Who owns a space and its title are of one set of
// settings (UnderOneSet).
func (sps *Spaces) AsksFor(user access.Asker) (asks []ShownAsk) {
	sps.UnderOneSet(user, func(*people.Settings) { asks = sps.asksFor(user) })
	return asks
}

// asksFor: AsksFor, once.
func (sps *Spaces) asksFor(user access.Asker) []ShownAsk {
	if user.Name == "" || user.Name == store.Visitor {
		return nil
	}
	var out []ShownAsk
	for key, a := range sps.WatchesOf(user.Name).Asks {
		space, asker, _ := strings.Cut(key, "/")
		if a.Read || !a.Fresh(sps.Content.Shared) || !sps.ownsListed(user.Name, space, asker) {
			continue
		}
		sp, _ := sps.Space(space)
		out = append(out, ShownAsk{Key: key, Asker: asker, Space: space, Title: sp.Title, At: time.Unix(a.At, 0).In(sps.Zone()), sps: sps})
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].At.Equal(out[j].At) {
			return out[i].At.After(out[j].At)
		}
		return out[i].Key < out[j].Key
	})
	return out
}

// ownsListed: owner owns the space name, listed to asker, under the
// settings in effect.
func (sps *Spaces) ownsListed(owner, name, asker string) bool {
	s := sps.Settings()
	if s == nil {
		return false
	}
	_, p, ok := sps.listedTo(s, access.AsUser(asker), name)
	return ok && slices.Contains(sps.PlacePeople(s, p).Owners(), owner)
}

// MarkAsksRead: user's asks keys are read (read) or unread again: Mark read and Mark unread on Updates. A read ask
// is kept: it still stops a second one. An error where it couldn't be
// written (KeepWatches).
func (sps *Spaces) MarkAsksRead(user string, read bool, keys ...string) error {
	return sps.KeepWatches(user, func(w *shared.Watched) bool {
		changed := false
		for key, a := range w.Asks {
			if slices.Contains(keys, key) && a.Read != read {
				a.Read, changed = read, true
				w.Asks[key] = a
			}
		}
		return changed
	})
}
