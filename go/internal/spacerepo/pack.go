// A space's repository kept small: packed every so many commits (Packing
// counts them, PackNow packs), its packs made one (JoinPacks), and what
// nothing reaches taken away (PruneNow). What removes objects does so under
// the commit lock, handed in as commits: never by a caller that holds it.

package spacerepo

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
)

// Packing: a repository's commits since its last pack, and whether a
// pack or a join runs in it now; its own lock, which no method holds over
// a call.
type Packing struct {
	sync.Mutex
	Commits int
	Running bool
}

// Due counts a commit in the repository: true where it is time to pack,
// the pack then marked running, for the caller to start (PackNow) and to
// end (Done).
func (p *Packing) Due() bool {
	p.Lock()
	defer p.Unlock()
	if p.Commits++; p.Commits < history.PackEvery || p.Running {
		return false
	}
	p.Commits, p.Running = 0, true
	return true
}

// Claim: the repository's pack marked running, false where one
// already runs (claimed by another).
func (p *Packing) Claim() bool {
	p.Lock()
	defer p.Unlock()
	if p.Running {
		return false
	}
	p.Running = true
	return true
}

// Runs: a pack or a join runs in the repository now.
func (p *Packing) Runs() bool {
	p.Lock()
	defer p.Unlock()
	return p.Running
}

// Done: the pack that Due or Claim marked running has ended.
func (p *Packing) Done() {
	p.Lock()
	defer p.Unlock()
	p.Running = false
}

// LooseObjects: how many loose objects the repository has (git
// count-objects: "12 objects, 48 kilobytes"); 0 when git doesn't say.
func (r Repo) LooseObjects() int {
	n, _ := strconv.Atoi(strings.Fields(r.RunGit("count-objects").Stdout + " 0")[0])
	return n
}

// PackNow packs the repository (atLeast above 0: only with that many
// loose objects or packs to join, which a prune that fails at each start
// leaves); the caller has claimed its pack (Packing). The pack is made
// beside whatever commits; the loose objects it made superfluous are
// removed while no commit runs (commits, the wiki's one commit lock, so a
// commit in any repository waits; not called under it): removing them
// takes their folders along, and a git add that is writing into one just
// then fails. The pack's name is synced before (Repo.SyncPacks), else
// nothing is removed, nor beside another git's packing (Repo.Prune): a
// later pack removes them. When the packs have become many or heavy
// (Repo.TimeToJoin) they are made one, JoinPacks. A repository left alone
// (Repo.LeftAlone) is passed over, its commit-graph too.
func (r Repo) PackNow(atLeast int, commits sync.Locker) {
	idle := atLeast > 0 && r.LooseObjects() < atLeast && !r.TimeToJoin()
	if idle && r.HasGraph() { // most, at a start: LeftAlone, a git more for each, isn't asked
		return
	}
	if err := r.LeftAlone(); errors.Is(err, gitrepo.ErrLeftAlone) {
		return
	} else if err != nil {
		oplog.Logf("git: not packed: %v", err)
		return
	}
	if idle { // a wiki from before Zonewiki wrote its commit-graph
		history.WriteGraph(r.Repo)
		return
	}
	res := r.Pack(context.Background(), history.PackTimeout)
	if res.Code == 0 {
		res = r.SyncPacks()
	}
	if res.Code == 0 {
		commits.Lock()
		res = r.Prune(context.Background(), history.GitTimeout)
		commits.Unlock()
		if r.TimeToJoin() { // a prune refused too: only a join takes in a pack a killed git left
			res = r.JoinPacks(commits)
		}
	}
	if res.Code != 0 {
		oplog.Logf("git: packing failed (the repository stays as it is, only larger): %s", strings.TrimSpace(res.Stderr+" "+res.Stdout))
	}
	history.WriteGraph(r.Repo)
}

// PruneNow takes away what nothing has reached for gitrepo.PruneAfter
// before now, under commits, the commit lock, from its first git to its
// last (not called under it); true where it was pruned and its
// commit-graph written anew, or has no .git (nothing to prune: a store
// that can't be opened) or is left alone (Repo.LeftAlone); false where its .git can't be looked at, or a
// step failed (logged).
func (r Repo) PruneNow(now time.Time, commits sync.Locker) bool {
	if has, err := history.HasGitDir(r.Dir); err != nil {
		oplog.Logf("git: what no commit reaches isn't pruned (the next start tries again): %v", err)
		return false
	} else if !has {
		return true
	}
	if err := r.LeftAlone(); errors.Is(err, gitrepo.ErrLeftAlone) {
		return true
	} else if err != nil {
		oplog.Logf("git: what no commit reaches isn't pruned (the next start tries again): %v", err)
		return false
	}
	commits.Lock()
	defer commits.Unlock()
	p, res := r.PruneUnreachable(context.Background(), history.PruneTimeout, now)
	if res.Code != 0 {
		oplog.Logf("git: what no commit reaches isn't pruned, or only in part (the next start tries again): %s",
			strings.TrimSpace(res.Stderr+" "+res.Stdout))
		return false
	}
	oplog.Logf("git: pruned %d objects that nothing reached for two weeks; %d left", p.Objects-p.Left, p.Left)
	if p.Graph.Code != 0 { // removed (Repo.PruneUnreachable): one left may name a pruned commit
		oplog.Logf("git: rewriting the commit-graph after the prune failed (the next start prunes again, and a pack writes it): %s",
			strings.TrimSpace(p.Graph.Stderr))
		return false
	}
	return true
}

// JoinPacks makes the repository's packs one. The pack is written beside
// whatever commits (Repo.Join: it reads the whole history, minutes in a
// repository of some hundred thousand commits), and no commit waits for
// it; only the packs it stands for, and what is loose and packed now, are
// removed while no commit runs, which reads no object: under the commit
// lock all of it, every save of the wiki would wait for the join, as long
// as the history makes it. So commits, that lock, is taken twice, for the
// listing of the packs and for the removal: not called under it. The
// joined pack's name is synced first (Repo.SyncPacks). Beside another
// git's gc nothing is joined, or nothing removed (Repo.Drop).
func (r Repo) JoinPacks(commits sync.Locker) gitrepo.Result {
	joined, res := r.Join(context.Background(), history.JoinTimeout, commits)
	if res.Code != 0 || len(joined.Old) == 0 {
		return res
	}
	if res := r.SyncPacks(); res.Code != 0 {
		return res
	}
	commits.Lock()
	defer commits.Unlock()
	if res := r.Drop(joined); res.Code != 0 {
		return res
	}
	return r.Prune(context.Background(), history.GitTimeout)
}
