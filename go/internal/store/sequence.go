// A change that reaches several of the wiki's stores, landed as a
// sequence (LandSequence): one landing per store and round, cut so that
// a stop between two of them never loses anything (gains before losses),
// each with its own words and a trailer naming the sequence; a landing in
// one store landed as LandWrites lands it.

package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// The kinds of a Sequence: a move of pages, folders, lists or spaces
// (SequenceMove) and of tasks between owners (SequenceTasks), whose parts
// are marked Zone-Move; a tag's rename (SequenceTag) and an undo of
// changes in several stores (SequenceUndo), marked Zone-Step.
const (
	SequenceMove  = "move"
	SequenceTasks = "tasks"
	SequenceTag   = "tag"
	SequenceUndo  = "undo"
)

// The trailer keys of a sequence's parts (sequenceTrailerKey).
const (
	moveTrailerKey = "Zone-Move"
	stepTrailerKey = "Zone-Step"
)

// Sequence: how a landing across stores is said, part by part.
type Sequence struct {
	Kind string // one of the kinds above; another refuses the landing
	// Say: the message of the part in the store key, gains whether it
	// puts any file (else it only removes); it names only rels of key.
	// Not called for a landing in one store.
	Say func(key storage.StoreKey, gains bool) string
	// Tasks: the ids of the tasks a part changes, of its writes' rels,
	// named in its trailers (history.TaskTrailers); nil: none.
	Tasks func(rels []string) []string
}

// SequenceLanded: what LandSequence did: the sequence's id ("" where it
// landed as one) and each part's storage.Landed in the order landed,
// the one that failed last.
type SequenceLanded struct {
	ID    string
	Parts []storage.Landed
}

// Merged: the parts' Landed as one: the first part's Version and
// Parent, every part's Changed, At, Written and Failed, Tells where any
// tells; a single part's as it is.
func (s SequenceLanded) Merged() storage.Landed {
	switch len(s.Parts) {
	case 0:
		return storage.Landed{}
	case 1:
		return s.Parts[0]
	}
	m := storage.Landed{Version: s.Parts[0].Version, Parent: s.Parts[0].Parent, At: map[string]storage.Stamp{}}
	for _, d := range s.Parts {
		m.Changed = append(m.Changed, d.Changed...)
		m.Written = append(m.Written, d.Written...)
		m.Failed = append(m.Failed, d.Failed...)
		m.Tells = m.Tells || d.Tells
		maps.Copy(m.At, d.At)
	}
	return m
}

// LandSequence: l landed, where its rels lie in one store (always with
// OneStore), as LandWrites lands it, l as handed, seq unasked; where
// they lie in several, cut into parts (cutSequence), each landed by
// LandWrites in its order with seq.Say's message and the trailers
// Zone-Move or Zone-Step: <id> (a new id, 16 hex digits naming nothing)
// and its tasks' (seq.Tasks), before its co-writers'. Refused before
// anything is written: an unknown kind, no Say or a part it says
// nothing for, a draft, and what cutSequence refuses. The first part
// that fails ends it with its error; the parts before it stay landed
// (an intent finishing them is a later piece's).
func (st *Store) LandSequence(ctx context.Context, l Landing, seq Sequence) (SequenceLanded, error) {
	if !st.acrossStores(l) {
		d, err := st.LandWrites(ctx, l)
		return SequenceLanded{Parts: []storage.Landed{d}}, err
	}
	key, err := sequenceTrailerKey(seq.Kind)
	switch {
	case err != nil:
		return SequenceLanded{}, err
	case seq.Say == nil:
		return SequenceLanded{}, errors.New("a sequence with no words for its parts: refused, nothing written")
	case l.Draft:
		return SequenceLanded{}, errors.New("a draft across stores: refused, nothing written")
	}
	parts, err := st.cutSequence(l)
	if err != nil {
		return SequenceLanded{}, err
	}
	s := SequenceLanded{ID: newSequenceID()}
	for i := range parts {
		say := seq.Say(parts[i].key, parts[i].gains)
		if strings.TrimSpace(say) == "" {
			return SequenceLanded{}, fmt.Errorf("a sequence's part in the store %q without a message: refused, nothing written", parts[i].key)
		}
		lines := []string{key + ": " + s.ID}
		if seq.Tasks != nil {
			lines = append(lines, history.TaskTrailers(seq.Tasks(partRels(parts[i].l.Writes)))...)
		}
		parts[i].l.Message = history.WithTrailers(say, lines)
	}
	for _, p := range parts {
		d, err := st.LandWrites(ctx, p.l)
		s.Parts = append(s.Parts, d)
		if err != nil {
			return s, err
		}
	}
	return s, nil
}

// acrossStores: l's rels (its Writes', Expects', Paths' and Also's) lie
// in more than one store; false for anything LandWrites answers for
// itself (files on disk alone, a path outside the wiki, a rel in no
// store).
func (st *Store) acrossStores(l Landing) bool {
	if !l.places() {
		return false
	}
	also, err := st.pathRels(l.Message, append(slices.Clip(l.Paths), l.Also...))
	if err != nil {
		return false
	}
	_, err = st.storeFor(storage.Landing{Writes: l.Writes, Expect: l.Expect, Also: also})
	return errors.Is(err, storage.ErrAcrossStores)
}

// sequenceTrailerKey: the trailer key of kind's parts; an error for a
// kind that is none of the four.
func sequenceTrailerKey(kind string) (string, error) {
	switch kind {
	case SequenceMove, SequenceTasks:
		return moveTrailerKey, nil
	case SequenceTag, SequenceUndo:
		return stepTrailerKey, nil
	}
	return "", fmt.Errorf("a sequence of the kind %q: refused, nothing written", kind)
}

// newSequenceID: 16 hex digits from crypto/rand.
func newSequenceID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// seqPart: one landing of a sequence: its store, its round (of
// sequenceRounds), whether it puts any file.
type seqPart struct {
	key   storage.StoreKey
	round int
	gains bool
	l     Landing
}

// cutSequence: l cut into its parts, in the order they land, by the
// store of each rel (storeFor). The Writes are cut into rounds
// (sequenceRounds), and each round into one part per store holding its
// writes in their order, Durable flags kept: the parts that gain first,
// in the order of their first write, then those that only remove. An
// Expect goes to the first part of its store naming its rel (as a
// write's Rel or From), else to its store's first; Paths and Also to
// their store's first part. User, Quiet, AsksNoRoom and Placing go to
// every part (each part places under storage's contract: Placing is
// never held across two). A part with a Body (an upload's bytes) is
// moved first. Refused, nothing written: a write moved From another
// store (ErrAcrossStores: the caller hands its text), Body in two parts
// or in a part of a later round, an Expect, Path or Also of a store
// with no write.
func (st *Store) cutSequence(l Landing) ([]seqPart, error) {
	keys, err := st.writeKeys(l.Writes)
	if err != nil {
		return nil, err
	}
	var parts []seqPart
	for r, round := range sequenceRounds(l.Writes, keys) {
		parts = append(parts, roundParts(l, keys, r, round)...)
	}
	if parts, err = bodyFirst(parts); err != nil {
		return nil, err
	}
	for _, e := range l.Expect {
		p, err := st.partOf(parts, e.Rel, e.Rel)
		if err != nil {
			return nil, err
		}
		p.l.Expect = append(p.l.Expect, e)
	}
	for _, path := range l.Paths {
		p, err := st.pathPart(parts, l.Message, path)
		if err != nil {
			return nil, err
		}
		p.l.Paths = append(p.l.Paths, path)
	}
	for _, path := range l.Also {
		p, err := st.pathPart(parts, l.Message, path)
		if err != nil {
			return nil, err
		}
		p.l.Also = append(p.l.Also, path)
	}
	return parts, nil
}

// keyOf: the store rel lies in (storeFor of rel alone).
func (st *Store) keyOf(rel string) (storage.StoreKey, error) {
	return st.storeFor(storage.Landing{Also: []string{rel}})
}

// writeKeys: the store of each of ws; refused, the wiki's refusal
// across stores (ErrAcrossStores), where one moves From another store.
func (st *Store) writeKeys(ws []storage.Write) ([]storage.StoreKey, error) {
	keys := make([]storage.StoreKey, len(ws))
	for i, w := range ws {
		k, err := st.keyOf(w.Rel)
		if err != nil {
			return nil, err
		}
		if w.From != "" {
			from, err := st.keyOf(w.From)
			if err != nil {
				return nil, err
			}
			if from != k {
				return nil, pagefiles.AcrossStores(fmt.Errorf("%q moved from %q of the store %q: %w", w.Rel, w.From, from, storage.ErrAcrossStores))
			}
		}
		keys[i] = k
	}
	return keys, nil
}

// pathPart: the part of path's store (partOf, naming no rel), path one
// of a Landing with message.
func (st *Store) pathPart(parts []seqPart, message, path string) (*seqPart, error) {
	rels, err := st.pathRels(message, []string{path})
	if err != nil {
		return nil, err
	}
	return st.partOf(parts, rels[0], "")
}

// partOf: the first of parts in the store of of that writes rel (as a
// write's Rel or From), else the first of that store; an error where
// the store has none.
func (st *Store) partOf(parts []seqPart, of, rel string) (*seqPart, error) {
	key, err := st.keyOf(of)
	if err != nil {
		return nil, err
	}
	names := func(w storage.Write) bool { return rel != "" && (w.Rel == rel || w.From == rel) }
	var p *seqPart
	for i := range parts {
		switch {
		case parts[i].key != key:
		case slices.ContainsFunc(parts[i].l.Writes, names):
			return &parts[i], nil
		case p == nil:
			p = &parts[i]
		}
	}
	if p == nil {
		return nil, fmt.Errorf("%q is of the store %q, which the sequence writes nothing in: refused, nothing written", of, key)
	}
	return p, nil
}

// sequenceRounds: ws, each of the store keys[i], cut into rounds, as
// [from, to) of ws: at every barrier (storage.Write.Durable: the writes
// up to it on disk before any after it is placed), but that a run of
// segments all of one store stays one round, whose part keeps the
// barriers within it. So every write of a round is in place, in every
// store, before a write of the next is placed: a task landing's gains
// in all stores before its losses in any.
func sequenceRounds(ws []storage.Write, keys []storage.StoreKey) [][2]int {
	oneStore := func(r [2]int) bool {
		return !slices.ContainsFunc(keys[r[0]:r[1]], func(k storage.StoreKey) bool { return k != keys[r[0]] })
	}
	var rounds [][2]int
	from := 0
	for i, w := range ws {
		if !w.Durable && i < len(ws)-1 {
			continue
		}
		seg := [2]int{from, i + 1}
		from = i + 1
		if n := len(rounds); n > 0 && oneStore(rounds[n-1]) && oneStore(seg) && keys[rounds[n-1][0]] == keys[seg[0]] {
			rounds[n-1][1] = seg[1]
			continue
		}
		rounds = append(rounds, seg)
	}
	return rounds
}

// roundParts: the parts of round r, l.Writes[round[0]:round[1]]: one
// per store in the order of its first write, those that gain (a write
// that Puts) before those that only remove.
func roundParts(l Landing, keys []storage.StoreKey, r int, round [2]int) []seqPart {
	var parts []seqPart
	for i := round[0]; i < round[1]; i++ {
		at := slices.IndexFunc(parts, func(p seqPart) bool { return p.key == keys[i] })
		if at < 0 {
			at = len(parts)
			parts = append(parts, seqPart{key: keys[i], round: r, l: Landing{User: l.User, Quiet: l.Quiet, AsksNoRoom: l.AsksNoRoom, Placing: l.Placing}})
		}
		w := l.Writes[i]
		parts[at].l.Writes = append(parts[at].l.Writes, w)
		parts[at].gains = parts[at].gains || w.Puts()
	}
	slices.SortStableFunc(parts, func(a, b seqPart) int {
		switch {
		case a.gains == b.gains:
			return 0
		case a.gains:
			return -1
		}
		return 1
	})
	return parts
}

// bodyFirst: parts with the one holding a Body (an upload's bytes, which
// a stop after the first part can't record) moved first; refused where
// two hold one, or the one is of a later round than the first (its
// writes wait for the round before).
func bodyFirst(parts []seqPart) ([]seqPart, error) {
	at := -1
	for i, p := range parts {
		if !slices.ContainsFunc(p.l.Writes, func(w storage.Write) bool { return w.Body != nil }) {
			continue
		}
		if at >= 0 {
			return nil, errors.New("an upload's bytes in two stores' parts of a sequence: refused, nothing written")
		}
		at = i
	}
	switch {
	case at <= 0:
		return parts, nil
	case parts[at].round > 0:
		return nil, errors.New("an upload's bytes in a later round of a sequence: refused, nothing written")
	}
	return slices.Concat(parts[at:at+1], parts[:at], parts[at+1:]), nil
}

// partRels: the rels ws write, each once, in their order.
func partRels(ws []storage.Write) []string {
	var rels []string
	for _, w := range ws {
		if !slices.Contains(rels, w.Rel) {
			rels = append(rels, w.Rel)
		}
	}
	return rels
}
