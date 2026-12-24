// The start's check of each store's history after the machine was booted
// anew, as a power cut may have broken it (gitrepo's MendHistory), and the
// mark that it was done in this boot (.zone/booted).

package store

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// bootedName: the mark's file in .zone.
const bootedName = "booted"

// mendSideBySide: how many stores mendHistories checks at once.
const mendSideBySide = 8

// booted: the mark: in which boot, and of which folder, the stores'
// histories were checked, and the stores to look at again all the same.
type booted struct {
	Boot   string             `json:"boot"`
	Folder string             `json:"folder"` // its device and inode: another disk may be mounted there
	Again  []storage.StoreKey `json:"again"`  // never null in a mark written whole
}

// mendHistories checks the stores' histories and repairs what a power cut
// broke (mendHistory), before the start (StartKind) reads any: every
// store's, or where the mark is of this boot and folder only those it
// names, so an ordinary restart reads the mark and runs no git. A store
// that isn't known to be whole is named in the mark written after; the
// start goes on. limit is each store's time. Only under the wiki folder's
// lock: another Zonewiki may be committing. Where the start is about to
// refuse one of them (WikiFolderError), the folder is left as it was.
func (st *Store) mendHistories(limit time.Duration) {
	if openStore != nil || !st.Cfg.Caps.History {
		return
	}
	if st.folderLock == nil {
		oplog.Logf("git: the histories aren't checked for what a power cut broke: this Zonewiki doesn't hold the wiki folder's lock")
		return
	}
	rs, err := st.allRepos()
	if err != nil {
		oplog.Logf("git: the histories aren't checked for what a power cut broke: %v", err)
		return
	}
	now, err := bootedNow(st.Cfg.Data)
	if err != nil {
		oplog.Logf("git: which boot of the machine this is can't be told (%v): every start checks every history", err)
	}
	was, marked := readBooted(st.StatePath(bootedName), now)
	if marked {
		rs = slices.DeleteFunc(rs, func(r *repo) bool { return !slices.Contains(was, r.key) })
	}
	for _, r := range rs {
		if st.unopenableErr(r.key) == nil && r.folderError() != nil {
			return // the start says why
		}
	}
	now.Again = notWhole(rs, limit)
	if now.Boot == "" || marked && slices.Equal(was, now.Again) {
		return
	}
	b, err := json.Marshal(now)
	if err == nil {
		err = atomicfile.WriteDurable(st.StatePath(bootedName), string(b)+"\n", 0o600) // private spaces' names
	}
	if err != nil {
		oplog.Logf("git: the mark that the histories were checked can't be written (%v): the next start checks them again", err)
	}
}

// notWhole: mendHistory of each of rs, side by side; the keys of those not
// known to be whole, in rs's order, never nil.
func notWhole(rs []*repo, limit time.Duration) []storage.StoreKey {
	whole := make([]bool, len(rs))
	slots := make(chan struct{}, mendSideBySide)
	var wg sync.WaitGroup
	for i, r := range rs {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			whole[i] = r.mendHistory(limit)
		})
	}
	wg.Wait()
	again := []storage.StoreKey{}
	for i, r := range rs {
		if !whole[i] {
			again = append(again, r.key)
		}
	}
	return again
}

// mendHistory: the store's history checked, and repaired where a power cut
// broke it (MendHistory), what was done said in the log; true where it is
// whole now. The locks a stopped git left go first: nothing is repaired
// beside one. A damaged or missing index is left to MendIndex, later in the
// start (tendSetUp), whose new one is of the branch as it is after this.
// false, and nothing touched, for a store that can't be opened: what lies
// there may not be its own.
func (r *repo) mendHistory(limit time.Duration) bool {
	if there, err := history.HasGitDir(r.dir()); err != nil || !there || r.st.unopenableErr(r.key) != nil {
		return false
	}
	lines, err := gitstore.SavedLines(r.dir())
	if err != nil {
		oplog.Logf("the history in %s isn't checked for what a power cut broke: %v", r.dir(), err)
		return false
	}
	landings := make([]gitrepo.SavedLanding, len(lines))
	for i, l := range lines {
		landings[i] = gitrepo.SavedLanding{At: l.At, Head: l.Head, Closed: l.Closed, Made: l.Made}
	}
	r.removeStaleLocks()
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	state, said := r.gitRepo().MendHistory(ctx, limit, landings)
	if said != "" {
		oplog.Logf("%s", said)
	}
	if state == gitrepo.HistoryCantTell {
		return false
	}
	r.sayNoCommit(ctx, limit)
	return true
}

// sayNoCommit says in the log where HEAD names a branch without a commit
// though the repository has commits, as after a branch deleted by hand: the
// history shows as empty, and the next save begins a new one.
func (r *repo) sayNoCommit(ctx context.Context, limit time.Duration) {
	ref, id := gitrepo.HeadID(r.gitDir())
	if id != "" {
		return
	}
	git, call := r.gitRepo(), gitrepo.Call{Timeout: limit}
	if git.Run(ctx, call, "rev-parse", "-q", "--verify", "HEAD").Code == 0 { // refs kept in no files (reftable)
		return
	}
	all := git.Run(ctx, call, "cat-file", "--batch-all-objects", "--unordered", "--batch-check=%(objecttype)")
	if strings.Contains(all.Stdout, "commit\n") {
		oplog.Logf("HEAD in %s names a branch without a commit (%s), though commits are there: the history shows as empty, and the next save "+
			"begins a new one; if that isn't meant, stop Zonewiki and switch to the branch that has them, or set this one to its commit (git update-ref)", r.dir(), ref)
	}
}

// bootedNow: the mark of this boot and the wiki's folder data, naming no
// store; its Boot is "" with an error.
func bootedNow(data string) (booted, error) {
	id, err := bootID()
	id = strings.TrimSpace(id)
	if err == nil && id == "" {
		err = errors.New("the system names none")
	}
	if err != nil {
		return booted{}, err
	}
	folder, err := folderID(data)
	if err != nil {
		return booted{}, err
	}
	return booted{Boot: id, Folder: folder}, nil
}

// readBooted: the stores the mark at path names, and whether it is now's
// boot and folder. false, so that every store is checked, for one that is
// missing, can't be read or isn't understood.
func readBooted(path string, now booted) (again []storage.StoreKey, ok bool) {
	b, err := os.ReadFile(path)
	var was booted
	if err != nil || json.Unmarshal(b, &was) != nil || was.Again == nil ||
		now.Boot == "" || was.Boot != now.Boot || was.Folder != now.Folder {
		return nil, false
	}
	return was.Again, true
}

// checkAtNextStart takes the mark away: a store came back while Zonewiki
// runs, maybe from a disk that lost power, so the next start checks all.
func (st *Store) checkAtNextStart() {
	if err := os.Remove(st.StatePath(bootedName)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		oplog.Logf("git: the mark %s can't be removed (%v): remove it, or the next start may not check the history of a store that came back", st.StatePath(bootedName), err)
	}
}
