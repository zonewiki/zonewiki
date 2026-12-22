// The history of each of the wiki's stores (a wiki is kept in one, or
// one per space): asked by the rel, the version or the scope a question
// names, never one store's history for the whole wiki's.

package access

import (
	"context"
	"errors"
	"zonewiki/internal/storage"
)

// HistoryKeys: the stores the wiki is kept in now.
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

// HistoryRels: rels (the wiki's) by the store each is kept in, each
// group with its store's history, in the order of the rels' first;
// nowhere those of no one's store, which no history holds. An error
// where a store can't be opened.
func (ac *Access) HistoryRels(rels []string) (groups []HistoryGroup, nowhere []string, err error) {
	at := map[storage.StoreKey]int{}
	for _, rel := range rels {
		key, h, err := ac.HistoryOfRel(rel)
		switch {
		case errors.Is(err, storage.ErrNotExist):
			nowhere = append(nowhere, rel)
			continue
		case err != nil:
			return nil, nil, err
		}
		i, ok := at[key]
		if !ok {
			i = len(groups)
			at[key] = i
			groups = append(groups, HistoryGroup{History: h})
		}
		groups[i].Rels = append(groups[i].Rels, rel)
	}
	return groups, nowhere, nil
}

// HistoryGroup: rels of one store and its history (HistoryRels).
type HistoryGroup struct {
	History storage.History
	Rels    []string
}
