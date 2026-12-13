// The barriers of a Land in the git store (storage.Write.Durable; the
// B6.3 design, section 3): the writes cut into segments, each placed
// whole (its moves, then its texts and removals) before the next, the
// folders of all placed so far synced at its barrier, whatever ZONE_SYNC
// says (the texts up to the last barrier staged synced: stage); a rel
// named in two segments written twice, its second write setting aside
// what its first put there; and a take-back that, where the Landing has
// a barrier, stops at its first put-back that fails and makes the
// put-backs durable before it crosses a barrier backwards, so a stop
// leaves what the writes' order allowed (a task in two files at worst,
// never in none).

package gitstore

import (
	"fmt"
	"os"
	"zonewiki/internal/atomicfile"
)

// backStep: the take-back of one write placed (or of a move's move):
// its write's segment, the paths it changes, how it is undone.
type backStep struct {
	seg   int
	paths []string
	undo  func() error
}

// segments: each write's segment, whether its Rel was named by a write
// before it (again), and the last Durable write (p.last, -1 for none).
func (p *landPlan) segments() {
	ws := p.l.Writes
	p.seg, p.again, p.last = make([]int, len(ws)), make([]bool, len(ws)), -1
	named := map[string]bool{}
	n := 0
	for i, w := range ws {
		p.seg[i], p.again[i] = n, named[w.Rel]
		named[w.Rel] = true
		if w.From != "" {
			named[w.From] = true
		}
		if w.Durable {
			n++
			p.last = i
		}
	}
}

// segs: how many segments the writes make (none for no writes).
func (p *landPlan) segs() int {
	if len(p.seg) == 0 {
		return 0
	}
	return p.seg[len(p.seg)-1] + 1
}

// barrier: where segment seg ends with a Durable write, the folders of
// every write placed so far synced (each write's place and source, the
// folders made for them up to the wiki's folder), so none after it is
// placed before they are on disk: a removal's folder sync among them,
// whose error is the Landing's. Nil where seg has no barrier (the last).
func (p *landPlan) barrier(seg int) error {
	if p.last < 0 || p.seg[p.last] < seg {
		return nil
	}
	var paths []string
	end := -1
	for i := range p.l.Writes {
		if p.seg[i] > seg {
			break
		}
		end, paths = i, append(paths, p.to[i])
		if p.from[i] != "" {
			paths = append(paths, p.from[i])
		}
	}
	err := p.s.syncFault("sync", func() error { return atomicfile.SyncDirs(p.s.root, paths...) })
	if err != nil {
		return fmt.Errorf("gitstore: the folders up to write %d, its barrier, not synced: %w", end, err)
	}
	return nil
}

// thereAt: something is at path when write i comes to it: as the last
// write before it naming path left it (a put or a move's place: there;
// a removal or a move's source: not), else as lookBefore found it.
func (p *landPlan) thereAt(i int, path string) bool {
	for j := i - 1; j >= 0; j-- {
		switch path {
		case p.to[j]:
			return !p.l.Writes[j].Removes()
		case p.from[j]:
			return false
		}
	}
	return p.there(path)
}

// thereNow: write i's place holds something to set aside: as lookBefore
// found it, or, for a rel written before in the Landing, as it is now
// (a stat that fails other than "not there" taken as there: its
// set-aside then fails, never skipped).
func (p *landPlan) thereNow(i int) bool {
	if !p.again[i] {
		return p.there(p.to[i])
	}
	_, err := os.Lstat(p.to[i])
	return !notThere(err)
}

// setAside: write i's place set aside (asides.keep, moved where move);
// its aside, noted as the place's first (what it held before the
// Landing, for differs) unless an earlier write named it.
func (p *landPlan) setAside(i int, move bool) (string, error) {
	aside, err := p.aside.keep(p.to[i], i, move)
	if err == nil && !p.again[i] {
		p.aside.at[p.to[i]] = aside
	}
	return aside, err
}

// backSynced: a put-back copied across file systems (asideCopyBack) is
// synced where the store syncs, and in a Landing with a barrier: the
// take-back syncs only folders before it crosses a barrier backwards, so
// a copy's bytes must be on disk by then.
func (p *landPlan) backSynced() bool {
	return p.s.opts.Sync || p.last >= 0
}

// noteBack: undo, write i's take-back of paths, noted after the others
// (the test's failure, failAt "back", asked first).
func (p *landPlan) noteBack(i int, undo func() error, paths ...string) {
	p.back = append(p.back, backStep{seg: p.seg[i], paths: paths, undo: func() error { return p.s.backFault(paths[0], undo) }})
}

// putBacks: the take-back of each write placed, the last first; the
// errors. With a barrier: stopping at the first that fails, and the
// put-backs made so far synced before a write of an earlier segment is
// taken back (one that fails stops it too).
func (p *landPlan) putBacks() []error {
	var failed []error
	var made []string
	seg := -1
	barrier := p.last >= 0
	for j := len(p.back) - 1; j >= 0; j-- {
		b := p.back[j]
		if barrier && seg > b.seg {
			if err := p.s.syncFault("backsync", func() error { return atomicfile.SyncDirs(p.s.root, made...) }); err != nil {
				failed = append(failed, fmt.Errorf("the put-backs not synced before the barrier of segment %d: %w", b.seg, err))
				break
			}
		}
		if err := b.undo(); err != nil {
			failed = append(failed, err)
			if barrier {
				break
			}
			continue
		}
		made, seg = append(made, b.paths...), b.seg
	}
	return failed
}

// syncFault: sync, unless the test's failure (failAt what, the wiki's
// folder) refuses it.
func (s *Store) syncFault(what string, sync func() error) error {
	if s.failAt != nil {
		if err := s.failAt(what, s.root); err != nil {
			return err
		}
	}
	return sync()
}
