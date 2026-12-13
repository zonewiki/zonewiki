package taskfiles

import (
	"os"
	"path/filepath"
	"slices"
	"zonewiki/internal/storage"
)

// partStop: how partLander stops a landing at its k-th write: partFail
// takes back every write placed before it (as the git store's take-back
// does) and answers the stop; partKill leaves them in place, as a process
// killed there does; partCrash leaves what a crash of the host may: the
// writes of the segments its barriers closed (Durable), and of the open
// segment the last write placed alone, the others lost.
type partStop int

const (
	partFail partStop = iota
	partKill
	partCrash
)

func (m partStop) String() string { return []string{"failed", "killed", "crashed"}[m] }

// partLander: a store's Land on the fixture's folder that places a
// landing's writes one by one, in their order, and stops its k-th write
// (counted over every landing; 0: none) as stop says, with errStopped;
// writes counts the writes it came to. A landing that goes through is
// handed to the fixture's own store's Land (its Also and stamps),
// already in place.
type partLander struct {
	f      *fixture
	k      int
	stop   partStop
	writes *int
}

func (p partLander) Land(l storage.Landing) (storage.Landed, error) {
	if l.Placing != nil {
		if placed := l.Placing(); placed != nil {
			defer placed()
		}
	}
	before := map[string]*string{}
	var segEnd int // the writes before it are in closed segments
	for i, w := range l.Writes {
		path := filepath.Join(p.f.root, filepath.FromSlash(w.Rel))
		*p.writes++
		if *p.writes == p.k {
			p.stopped(l.Writes[:i], before, segEnd)
			return storage.Landed{}, errStopped
		}
		if _, ok := before[w.Rel]; !ok {
			if raw, err := os.ReadFile(path); err == nil {
				s := string(raw)
				before[w.Rel] = &s
			} else {
				before[w.Rel] = nil
			}
		}
		p.place(w.Rel, w.Text)
		if w.Durable {
			segEnd = i + 1
		}
	}
	return storage.Landed{Written: landedRels(storage.Landing{Writes: l.Writes})}, nil
}

// stopped: placed (the writes placed before the stop) as stop leaves
// them, before holding what each rel held first.
func (p partLander) stopped(placed []storage.Write, before map[string]*string, segEnd int) {
	switch p.stop {
	case partFail:
		for rel, text := range before {
			p.place(rel, text)
		}
	case partCrash:
		for rel, text := range before {
			p.place(rel, text)
		}
		keep := slices.Clone(placed[:min(segEnd, len(placed))])
		if len(placed) > segEnd {
			keep = append(keep, placed[len(placed)-1])
		}
		for _, w := range keep {
			p.place(w.Rel, w.Text)
		}
	}
}

// place: text at rel, or rel removed (text nil), its folder made.
func (p partLander) place(rel string, text *string) {
	path := filepath.Join(p.f.root, filepath.FromSlash(rel))
	if text == nil {
		_ = os.Remove(path)
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o777)
	_ = os.WriteFile(path, []byte(*text), 0o666)
}
