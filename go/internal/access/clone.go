// The judge of a clone of a space's history (design-9 section 5): who may
// read a store's whole history through git, asked by the door to /git/
// and nowhere else; the one place that decides it.

package access

import (
	"slices"
	"zonewiki/internal/place"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// CloneVerdict: what the judge says of a clone (ClonesStore). The zero
// value is CloneNotThere, so an answer not filled in clones nothing.
type CloneVerdict int

const (
	// CloneNotThere: there is no such store for the asker; the door answers
	// as for a path that is no route, so it tells nothing.
	CloneNotThere CloneVerdict = iota
	// CloneClosed: the asker is in the space, but its history isn't cloned
	// now; the door tells them why (CloneAnswer.Why).
	CloneClosed
	// Clones: the asker reads the store's whole history.
	Clones
)

// CloneAnswer: the judge's answer, and for CloneClosed the words the
// asker is told (said only to who is in the space, so they tell nothing
// new); "" otherwise.
type CloneAnswer struct {
	Verdict CloneVerdict
	Why     said.Message
}

// ClonesStore: may user clone the history of the store key, all its
// commits (design-9 section 5), judged once under one set of settings
// (Asker.Under; those in effect when it wasn't put under any):
//
//  0. the setting clone is off in that set or in the settings in effect
//     (Settings), or there are no settings yet: not there. Reads follow
//     the one snapshot so a request sees one consistent set of members
//     and roles; this switch is checked in both because it is the host's
//     way to stop clones, so turning it off stops new clones at once,
//     even for a request already put under the set from before, and
//     turning it on lets none through that was put under it off;
//  1. the wiki is not on SpaceStores, or is kept in another store
//     (store.OpenerInUse()): not there;
//  2. key is not in the store's own table of repositories (Repositories;
//     an empty table holds none), or no place's store exactly as spelled
//     (storePlace): not there;
//  3. user can't sign in (a visitor, no account, a disabled one:
//     AccountGone) or doesn't find the place (Finds; a connection not
//     given it falls out in Member). A space whose file can't be read
//     falls out here too: its list holds no one;
//  4. user doesn't see the place's tasks (SeesTasksAt): an ended space is
//     closed, in words that say so (said only to who is in it); anything
//     else that stops here is not there;
//  5. else Clones.
//
// It fails closed: whatever can't be read is not there. A private space
// whose file is gone is no one's to PlaceOf, so not there even to its
// user, though their history still shows it (HistoryPlaceOf).
func (ac *Access) ClonesStore(user Asker, key storage.StoreKey) CloneAnswer {
	s := ac.SettingsUnder(user)
	user.Under = s
	if s == nil || !s.Clone || !ac.cloneOnNow() || ac.Layout() != place.SpaceStores || store.OpenerInUse() != nil || !ac.storeListed(key) {
		return CloneAnswer{}
	}
	p, ok := ac.storePlace(s, key)
	if !ok || AccountGone(s, user.Name) || !ac.Finds(p, user) {
		return CloneAnswer{}
	}
	if !ac.SeesTasksAt(user, p) {
		if s.ClosedIn(p) {
			return CloneAnswer{Verdict: CloneClosed, Why: msgCloneEnded}
		}
		return CloneAnswer{}
	}
	return CloneAnswer{Verdict: Clones}
}

// cloneOnNow: the setting clone is on in the settings in effect; the one
// thing ClonesStore asks of them beside the asker's set (step 0), kept
// apart so the judge itself reads the settings through SettingsUnder alone
// (TestAWriteIsAskedUnderTheNewestSettingsToo).
func (ac *Access) cloneOnNow() bool {
	now := ac.Settings()
	return now != nil && now.Clone
}

// storeListed: key is one of the wiki's repositories, as the store's own
// table has it (Repositories), not as a place's folder would make it.
func (ac *Access) storeListed(key storage.StoreKey) bool {
	return slices.ContainsFunc(ac.Repositories(), func(r store.Repository) bool { return r.Key == key })
}
