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

// HistoryOfVersion: the history that has the version v (the router's
// HistoryWith: the one store's; with several, the one store that has
// it), and its store; storage.ErrNoVersion where none does.
func (ac *Access) HistoryOfVersion(ctx context.Context, v storage.Version) (storage.StoreKey, storage.History, error) {
	return ac.wikiPages().HistoryWith(ctx, v)
}

// HistoriesIn: ask of the history of each store in reaches, in any case
// where folded (a LogAsk's Fold), each to answer its part of in; the
// first error ends it, naming no store but the one of a wiki kept whole.
func (ac *Access) HistoriesIn(in storage.Scope, folded bool, ask func(h storage.History) error) error {
	return ac.wikiPages().EachHistory(in, folded, func(_ storage.StoreKey, h storage.History) error { return ask(h) })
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
