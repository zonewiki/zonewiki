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
// landing's writes one by one, in their order (a move as its Rel given
// its From's text and its From removed), and stops its k-th write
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
		*p.writes++
		if *p.writes == p.k {
			p.stopped(l.Writes[:i], before, segEnd)
			return storage.Landed{}, errStopped
		}
		for _, rel := range []string{w.Rel, w.From} {
			if _, ok := before[rel]; !ok && rel != "" {
				before[rel] = p.read(rel)
			}
		}
		p.apply(w, before)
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
		p.restore(placed, before)
	case partCrash:
		p.restore(placed, before)
		keep := slices.Clone(placed[:min(segEnd, len(placed))])
		if len(placed) > segEnd {
			keep = append(keep, placed[len(placed)-1])
		}
		for _, w := range keep {
			p.apply(w, before)
		}
	}
}

// restore: each rel as before has it; the folders a move placed made
// taken away again.
func (p partLander) restore(placed []storage.Write, before map[string]*string) {
	for rel, text := range before {
		p.place(rel, text)
	}
	for _, w := range placed {
		if w.From != "" && before[w.Rel] == nil {
			p.dropEmptied(w.Rel)
		}
	}
}

// read: what rel holds, nil for nothing.
func (p partLander) read(rel string) *string {
	text, err := p.f.read(rel)
	if err != nil {
		return nil
	}
	return &text
}

// apply: w placed: its text, or for a move what its From held before
// the landing (before), its From removed with the folders that emptied.
func (p partLander) apply(w storage.Write, before map[string]*string) {
	if w.From == "" {
		p.place(w.Rel, w.Text)
		return
	}
	p.place(w.Rel, before[w.From])
	p.place(w.From, nil)
	p.dropEmptied(w.From)
}

// dropEmptied: the folders of rel that are empty, from its own up, taken
// away, as a store takes away what a move emptied or a take-back made
// (on a disk: a store with none has no folders to leave).
func (p partLander) dropEmptied(rel string) {
	if !TasksFilesOnDisk {
		return
	}
	for dir := filepath.Dir(filepath.Join(p.f.root, filepath.FromSlash(rel))); dir != p.f.root && os.Remove(dir) == nil; dir = filepath.Dir(dir) {
	}
}

// place: text at rel, or rel removed (text nil), its folder made, by
// hand on the tests' store (TasksFilesByHand); a removal of nothing is
// nothing.
func (p partLander) place(rel string, text *string) {
	if text == nil && p.read(rel) == nil {
		return
	}
	_ = TasksFilesByHand(p.f.lander, p.f.root, rel, text)
}
