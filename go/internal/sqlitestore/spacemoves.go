//go:build sqlitestore

// The boundaries of the SQLite store: the versions that moved a whole
// space from one key to another (storage.Landing.SpaceMove), each a row
// of space_moves written in its version's transaction, so a row and its
// version are both there or neither; what such a landing may hold; and
// the boundaries read (SpaceMoves).

package sqlitestore

import (
	"context"
	"fmt"
	"strings"
	"zonewiki/internal/storage"
)

// spaceMovable: nil where l is no space's move (SpaceMove), or one that
// can only be that: no draft, nothing taken along (Also), its keys two
// folders neither in the other, and every write a move from below Old to
// below New with its bytes as they were; else why it is refused. The
// boundary's version is the moved space's, so nothing of another may be
// in it.
func spaceMovable(l storage.Landing) error {
	if l.SpaceMove == nil {
		return nil
	}
	refused := func(why string) error {
		return fmt.Errorf("sqlitestore: a space's move from %q to %q %s: refused, nothing written", l.SpaceMove.Old, l.SpaceMove.New, why)
	}
	old, new := string(l.SpaceMove.Old)+"/", string(l.SpaceMove.New)+"/"
	switch {
	case old == "/" || new == "/" || strings.HasPrefix(old, new) || strings.HasPrefix(new, old):
		return refused("names no two folders apart")
	case l.Draft:
		return refused("as a draft")
	case len(l.Also) > 0:
		return refused("with rels already in place (Also)")
	}
	for _, w := range l.Writes {
		if w.Puts() || !strings.HasPrefix(w.From, old) || !strings.HasPrefix(w.Rel, new) {
			return refused(fmt.Sprintf("with a write that isn't one of its moves (%q from %q)", w.Rel, w.From))
		}
	}
	return nil
}

// leftBehind: an error where the Landing is a space's move and an entry
// is still below its old key once the writes are placed (one the caller
// didn't list, a MayFail move that failed): the boundary would say that
// the space left a key it is still at.
func (ld *landing) leftBehind(ctx context.Context) error {
	if ld.l.SpaceMove == nil {
		return nil
	}
	old := string(ld.l.SpaceMove.Old) + "/"
	var left bool
	if err := ld.tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM entries WHERE rel >= ? AND rel < ?)", old, past(old)).Scan(&left); err != nil {
		return err
	}
	if left {
		return fmt.Errorf("sqlitestore: a space's move from %q leaves an entry there: refused, nothing written", ld.l.SpaceMove.Old)
	}
	return nil
}

// boundary: the Landing's space's move, if it is one, recorded as its
// version id's.
func (ld *landing) boundary(ctx context.Context, id int64) error {
	if ld.l.SpaceMove == nil {
		return nil
	}
	_, err := ld.tx.ExecContext(ctx, "INSERT INTO space_moves (version, old, new) VALUES (?, ?, ?)", id, string(ld.l.SpaceMove.Old), string(ld.l.SpaceMove.New))
	return err
}

// SpaceMoves: storage.SpaceMover's: every boundary, the newest first.
func (s *Store) SpaceMoves(ctx context.Context) ([]storage.SpaceBoundary, error) {
	rows, err := s.read.QueryContext(ctx, "SELECT version, old, new FROM space_moves ORDER BY version DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storage.SpaceBoundary
	for rows.Next() {
		var id int64
		var b storage.SpaceBoundary
		if err := rows.Scan(&id, &b.Old, &b.New); err != nil {
			return nil, err
		}
		b.Version = versionID(id)
		out = append(out, b)
	}
	return out, rows.Err()
}
