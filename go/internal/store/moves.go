// A move's pairing: which version in which store a move across stores
// (LandSequence of a Sequence with Pairs) left at the old names and
// which at the new, and the old and new rels, so that history can tell
// a reader who sees both sides where a page went or came from. The
// commit holds only its id (the Zone-Move trailer); the pairing is
// .zone/moves/<id>.json, written once, after the move's last part
// (step 7), and kept for good. A pairing that is missing, can't be read
// or doesn't parse is "no pair", as is one that doesn't name the
// commit's store and version: a made-up id says nothing.

package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// movesFolder: the folder in .zone of the moves' pairings.
const movesFolder = "moves"

// movePairingsMost: how many pairings the cache holds; past that it
// starts again.
const movePairingsMost = 256

// MovePairing: a move's pairing file, <id>.json.
// Read by the layers that decide who is shown which side, not by a door.
type MovePairing struct {
	ID    string      `json:"id"`
	At    string      `json:"at"`   // when the move began (its intent's at, RFC 3339)
	User  string      `json:"user"` // who moved
	From  MoveSide    `json:"from"` // the store of the old names, its version that took them away
	To    MoveSide    `json:"to"`   // the store of the new names, its version that made them
	Pairs [][2]string `json:"pairs"`
}

// MoveSide: one side of a move: its store, and the version of the part
// there ("" where that part is in place without one:
// storage.ErrNotCommitted).
type MoveSide struct {
	Store   storage.StoreKey `json:"store"`
	Version storage.Version  `json:"version"`
}

// movePairings: the pairings read, by file path; only those found (one
// missing may yet be written).
type movePairings struct {
	sync.Mutex
	by map[string]MovePairing
}

// MovePairingOf: the pairing of the move id whose part in the store key
// is version (a commit whose mark names id: history.CommitMark.Move),
// for either side of it, the old names' and the new: found where id is
// one (history.SequenceIDOf), its file reads and parses, names id, and
// key and version are its From's or its To's (holds). False for
// anything else, never an error: a pairing that can't be read is no pair
// for showing, never a pair. Nothing in it is a reader's to be told
// as it is: who may read which side's names is the caller's to ask.
func (st *Store) MovePairingOf(key storage.StoreKey, version storage.Version, id string) (MovePairing, bool) {
	if id == "" || history.SequenceIDOf(id) != id || version == "" {
		return MovePairing{}, false
	}
	p, ok := st.readMovePairing(st.StatePath(movesFolder, id+".json"))
	if !ok || p.ID != id || !p.From.holds(key, version) && !p.To.holds(key, version) {
		return MovePairing{}, false
	}
	return p, true
}

// holds: the side's part is the version of the store key: its own, or
// any of key's where the part was noted without one (in place before
// its commit was known: storage.ErrNotCommitted, or the start finding
// its files as recorded), whose commit carries the id all the same
// where one does.
func (s MoveSide) holds(key storage.StoreKey, version storage.Version) bool {
	return s.Store == key && (s.Version == version || s.Version == "")
}

// readMovePairing: the pairing in the file path, from the cache or read
// and kept there; false where it is missing, can't be read or parse.
func (st *Store) readMovePairing(path string) (MovePairing, bool) {
	st.moves.Lock()
	defer st.moves.Unlock()
	if p, ok := st.moves.by[path]; ok {
		return p, true
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return MovePairing{}, false
	}
	var p MovePairing
	if json.Unmarshal(b, &p) != nil {
		return MovePairing{}, false
	}
	if st.moves.by == nil || len(st.moves.by) >= movePairingsMost {
		st.moves.by = map[string]MovePairing{}
	}
	st.moves.by[path] = p
	return p, true
}

// pairSequence: the pairing of the sequence f, a move with pairs whose
// parts are all in place (closeSequence asks only then), written
// (writeMovePairing); nothing for any
// other, nor for one whose pairs' old rels, or new ones, lie in more
// than one store (moveStores: no two sides to name; logged). From: the
// store of the old rels and the version of its last part there (a
// move's loss lands last); To: the store of the new rels and the version
// of its first part there (the gain, first). Made of the intent alone,
// so that the start writes the same.
func (st *Store) pairSequence(f intentFile) error {
	if len(f.Pairs) == 0 {
		return nil
	}
	from, to, err := st.moveStores(f.Pairs)
	switch {
	case errors.Is(err, errPairsApart):
		oplog.Logf("a move %s landed, no pairing written: %v", f.ID, err)
		return nil
	case err != nil:
		return err
	}
	p := MovePairing{ID: f.ID, At: f.At, User: f.User, From: MoveSide{Store: from}, To: MoveSide{Store: to}, Pairs: f.Pairs}
	for i := len(f.Parts) - 1; i >= 0; i-- {
		if f.Parts[i].Store == from {
			p.From.Version = storage.Version(f.Parts[i].Version)
			break
		}
	}
	for _, part := range f.Parts {
		if part.Store == to {
			p.To.Version = storage.Version(part.Version)
			break
		}
	}
	return st.writeMovePairing(p)
}

// errPairsApart: a move's old rels, or its new ones, lie in more than
// one store.
var errPairsApart = errors.New("the pairs lie in more than one store on a side")

// moveStores: the one store of pairs' old rels and the one of their new
// rels; errPairsApart where a side has two.
func (st *Store) moveStores(pairs [][2]string) (from, to storage.StoreKey, err error) {
	var keys [2]storage.StoreKey
	for i, pair := range pairs {
		for side, rel := range pair {
			k, err := st.keyOf(rel)
			switch {
			case err != nil:
				return "", "", err
			case i > 0 && k != keys[side]:
				return "", "", fmt.Errorf("%q of the store %q beside %q: %w", rel, k, keys[side], errPairsApart)
			}
			keys[side] = k
		}
	}
	return keys[0], keys[1], nil
}

// writeMovePairing: p written as .zone/moves/<id>.json (0600, its folder
// 0700), durably, never over a file there (atomicfile.CreateFrom: a
// link, which the filesystem refuses over a name taken): a pairing is
// written once. Where the file there holds p already (the start writing
// the pairing of an intent kept after it), done, made 0600 again; another pairing, or
// one that can't be read or parse, is refused (fs.ErrExist).
func (st *Store) writeMovePairing(p MovePairing) error {
	if p.ID == "" || history.SequenceIDOf(p.ID) != p.ID {
		return fmt.Errorf("a move's pairing with the id %q: refused", p.ID)
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	dir := st.StatePath(movesFolder)
	path := filepath.Join(dir, p.ID+".json")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_, err = atomicfile.CreateFrom(path, bytes.NewReader(b), 0o600, true)
	if errors.Is(err, fs.ErrExist) {
		if there, rerr := os.ReadFile(path); rerr != nil || !bytes.Equal(there, b) {
			return fmt.Errorf("a move's pairing %s, another there: %w: written once", p.ID, err)
		}
	} else if err != nil {
		return err
	}
	// Made 0600 by CreateFrom from its first byte; made so again here
	// where it was there (one an older Zonewiki linked in at 0666 less
	// the umask, or a chmod that failed before).
	if err := os.Chmod(path, 0o600); err != nil {
		return err
	}
	return atomicfile.SyncDirs(st.Cfg.Data, path)
}
