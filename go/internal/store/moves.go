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
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// movesFolder: the folder in .zone of the moves' pairings.
const movesFolder = "moves"

// movePairingsMost: how many pairings the cache holds; past that it
// starts again.
const movePairingsMost = 256

// MovePairing: a move's pairing file, <id>.json.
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
// is version: found where id is one (history.SequenceIDOf), its file
// reads and parses, names id, and key and version are its From's or
// its To's. False for anything else, never an error: a pairing that
// can't be read is no pair for showing, never a pair.
func (st *Store) MovePairingOf(key storage.StoreKey, version storage.Version, id string) (MovePairing, bool) {
	if id == "" || history.SequenceIDOf(id) != id || version == "" {
		return MovePairing{}, false
	}
	p, ok := st.readMovePairing(st.StatePath(movesFolder, id+".json"))
	switch {
	case !ok || p.ID != id:
		return MovePairing{}, false
	case p.From == MoveSide{Store: key, Version: version}, p.To == MoveSide{Store: key, Version: version}:
		return p, true
	}
	return MovePairing{}, false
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
// parts are all in place, written (writeMovePairing); nothing for any
// other. From: the store of the first pair's old rel and the version of
// its last part there (a move's loss lands last); To: the store of its
// new rel and the version of its first part there (the gain, first).
// Made of the intent alone, so that the start writes the same.
func (st *Store) pairSequence(f intentFile) error {
	if len(f.Pairs) == 0 {
		return nil
	}
	for _, p := range f.Parts {
		if p.State != partLanded && p.State != partWritten {
			return nil
		}
	}
	from, err := st.keyOf(f.Pairs[0][0])
	if err != nil {
		return err
	}
	to, err := st.keyOf(f.Pairs[0][1])
	if err != nil {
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

// writeMovePairing: p written as .zone/moves/<id>.json (0600, its folder
// 0700), durably; refused (fs.ErrExist) where it is there already: a
// pairing is written once. Its writers don't race (a sequence under the
// pages' lock, the start before the doors open).
func (st *Store) writeMovePairing(p MovePairing) error {
	if history.SequenceIDOf(p.ID) != p.ID || p.ID == "" {
		return fmt.Errorf("a move's pairing with the id %q: refused", p.ID)
	}
	dir := st.StatePath(movesFolder)
	path := filepath.Join(dir, p.ID+".json")
	switch _, err := os.Lstat(path); {
	case err == nil:
		return fmt.Errorf("a move's pairing %s: %w: written once", p.ID, fs.ErrExist)
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := atomicfile.SyncDirs(st.Cfg.Data, dir); err != nil {
		return err
	}
	return writeJSONDurable(path, p)
}
