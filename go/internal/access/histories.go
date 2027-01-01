// The history of each of the wiki's stores (a wiki is kept in one, or
// one per space): asked by the rel, the version or the scope a question
// names, never one store's history for the whole wiki's.

package access

import (
	"context"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// PastFolders: the folders of the parts of the wiki whose past user may
// see, for what lists the past (Changes, Deleted Pages): the history is
// asked of these alone, so that a space whose history can't be read is
// never asked for who doesn't see it. They are the parts user sees now
// (seenStores), as nobody reads the past of a place they don't see: a
// private space without its file is no one's, its user's neither. And the
// main space's for who reads the past of the wiki's guide in it alone
// (guideAlone): where its history can't be read, they are refused as its
// members are. Each file is still judged by itself (CanSeeInHistory): a
// folder here says nothing of who reads the rest of it (ReadsStore). On git
// no main where its store isn't made; a store that keeps the wiki whole has
// it always, and its history says nothing of a folder nothing was in. The
// error where the parts, or which are user's, can't be told: never fewer
// folders.
func (ac *Access) PastFolders(user Asker) ([]string, error) {
	if err := ac.placesUnread(user); err != nil {
		return nil, err
	}
	guide := ac.guideAlone(user)
	return ac.storesOf(user, func(p place.Place) bool { return ac.Sees(p, user) || guide && p == place.Everyone() })
}

// guideAlone: of the main space user reads the past of the wiki's guide
// and of nothing else (FindsPast): an admin outside it.
func (ac *Access) guideAlone(user Asker) bool {
	return !ac.Sees(place.Everyone(), user) && ac.FindsPast(ac.PlaceOf(path.Join(place.MainFolder(), GuideSlug)), user)
}

// SeenPartsScope: the parts of the wiki user sees (seenStores), each with
// all its files, for what asks the history what isn't in it yet
// (UncommittedSeen): a part they don't see is never asked. No folder is
// listed for it, unlike SeenScope. To who reads of the main space its guide
// alone (guideAlone) what lies at its top, no folder in it: one that can't
// be opened there isn't told to them. rel: of these the part it lies in
// alone, for what is about that file ("": all of them). The zero Scope for
// who sees none.
func (ac *Access) SeenPartsScope(user Asker, rel string) (storage.Scope, error) {
	folders, err := ac.seenStores(user)
	if err != nil {
		return storage.Scope{}, err
	}
	other := func(folder string) bool { return rel != "" && !strings.HasPrefix(rel, folder+"/") }
	in := storage.Under(slices.DeleteFunc(folders, other)...)
	if main := place.MainFolder(); ac.guideAlone(user) && !other(main) {
		in = in.And(storage.In(main))
	}
	return in, nil
}

// HistoryKeys: the stores the wiki is kept in now, no closed one (EveryPart
// has them too).
func (ac *Access) HistoryKeys() []storage.StoreKey { return ac.wikiPages().Keys() }

// HistoryMarks: HistoryKeys, each with the mark it got when it entered the
// wiki's stores, so that what is kept of a store isn't taken for another's
// made at its key since; an error where the stores can't be told.
func (ac *Access) HistoryMarks() (map[storage.StoreKey]uint64, error) {
	return ac.wikiPages().Marks()
}

// HistoryIn: the history of the store key, its rels the wiki's; an
// error naming key where it can't be opened or is none of the wiki's.
func (ac *Access) HistoryIn(key storage.StoreKey) (storage.History, error) {
	return ac.wikiPages().HistoryOf(key)
}

// HistoryOfRel: the store rel is kept in and its history (its rels the
// wiki's); storage.ErrNotExist where rel is no one's: a page there isn't.
func (ac *Access) HistoryOfRel(rel string) (storage.StoreKey, storage.History, error) {
	return ac.wikiPages().HistoryAt(rel)
}

// HistoryOfVersion: the version text names (the router's Version: a
// token of version form D, its store one of the wiki's, its id in that
// store's form) and that store's history; false for anything else, a
// store unopened too, alike: an unknown version. Of the form alone, and
// nothing judged of who sees it: whether the store has it, its
// ErrNoVersion says; the version's files are judged where it is read.
func (ac *Access) HistoryOfVersion(text string) (storage.VersionAt, storage.History, bool) {
	return ac.wikiPages().Version(text)
}

// HistoriesIn: ask of the history of each store ask.In reaches (its
// folders in any case where ask.Fold, as a store's Log reads them), each
// to answer its part of ask; the first error ends it, naming no store
// but the one of a wiki kept whole.
func (ac *Access) HistoriesIn(ask storage.LogAsk, each func(h storage.History) error) error {
	return ac.wikiPages().EachHistory(ask, func(_ storage.StoreKey, h storage.History) error { return each(h) })
}

// LogOfStores: the whole wiki's log (storage.LogAll), each store's asked and
// merged newest first, each version with its store (the router's
// LogAll). Facts only: who sees which version and file is judged by the
// caller, of each version before anything of it is counted or shown. A
// store that can't be opened or read fails it, naming no store but the
// one of a wiki kept whole: never "nothing there".
func (ac *Access) LogOfStores(ctx context.Context, ask storage.LogAll, see func(storage.VersionAt, storage.Change) bool) error {
	return ac.wikiPages().LogAll(ctx, ask, see)
}
