package storage

import (
	"context"
	"testing"
)

// capsTestAll: a store side with every optional piece.
type capsTestAll struct{}

func (capsTestAll) Grep(context.Context, GrepAsk) ([]GrepHit, error) { return nil, nil }
func (capsTestAll) Check(context.Context) error                      { return nil }
func (capsTestAll) AtStart(context.Context) ([]Warning, error)       { return nil, nil }
func (capsTestAll) Soon()                                            {}
func (capsTestAll) Busy() bool                                       { return true }

// TestOptionalPiecesAreFoundByTheirOf: each XOf finds its piece on a side
// that has it and answers false, with no piece, on one that hasn't (nil
// too), so a caller never calls a nil piece.
func TestOptionalPiecesAreFoundByTheirOf(t *testing.T) {
	all := capsTestAll{}
	if g, ok := GrepperOf(all); !ok || g == nil {
		t.Error("GrepperOf missed the grep")
	}
	if u, ok := UpkeepOf(all); !ok || u == nil || !u.Busy() {
		t.Error("UpkeepOf missed the upkeep")
	}
	for _, none := range []any{nil, struct{}{}, "a store"} {
		if g, ok := GrepperOf(none); ok || g != nil {
			t.Errorf("GrepperOf(%#v) found one", none)
		}
		if u, ok := UpkeepOf(none); ok || u != nil {
			t.Errorf("UpkeepOf(%#v) found one", none)
		}
	}
}
