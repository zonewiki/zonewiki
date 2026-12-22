// Which versions are a space's own, in a store that keeps the wiki whole
// (SQLite): Share… and Make private leave a space's past at the key it
// left, and a private space's key can be used again, so a name alone
// doesn't say whose a version is. Each such move records a boundary
// (storage.SpaceBoundary); the walk over them, from now back
// (SpacePast), gives the stretches in which the space lay at one key or
// the other. On git a space's history goes along with its folder, and
// nothing here answers.
//
// A caller that acts on the answer holds the locks that keep a space's
// move out (CommitMu); boundaries that can't be read are an error, never
// "none".

package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"zonewiki/internal/storage"
)

// SpaceStretch: the versions in which a space lay at Key: those made
// after After ("": from the first) and before Before ("": up to now),
// neither of the two among them.
type SpaceStretch struct {
	Key           storage.StoreKey
	After, Before storage.Version
}

// SpacePast: where the past of a space lies (Store.SpacePast).
type SpacePast struct {
	// Stretches: the newest first, the first at the key asked.
	Stretches []SpaceStretch
	// Passed: the boundaries that end them, the newest first: versions
	// of this space's too, in no stretch.
	Passed []storage.SpaceBoundary
	// Left: where the space that was at the key before went, where the
	// newest boundary leaves it ("": none did). The stretch then begins
	// after that boundary, and the past of the space that left is
	// SpacePast of Left: never read as no past.
	Left storage.StoreKey
}

// SpacePast: the past of the space now at key; an error where the
// boundaries can't be read, and on git, which records none.
func (st *Store) SpacePast(key storage.StoreKey) (SpacePast, error) {
	bs, err := st.spaceBoundaries()
	if err != nil {
		return SpacePast{}, err
	}
	return spacePastOf(bs, key), nil
}

// spacePastOf: SpacePast by the boundaries bs, the newest first. Where
// the newest naming key leaves it, whatever is there now began after it.
// Else the space arrived by it, and lay at the other key before; so on
// back to the first version. From that arrival on every older boundary
// naming the key the walk is at is this space's, as a shared name is
// never given to another: one that leaves that key, though the space is
// there later, means its way back was lost in a power cut or the move
// landed twice, and the walk goes on at the same key.
func spacePastOf(bs []storage.SpaceBoundary, key storage.StoreKey) SpacePast {
	if b, ok := newestBoundary(bs, key); ok && b.Old == key {
		return SpacePast{Stretches: []SpaceStretch{{Key: key, After: b.Version}}, Left: b.New}
	}
	var p SpacePast
	var before storage.Version
	for _, b := range bs {
		if b.Old != key && b.New != key {
			continue
		}
		p.Stretches = append(p.Stretches, SpaceStretch{Key: key, After: b.Version, Before: before})
		p.Passed = append(p.Passed, b)
		before = b.Version
		if b.New == key {
			key = b.Old
		}
	}
	p.Stretches = append(p.Stretches, SpaceStretch{Key: key, Before: before})
	return p
}

// newestBoundary: the newest of bs (the newest first) that names key as
// its old or its new; false where none does.
func newestBoundary(bs []storage.SpaceBoundary, key storage.StoreKey) (storage.SpaceBoundary, bool) {
	i := slices.IndexFunc(bs, func(b storage.SpaceBoundary) bool { return b.Old == key || b.New == key })
	if i < 0 {
		return storage.SpaceBoundary{}, false
	}
	return bs[i], true
}

// SpaceMovedAt: whether a space's move left key or came to it, by the
// boundaries (a move of a space that held nothing leaves no other trace
// of its name); an error where they can't be read, for the caller to
// count as yes. On git, which records none, false.
func (st *Store) SpaceMovedAt(key storage.StoreKey) (bool, error) {
	if openStore == nil {
		return false, nil
	}
	bs, err := st.spaceBoundaries()
	if err != nil {
		return false, err
	}
	_, named := newestBoundary(bs, key)
	return named, nil
}

// spaceLanded: whether the newest boundary naming old is its move to new;
// an error where the boundaries can't be read.
func (st *Store) spaceLanded(old, new storage.StoreKey) (bool, error) {
	bs, err := st.spaceBoundaries()
	if err != nil {
		return false, err
	}
	b, ok := newestBoundary(bs, old)
	return ok && b.SpaceMove == storage.SpaceMove{Old: old, New: new}, nil
}

// spaceBoundaries: every boundary of the store that keeps the wiki whole,
// the newest first; an error where it isn't open, records none, or can't
// read them all.
func (st *Store) spaceBoundaries() ([]storage.SpaceBoundary, error) {
	s, ok := st.pagesOpened()
	if !ok {
		return nil, errors.New("no store that keeps the wiki whole is open: a space's recorded moves can't be read")
	}
	m, ok := storage.SpaceMoverOf(s)
	if !ok {
		return nil, errors.New("the pages' store records no moves of spaces: which past is a space's can't be told")
	}
	bs, err := m.SpaceMoves(context.Background())
	if err != nil {
		return nil, fmt.Errorf("the recorded moves of spaces can't be read: %w", err)
	}
	return bs, nil
}
