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

package wiki

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"
	"time"
)

// SpaceAsk: an ask to join a space, at an owner's (Watched.Asks): when,
// the space's member list then (membersMark), and whether the owner marked
// it read on Updates (it still stops a second ask).
type SpaceAsk struct {
	At      int64  `json:"at"`
	Members string `json:"members"`
	Read    bool   `json:"read,omitempty"`
}

// askKept: how long an ask is kept, shown and stops a second one.
const askKept = 24 * time.Hour

// askDayMost: how many spaces one person asks to join a day, so that no
// one fills owners' Updates.
const askDayMost = 10

// askKey: an ask in an owner's watch file: the space and who asks.
func askKey(space, asker string) string { return space + "/" + asker }

// fresh: the ask was made within askKept.
func (a SpaceAsk) fresh(wk *Wiki) bool {
	return wk.Now().Unix()-a.At < int64(askKept/time.Second)
}

// membersMark: the space's member list as a short digest: an ask made under
// another list stops no second one.
func membersMark(sp Space) string {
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
func (wk *Wiki) listedTo(s *Settings, user Asker, name string) (Space, Place, bool) {
	k := s.spaces.space(name)
	p, placed := managedPlace(name)
	if k == nil || !placed || !s.ListedSpaces || accountGone(s, user.Name) || s.IsAdmin(user.Name) {
		return Space{}, Place{}, false
	}
	user.Under = s
	sp := k.Space
	return sp, p, sp.Listed && !sp.Ended && !sp.Archived && sp.Broken == "" && !p.Sees(wk, user)
}

// listedToBoth: listedTo under the settings in effect and the newest.
func (wk *Wiki) listedToBoth(user Asker, name string) bool {
	now, latest := wk.Settings(), wk.LatestSettings()
	if now == nil || latest == nil {
		return false
	}
	_, _, a := wk.listedTo(now, user, name)
	_, _, b := wk.listedTo(latest, user, name)
	return a && b
}

// askIn: the ask key at owner's, if their file holds one.
func (wk *Wiki) askIn(owner, key string) (SpaceAsk, bool) {
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	wk.loadWatches()
	if w := wk.watchStore.by[owner]; w != nil {
		a, ok := w.Asks[key]
		return a, ok
	}
	return SpaceAsk{}, false
}

// watchUnread: owner's watch file is there and can't be read.
func (wk *Wiki) watchUnread(owner string) bool {
	wk.watchStore.Lock()
	defer wk.watchStore.Unlock()
	wk.loadWatches()
	return wk.watchStore.unread[owner]
}

// askStands: a, at an owner's, stops a second ask of the space sp: made
// within a day under the member list sp has now.
func (wk *Wiki) askStands(a SpaceAsk, sp Space) bool {
	return a.fresh(wk) && a.Members == membersMark(sp)
}

// asked: asker asked to join sp, of place p, under s: one of its owners
// holds an ask of theirs that stands. A watch file that can't be read
// holds none.
func (wk *Wiki) asked(s *Settings, sp Space, p Place, asker string) bool {
	return slices.ContainsFunc(wk.placePeople(s, p).owners, func(owner string) bool {
		a, ok := wk.askIn(owner, askKey(sp.Name, asker))
		return ok && wk.askStands(a, sp)
	})
}

// asksToday: how many spaces asker asked to join within a day under s, as
// their owners hold it.
func (wk *Wiki) asksToday(s *Settings, asker string) int {
	n := 0
	for _, name := range s.spaces.names() {
		p, ok := managedPlace(name)
		if ok && slices.ContainsFunc(wk.placePeople(s, p).owners, func(owner string) bool {
			a, ok := wk.askIn(owner, askKey(name, asker))
			return ok && a.fresh(wk)
		}) {
			n++
		}
	}
	return n
}

// AskToJoin: user asks to join the space name. Who may ask (listedTo,
// under the settings in effect and the newest) is told nothing but nil:
// each owner under the newest settings is told once (on Updates, and by
// mail where they have the mail of mentions), unless an ask of theirs
// stands (askStands), user asked askDayMost spaces today, or the owner's
// watch file can't be read, which is never written over. To anyone else
// ErrNotFound, as for a space that isn't there.
func (wk *Wiki) AskToJoin(user Asker, name string) error {
	if !wk.listedToBoth(user, name) {
		return ErrNotFound
	}
	s := wk.LatestSettings()
	sp, p, _ := wk.listedTo(s, user, name)
	if wk.asksToday(s, user.Name) >= askDayMost {
		return nil
	}
	ask, key := SpaceAsk{At: wk.Now().Unix(), Members: membersMark(sp)}, askKey(name, user.Name)
	for _, owner := range wk.placePeople(s, p).owners {
		if wk.watchUnread(owner) {
			continue
		}
		told := false
		wk.changeWatches(owner, func(w *Watched) bool {
			if a, ok := w.Asks[key]; ok && wk.askStands(a, sp) {
				return false
			}
			if w.Asks == nil {
				w.Asks = map[string]SpaceAsk{}
			}
			w.Asks[key], told = ask, true
			return true
		})
		if told && wk.mails(s, owner, "mentioned") {
			wk.askMail(s, owner, user.Name, sp.Title)
		}
	}
	return nil
}

// askMail: the mail that by asks to join the space titled title, to name,
// one of its owners, sent in the background; a failure is logged.
func (wk *Wiki) askMail(s *Settings, name, by, title string) {
	var b strings.Builder
	b.WriteString(by + " asks to join the space " + oneLine(title) + " on " + AppName + ".\n\n")
	b.WriteString("To let them in, add them under Manage… on Spaces")
	if s.BaseURL != "" {
		b.WriteString(":\n  " + s.BaseURL + "/spaces")
	}
	b.WriteString("\n" + mailFooter(s, "when someone mentions you, wants you to see a page or asks to join a space of yours"))
	to, subject, body := s.Users[name].Email, by+" asks to join "+oneLine(title), b.String()
	go func() {
		if err := wk.SendMail(wk.Cfg.Mail, to, subject, body); err != nil {
			Logf("mail to %s about an ask to join: %v", name, err)
		}
	}()
}

// ShownAsk: an ask to join as Updates shows it to an owner: who asks, the
// space's name and title, when.
type ShownAsk struct {
	Key, Asker, Space, Title string
	At                       time.Time
	wk                       *Wiki
}

// Ago: when it was asked, as a row says it ("2 hours ago").
func (a ShownAsk) Ago() string { return a.wk.RelativeTime(a.At) }

// AsksFor: the asks to join that user hasn't marked read, the latest first:
// those within a day, of a space user owns and that is listed to its asker
// still (listedTo), under the settings in effect and the newest; so not a
// space ended or no longer listed, nor an asker removed or in it since, and
// nothing for an owner who was demoted since, whose file keeps the entry
// until its day is out.
func (wk *Wiki) AsksFor(user Asker) []ShownAsk {
	if user.Name == "" || user.Name == Visitor {
		return nil
	}
	var out []ShownAsk
	for key, a := range wk.WatchesOf(user.Name).Asks {
		space, asker, _ := strings.Cut(key, "/")
		if a.Read || !a.fresh(wk) || !wk.ownsListed(user.Name, space, asker) {
			continue
		}
		sp, _ := wk.Space(space)
		out = append(out, ShownAsk{Key: key, Asker: asker, Space: space, Title: sp.Title, At: time.Unix(a.At, 0).In(wk.Zone()), wk: wk})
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
// settings in effect and the newest.
func (wk *Wiki) ownsListed(owner, name, asker string) bool {
	for _, s := range []*Settings{wk.Settings(), wk.LatestSettings()} {
		if s == nil {
			return false
		}
		_, p, ok := wk.listedTo(s, AsUser(asker), name)
		if !ok || !slices.Contains(wk.placePeople(s, p).owners, owner) {
			return false
		}
	}
	return true
}

// MarkAsksRead: user's asks keys are read (read) or unread again, all of
// them with none named: Mark read and Mark unread on Updates. A read ask
// is kept: it still stops a second one.
func (wk *Wiki) MarkAsksRead(user string, read bool, keys ...string) {
	wk.changeWatches(user, func(w *Watched) bool {
		changed := false
		for key, a := range w.Asks {
			if (len(keys) == 0 || slices.Contains(keys, key)) && a.Read != read {
				a.Read, changed = read, true
				w.Asks[key] = a
			}
		}
		return changed
	})
}
