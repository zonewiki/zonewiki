// The judge of a clone of a space's history (design-9 section 5): who may
// read a store's whole history through git, asked by the door to /git/
// and nowhere else; the one place that decides it.

package access

import (
	"context"
	"io"
	"slices"
	"zonewiki/internal/place"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// CloneVerdict: what the judge says of a clone (clonesStore). The zero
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
// new), said through the catalog as every refusal is; none otherwise.
type CloneAnswer struct {
	Verdict CloneVerdict
	Why     said.Said
}

// clonesStore: may user clone the history of the store key, all its
// commits (design-9 section 5), judged once under one set of settings
// (Asker.Under; those in effect when it wasn't put under any):
//
//  0. the setting clone is off in that set or in the settings in effect
//     (Settings), or there are no settings yet: not there. Reads follow
//     the one snapshot so a request sees one consistent set of members
//     and roles; this switch is checked in both because it is the host's
//     way to stop clones, so turning it off stops new clones once the
//     change is in effect (after the requests running end), even for a
//     request already put under the set from before, and turning it on
//     lets none through that was put under it off;
//  1. the wiki is not on SpaceStores, or is kept in another store
//     (store.OpenerInUse()): not there;
//  2. key is no place's store exactly as spelled (storePlace), user
//     can't sign in (a visitor, no account, a disabled one: AccountGone)
//     or doesn't find the place (Finds; a connection not given it falls
//     out in Member): not there. A space whose file can't be read falls
//     out here too: its list holds no one. Judged by the settings alone,
//     so the store isn't asked of a place user doesn't see, made, listed
//     or absent (design 6e-probe, check F3);
//  3. key is not in the store's own table of repositories (Repositories;
//     an empty table or a refused one holds none): not there;
//  4. user doesn't see the place's tasks (SeesTasksAt): an ended space is
//     closed, in words that say so (said only to who is in it); anything
//     else that stops here is not there;
//  5. else Clones.
//
// It fails closed: whatever can't be read is not there. A private space
// whose file is gone is no one's to PlaceOf, so not there even to its
// user, though their history still shows it (HistoryPlaceOf).
func (ac *Access) clonesStore(user Asker, key storage.StoreKey) CloneAnswer {
	s, now := ac.SettingsUnder(user), ac.Settings()
	user.Under = s
	if s == nil || !s.Clone || now == nil || !now.Clone || ac.Layout() != place.SpaceStores || store.OpenerInUse() != nil {
		return CloneAnswer{}
	}
	p, ok := ac.storePlace(s, key)
	if !ok || AccountGone(s, user.Name) || !ac.Finds(p, user) || !ac.storeListed(key) {
		return CloneAnswer{}
	}
	if !ac.SeesTasksAt(user, p) {
		if s.ClosedIn(p) {
			return CloneAnswer{Verdict: CloneClosed, Why: msgCloneEnded.With()}
		}
		return CloneAnswer{}
	}
	return CloneAnswer{Verdict: Clones}
}

// Clone: a clone's request of the store key, for user: the advertisement
// (pack nil) or the pack for the wants and haves pack holds (at most the
// web's body limit), written to out as git gives it, with how many bytes
// were written and the store's error (store.CloneRefs, ClonePack). The
// store runs only once the judge (clonesStore) says Clones for this user
// and key; for any other answer nothing is read or written, and the door
// answers by it. A pack that can't be read is the error, nothing written.
func (ac *Access) Clone(ctx context.Context, user Asker, key storage.StoreKey, pack io.Reader, out io.Writer) (CloneAnswer, int64, error) {
	ans := ac.clonesStore(user, key)
	if ans.Verdict != Clones {
		return ans, 0, nil
	}
	if pack == nil {
		n, err := ac.CloneRefs(ctx, key, out)
		return ans, n, err
	}
	body, err := io.ReadAll(pack)
	if err != nil {
		return ans, 0, err
	}
	n, err := ac.ClonePack(ctx, key, string(body), out)
	return ans, n, err
}

// storeListed: key is one of the wiki's repositories, as the store's own
// table has it (Repositories), not as a place's folder would make it.
// A table refused (Repositories' error) lists none.
func (ac *Access) storeListed(key storage.StoreKey) bool {
	repos, err := ac.Repositories()
	return err == nil && slices.ContainsFunc(repos, func(r store.Repository) bool { return r.Key == key })
}
