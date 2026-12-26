// The open sequences, for the admin page's notice (design-4, open
// point 8 (b)): the intents left in .zone/sequences that no sequence of
// this run is landing now: a part left (a file changed meanwhile, or its
// store no longer the wiki's: never tried again, kept for an admin) or
// one the start couldn't tell or finish (kept, tried again at each
// start), each as its files say.

package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// OpenSequence: an intent in .zone/sequences: its id (its folder's
// name), kind and when it was made, and each part in order; Unreadable
// where its intent or a part file can't be read or isn't of a format
// known: nothing of it is known but its id.
// Open to the doors as a type they are handed or fill.
//
//zone:door
type OpenSequence struct {
	ID, Kind, At string
	Unreadable   bool
	Parts        []OpenPart
	Back         []string        // intentFile.Back: never shown
	Copies       map[string]bool // intentFile.Copies: never shown
	// Erase, Stage: a space's intent's (SequenceSpace, no parts): the key
	// of the space being deleted for good and the stage reached; KeyTaken: something is at that key beside or after the
	// folder being deleted, which Zonewiki never touches, so the
	// deletion waits (eraseKeyTaken; also where it can't be told).
	Erase    string
	Stage    string
	KeyTaken bool
	// Lost: its intent.json is gone and a deleted space's folder is still in
	// it (LostErasures alone gives one): no start finishes it.
	Lost bool
}

// LostErasures: the folders of .zone/sequences without an intent.json that
// still hold the folder of a space deleted for good, by id: what
// OpenSequences passes over, for the admin page to show.
func (st *Store) LostErasures() (lost []OpenSequence, err error) {
	entries, err := st.sequenceEntries()
	if err != nil {
		return nil, err
	}
	for e := range entries {
		if !errors.Is(e.err, errNoIntent) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(e.in.dir, erasedSpaceDir)); err == nil {
			lost = append(lost, OpenSequence{ID: e.id, Lost: true})
		}
	}
	return lost, nil
}

// OpenPart: a part of an open sequence: its store, its state as
// intent.json notes it ("pending", "landed", "written" or "left") and
// the files it names (partFile.rels), each once, sorted; Why: the
// reason noted with it (intentPart.Why), "" none; Unseen: how
// many of them a reader's narrowing left out of Rels
// (access.OpenSequencesSeen), 0 as listed here; Kept: pending, but
// behind a gain left or a part of a state not known, where the start
// stops its walk (toJudge): never tried, kept for an admin. Message and
// Texts: its message (trailers and all) and the texts its writes put,
// as recorded (what it moved: access.openTaskMoves); never shown. Gone:
// a start found its task file gone, not on purpose (goneGain), or its
// history without it: said to SettleCopies alone, false as listed here.
// Open to the doors as a type they are handed or fill.
//
//zone:door
type OpenPart struct {
	Store   string
	State   string
	Rels    []string
	Why     string
	Unseen  int
	Kept    bool
	Message string
	Texts   []string
	Gone    bool
}

// Stuck: whether o has a part the start won't land by itself: left, of
// a state not known, or Kept.
func (o OpenSequence) Stuck() bool {
	return slices.ContainsFunc(o.Parts, func(p OpenPart) bool { return p.Kept || p.State == partLeft || !knownState(p.State) })
}

// knownState: whether state is one a part of an intent can be in.
func knownState(state string) bool {
	return slices.Contains([]string{partPending, partLanded, partWritten, partLeft}, state)
}

// Placed: whether p is in place (landed, or written without a version).
func (p OpenPart) Placed() bool { return intentPart{State: p.State}.placed() }

// Pending: whether the start may still land p: pending, not Kept.
func (p OpenPart) Pending() bool { return p.State == partPending && !p.Kept }

// Left: whether p is left (never tried again, for an admin).
func (p OpenPart) Left() bool { return p.State == partLeft }

// Left: whether a part of o is left (never tried again, for an admin).
func (o OpenSequence) Left() bool {
	return slices.ContainsFunc(o.Parts, OpenPart.Left)
}

// OpenSequences: the intents in .zone/sequences in the order of their
// ids, but those a sequence of this run is landing now (liveSequences)
// and folders without intent.json (nothing landed, or ended: the start
// removes them); none where the folder isn't there. An error wrapping
// storage.ErrSequenceUnread where it is there and can't be listed: never
// read as "none".
// Open to main, whose commands ask whether they may go on: no page.
//
//zone:door main
func (st *Store) OpenSequences() ([]OpenSequence, error) {
	entries, err := st.sequenceEntries()
	if err != nil {
		return nil, fmt.Errorf("the open sequences in %s can't be listed: %w: %w", st.StatePath(sequencesFolder), err, storage.ErrSequenceUnread)
	}
	var open []OpenSequence
	for e := range entries {
		switch {
		case e.live || errors.Is(e.err, errNoIntent):
		case e.err != nil:
			open = append(open, OpenSequence{ID: e.id, Unreadable: true})
		case e.in.space != nil:
			open = append(open, st.openSpace(e.in))
		default:
			open = append(open, openOf(e.in, e.files))
		}
	}
	return open, nil
}

// OpenSequenceRels: every file the open sequences name in the parts not in
// place that may be yet, which may be half of a change, for a start to
// leave uncommitted (the tasks' CommitLeftTaskFiles); an error
// where they can't be listed or one can't be read: never "none open".
func (st *Store) OpenSequenceRels() (map[string]bool, error) {
	open, err := st.OpenSequences()
	if err != nil {
		return nil, err
	}
	rels := map[string]bool{}
	for _, o := range open {
		if o.Unreadable {
			return nil, fmt.Errorf("the open sequence %s can't be read", o.ID)
		}
		for _, p := range o.Parts {
			if p.Placed() || p.Left() {
				continue
			}
			for _, rel := range p.Rels {
				rels[rel] = true
			}
		}
	}
	return rels, nil
}

// openOf: the intent in, of the parts files, as OpenSequences lists it.
func openOf(in *sequenceIntent, files []partFile) OpenSequence {
	o := OpenSequence{ID: filepath.Base(in.dir), Kind: in.f.Kind, At: in.f.At, Back: in.f.Back, Copies: in.f.Copies}
	stopped := false
	for i, p := range in.f.Parts {
		o.Parts = append(o.Parts, OpenPart{Store: string(p.Store), State: p.State, Why: p.Why, Kept: stopped && p.State == partPending, Rels: slices.Compact(slices.Sorted(slices.Values(files[i].rels()))), Message: files[i].Message, Texts: files[i].texts()})
		stopped = stopped || p.State == partLeft && !files[i].loses() || !knownState(p.State)
	}
	return o
}

// openSpace: the space's intent in as OpenSequences lists it: the key
// deleted for good and whether something is there.
func (st *Store) openSpace(in *sequenceIntent) OpenSequence {
	f := in.space
	taken, err := st.eraseKeyTaken(in)
	return OpenSequence{ID: f.ID, Kind: f.Kind, At: f.At, Stage: f.Stage, Erase: string(f.Key), KeyTaken: taken || err != nil}
}

// GiveBack: the tasks ids noted in the open sequence id's intent as put
// back (given) into the file its loss was to take them from (Back), or
// no longer (not given: the write that put them back was refused
// whole); an error, nothing noted, where the intent can't be read or
// written, or is one being landed now. The caller holds the task
// files' lock, under which every task sequence lands and the start
// finishes them, so no one else writes the intent meanwhile.
func (st *Store) GiveBack(id string, ids []string, given bool) error {
	if st.sequenceLive(id) || id == "" || filepath.Base(id) != id {
		return fmt.Errorf("the sequence %q isn't an open one", id)
	}
	path := filepath.Join(st.StatePath(sequencesFolder), id, "intent.json")
	var f intentFile
	if err := readJSON(path, &f); err != nil {
		return fmt.Errorf("the sequence %s's intent can't be read: %w", id, err)
	}
	back := slices.DeleteFunc(f.Back, func(b string) bool { return slices.Contains(ids, b) })
	if given {
		back = append(back, ids...)
	}
	f.Back = back
	if err := writeJSONDurable(path, f); err != nil {
		return fmt.Errorf("the sequence %s's intent can't be written: %w", id, err)
	}
	return nil
}

// CloseGivenBack: the open sequence id's intent removed, without a
// pairing, where none of its parts is pending (each in place or left)
// and a later landing took over the files it left, hiding nothing any
// more (its caller's to tell, under the task files' lock: the task
// store's closeGivenBack): nothing of it is left to land or to hide, and
// the files its left parts were to take away are the tasks' again, no
// admin's to remove; logged. An error, the intent kept, where
// it can't be read or removed, is being landed, or a part is pending;
// one too where only its folder can't be removed (remove).
func (st *Store) CloseGivenBack(id string) error {
	if st.sequenceLive(id) || id == "" || filepath.Base(id) != id {
		return fmt.Errorf("the sequence %q isn't an open one", id)
	}
	in, _, err := readSequence(st.Cfg.Data, filepath.Join(st.StatePath(sequencesFolder), id))
	if err != nil {
		return fmt.Errorf("the sequence %s's intent can't be read: %w", id, err)
	}
	if in.space != nil {
		return fmt.Errorf("the sequence %s is a space's deletion, no move of tasks", id)
	}
	if slices.ContainsFunc(in.f.Parts, func(p intentPart) bool { return !p.placed() && p.State != partLeft }) {
		return fmt.Errorf("the sequence %s has a part still to land", id)
	}
	if err := in.remove(); err != nil {
		return fmt.Errorf("the sequence %s isn't removed: %w", id, err)
	}
	oplog.Logf("a change across stores, %s: its files taken over by a move back, its intent closed", id)
	return nil
}

// liveSequences: the ids of the sequences LandSequence is landing now,
// whose intents OpenSequences doesn't list (they are not left open, only
// not done yet); its own lock.
type liveSequences struct {
	mu  sync.Mutex
	ids map[string]bool
}

// sequenceLanding: the sequence id noted as landing now (on) or done.
func (st *Store) sequenceLanding(id string, on bool) {
	st.live.mu.Lock()
	defer st.live.mu.Unlock()
	if !on {
		delete(st.live.ids, id)
		return
	}
	if st.live.ids == nil {
		st.live.ids = map[string]bool{}
	}
	st.live.ids[id] = true
}

// sequenceLive: whether the sequence id is landing now.
func (st *Store) sequenceLive(id string) bool {
	st.live.mu.Lock()
	defer st.live.mu.Unlock()
	return st.live.ids[id]
}
