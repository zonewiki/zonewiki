package gitrepo

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// logsPacks: Pack, Join and a prune run in h's repository, as after any save.
func (h *mendHist) logsPacks(when string) {
	h.t.Helper()
	ctx := context.Background()
	if res := h.r.Pack(ctx, time.Minute); res.Code != 0 {
		h.t.Errorf("%s: pack: %s", when, res.Stderr)
	}
	old, res := h.r.Join(ctx, time.Minute, &sync.Mutex{})
	if res.Code != 0 {
		h.t.Errorf("%s: join: %s", when, res.Stderr)
	}
	h.r.Drop(old)
	if res := h.r.Run(ctx, Call{Timeout: time.Minute}, "prune", "--expire=2.weeks.ago"); res.Code != 0 { // PruneUnreachable's, which leaves so small a repository alone
		h.t.Errorf("%s: prune: %s", when, res.Stderr)
	}
	if res := h.r.Run(ctx, Call{Timeout: time.Minute}, "gc", "-q"); res.Code != 0 {
		h.t.Errorf("%s: gc: %s", when, res.Stderr)
	}
}

// After a repair, and after a cut that left the branch merely old, no log
// names a commit that is lost or stands on a lost object, so the repository
// is packed, joined and pruned; the logs' good lines stay, and what was
// given up is named. A start stopped once the branch is back leaves that to
// the next.
func TestMendHistoryLogsNameNothingLost(t *testing.T) {
	old := func(h *mendHist, back string, lost ...string) { // the branch's file alone: the logs are ahead
		id := h.git("rev-parse", back)
		h.empty(lost...)
		mendIndexWrite(h.t, h.ref(), []byte(id+"\n"))
		h.wrote(h.now)
	}
	for name, c := range map[string]struct {
		do func(h *mendHist)
		at int
	}{
		"parent lost":      {func(h *mendHist) { h.empty("HEAD~1") }, 4},
		"tree lost":        {func(h *mendHist) { h.empty("HEAD^{tree}") }, 5},
		"a text lost":      {func(h *mendHist) { h.empty("HEAD:same.md") }, 5},
		"commit lost":      {func(h *mendHist) { h.empty("HEAD") }, 5},
		"no log of HEAD's": {func(h *mendHist) { h.empty("HEAD~1"); h.remove(h.path("logs/HEAD")) }, 4},
		"index torn too": {func(h *mendHist) {
			old(h, "HEAD~2", "HEAD~1")
			mendIndexWrite(h.t, h.path("index"), nil)
		}, 4},
		"both":                       {func(h *mendHist) { h.empty("HEAD", "HEAD~1^{tree}") }, 4},
		"branch torn, parent lost":   {func(h *mendHist) { h.empty("HEAD~1"); h.tear(h.now) }, 4},
		"branch old, parent lost":    {func(h *mendHist) { old(h, "HEAD~2", "HEAD~1") }, 4},
		"branch old, tree lost":      {func(h *mendHist) { old(h, "HEAD~1", "HEAD^{tree}") }, 5},
		"branch old, all whole":      {func(h *mendHist) { old(h, "HEAD~1") }, 5},
		"an earlier commit's parent": {func(h *mendHist) { old(h, "HEAD~3", "HEAD~2") }, 3},
	} {
		t.Run(name, func(t *testing.T) {
			for _, stopped := range []bool{false, true} {
				h := mendHistRepo(t, 2, 10)
				c.do(h)
				if stopped {
					_, _, _ = h.r.mendHistory(t.Context(), time.Minute, h.landings, func(step string) error {
						if step == "ref" {
							return errors.New("killed")
						}
						return nil
					})
				}
				state, done, said := h.r.MendHistory(t.Context(), time.Minute, h.landings)
				want := h.landings[c.at-1].Made
				if _, id := HeadID(h.path("")); state == HistoryCantTell || !done || id != want {
					t.Fatalf("state %d, done %v, at %s, want %s: %s", state, done, id, want, said)
				}
				h.r.MendIndex(t.Context(), time.Minute) // later in each start
				log := string(mendIndexRead(t, h.log()))
				for i, l := range h.landings[:c.at] {
					if !strings.Contains(log, l.Head+" "+l.Made) {
						t.Errorf("save %d's line went", i+1)
					}
				}
				h.logsPacks("repaired")
				if h.saves(); t.Failed() {
					t.Fatalf("stopped %v: %s", stopped, said)
				}
				h.logsPacks("saved")
				if name == "parent lost" && !stopped {
					for _, l := range h.landings[c.at:] {
						if !strings.Contains(said, l.Made) {
							t.Errorf("%s isn't named: %s", l.Made, said)
						}
					}
				}
			}
		})
	}
}

// Logs that can't be mended leave the repair undone, and are said; those of
// a history nothing happened to are left alone, no git asked.
func TestMendHistoryLogsNotMended(t *testing.T) {
	h := mendHistRepo(t, 0, 10)
	was := h.log()
	b := mendIndexRead(t, was)
	if state, done, said := h.r.MendHistory(t.Context(), time.Minute, h.landings); state != HistoryWhole || !done || said != "" || !slices.Equal(mendIndexRead(t, was), b) {
		t.Errorf("a whole one: state %d, done %v, %q", state, done, said)
	}
	h.empty("HEAD~1")
	_, _, _ = h.r.mendHistory(t.Context(), time.Minute, h.landings, func(step string) error {
		if step == "ref" { // nothing can be written beside the log any more
			h.t.Cleanup(func() { _ = os.Remove(was + ".lock") })
			mendIndexWrite(t, was+".lock", nil)
		}
		return nil
	})
	if _, done, said := h.r.MendHistory(t.Context(), time.Minute, h.landings); done || !strings.Contains(said, "may name lost commits still") {
		t.Errorf("done %v: %s", done, said)
	}
	h.remove(was + ".lock")
	if _, done, said := h.r.MendHistory(t.Context(), time.Minute, h.landings); !done || !strings.Contains(said, "out of the logs") {
		t.Errorf("the next start: done %v: %s", done, said)
	}
	h.logsPacks("the next start")
}
