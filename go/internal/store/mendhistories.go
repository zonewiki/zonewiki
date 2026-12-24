// The start's check of each store's history after the machine was booted
// anew, as a power cut may have broken it (gitrepo's MendHistory), and the
// mark that it was done in this boot (.zone/booted).

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/oplog"
	"zonewiki/internal/storage"
)

// bootedName: the mark's file in .zone.
const bootedName = "booted"

// mendSideBySide: how many stores mendHistories checks at once.
const mendSideBySide = 8

// booted: the mark: in which boot, and of which folder, the stores'
// histories were checked, and those that are whole and need no other look.
type booted struct {
	Boot   string                      `json:"boot"`
	Folder string                      `json:"folder"` // its folderID: another disk may be mounted there
	Whole  map[storage.StoreKey]string `json:"whole"`  // each one's gitID; never null in a mark written whole
}

// mendHistories checks the stores' histories and repairs what a power cut
// broke (mendHistory), before the start (StartKind) reads any: of every
// store but those a mark of this boot and folder names as whole, their .git
// the same, so an ordinary restart looks at each .git and runs no git. The
// mark is then of the stores there are now; one not in it is checked at the
// next start, and this one goes on. limit is each store's time. Only under
// the wiki folder's lock: another Zonewiki may be committing. A folder the
// start refuses for a repository never gets here (storesCheck).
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
	mark, _ := st.readBooted() // one not read names no store
	was := mark.wholeIn(now)
	due := st.toCheck(rs, was, now.Whole)
	for _, key := range notWhole(due, limit) {
		delete(now.Whole, key)
	}
	if now.Boot == "" || was != nil && maps.Equal(was, now.Whole) {
		return
	}
	if err := st.writeBooted(now); err != nil {
		oplog.Logf("git: the mark that the histories were checked can't be written (%v): the next start checks them again", err)
	}
}

// gitID: which repository the store's .git is: its folderID, and the change
// time of its HEAD, as a copy put back may get the same inode. A save
// writes no HEAD; a switch of the branch does, and costs one check.
func (r *repo) gitID() (string, error) {
	id, err := folderID(r.gitDir())
	if err != nil {
		return "", err
	}
	head, err := os.Lstat(filepath.Join(r.gitDir(), "HEAD"))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s:%d", id, ChangeTime(head).UnixNano()), nil
}

// wholeIn: the stores the mark names, nil where it isn't of now's boot and
// folder, or that boot isn't known.
func (was booted) wholeIn(now booted) map[storage.StoreKey]string {
	if now.Boot == "" || was.Boot != now.Boot || was.Folder != now.Folder {
		return nil
	}
	return was.Whole
}

// toCheck: those of rs that was doesn't name with the .git they have now;
// now gets every one with its .git. Left out, and out of now too, is a
// store that can't be opened: gone, or maybe not its own (the scan said it).
func (st *Store) toCheck(rs []*repo, was, now map[storage.StoreKey]string) (due []*repo) {
	for _, r := range rs {
		id, err := r.gitID()
		if err != nil || st.unopenableErr(r.key) != nil {
			continue
		}
		if now[r.key] = id; was[r.key] != id {
			due = append(due, r)
		}
	}
	return due
}

// notWhole: mendHistory of each of rs, side by side; the keys of those not
// known to be whole.
func notWhole(rs []*repo, limit time.Duration) (keys []storage.StoreKey) {
	if len(rs) > 0 {
		oplog.Logf("git: checking the histories for what a power cut broke, before anything is served (spaces: %d)", len(rs))
	}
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
	for i, r := range rs {
		if !whole[i] {
			keys = append(keys, r.key)
		}
	}
	return keys
}

// mendHistory: the store's history checked, and repaired where a power cut
// broke it (MendHistory), what was done said in the log; true where it is
// whole now and nothing of the repair is left to do. The locks a stopped
// git left go first: nothing is repaired beside one. A damaged or missing
// index is left to MendIndex, later in every start (tendSetUp), whose new
// one is of the branch as it is after this.
func (r *repo) mendHistory(limit time.Duration) bool {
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
	_, done, said := r.gitRepo().MendHistory(ctx, limit, landings)
	if said != "" {
		oplog.Logf("%s", said)
	}
	if done {
		r.sayNoCommit(ctx, limit)
	}
	return done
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
	now := booted{Whole: map[storage.StoreKey]string{}}
	id, err := bootID()
	id = strings.TrimSpace(id)
	if err == nil && id == "" {
		err = errors.New("the system names none")
	}
	if err == nil {
		now.Folder, err = folderID(data)
	}
	if err == nil {
		now.Boot = id
	}
	return now, err
}

// readBooted: the mark; one of no boot, so that every store is checked,
// where it is missing or isn't understood, with an error where it is there
// and can't be read.
func (st *Store) readBooted() (booted, error) {
	b, err := os.ReadFile(st.StatePath(bootedName))
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	var was booted
	if err != nil || json.Unmarshal(b, &was) != nil {
		return booted{}, err
	}
	return was, nil
}

// writeBooted: the mark written, for its owner alone: it names private
// spaces.
func (st *Store) writeBooted(mark booted) error {
	b, err := json.Marshal(mark)
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(st.StatePath(bootedName), string(b)+"\n", 0o600)
}

// checkAtNextStart takes the store key out of the mark: it came back while
// Zonewiki runs, maybe from a disk that lost power, on the same device and
// inode, so the next start checks it. Where that can't be, the log says so.
func (st *Store) checkAtNextStart(key storage.StoreKey) {
	was, err := st.readBooted()
	if _, there := was.Whole[key]; err == nil && !there {
		return
	}
	if delete(was.Whole, key); err == nil {
		err = st.writeBooted(was)
	}
	if err != nil {
		oplog.Logf("git: the mark %s can't be read or written (%v): remove it, or the next start may not check the history in %s, which came back", st.StatePath(bootedName), err, st.repoOf(key).dir())
	}
}
