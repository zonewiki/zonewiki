// The work after an import's upload (Importing pages in
// docs/spec/editor.md): the zip unpacked, converted and its report kept
// (import.json), in the background, so that no proxy's timeout cuts off a
// long one's answer and its uploader sees how far it is. One runs at a time
// in the wiki, whoever's: an import holds all its pages' texts in memory.

package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/oplog"
	"zonewiki/internal/refusal"
)

// ImportState: how far an import's work is: the step, and of what it counts
// how many of how many are done (Total 0: no count yet), in Unit ("files");
// or Err, why it failed.
type ImportState struct {
	Step        string
	Done, Total int
	Unit        string
	Err         error
}

// ImportJob: an uploaded zip being unpacked and converted.
type ImportJob struct {
	id, user string
	ctx      context.Context
	cancel   context.CancelFunc
	ended    chan struct{}

	mu    sync.Mutex
	state ImportState // its Err only once ended
	at    time.Time   // when it ended
}

// Wait waits for the job's end: nil where its import waits for Import, else
// what refused it.
func (j *ImportJob) Wait() error {
	<-j.ended
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state.Err
}

func (j *ImportJob) say(s ImportState) {
	j.mu.Lock()
	j.state = s
	j.mu.Unlock()
}

// running: whether j is a job that hasn't ended.
func (j *ImportJob) running() bool {
	if j == nil {
		return false
	}
	select {
	case <-j.ended:
		return false
	default:
		return true
	}
}

// ImportUpload: a zip taken in, to be unpacked and converted (StartImport):
// the file Zip in Waiting's folder, Size bytes long, called Name (without its
// ending) by its uploader.
type ImportUpload struct {
	Waiting WaitingImport
	Options mdimport.Options
	Zip     string
	Size    int64
	Name    string
}

// StartImport starts the work on user's upload up, whose folder is the job's
// from here on: removed where anything refuses the import. It takes the place
// of the user's other imports, waiting or worked on.
func (wk *Wiki) StartImport(user access.Asker, up ImportUpload) *ImportJob {
	ctx, cancel := context.WithCancel(context.Background())
	j := &ImportJob{id: up.Waiting.ID, user: up.Waiting.User, ctx: ctx, cancel: cancel, ended: make(chan struct{})}
	wk.ImportsMu.Lock()
	for id, other := range wk.ImportsMu.jobs {
		if access.UploadedBy(user, other.user) {
			other.cancel()
			delete(wk.ImportsMu.jobs, id)
		}
	}
	if wk.ImportsMu.jobs == nil {
		wk.ImportsMu.jobs = map[string]*ImportJob{}
	}
	wk.ImportsMu.jobs[j.id] = j
	wk.ImportsMu.working.Add(1)
	wk.dropImportsOf(user) // in the same hold: none that a newer upload finished meanwhile
	wk.ImportsMu.Unlock()
	go func() {
		defer wk.ImportsMu.working.Done()
		report, err := wk.workImport(j, up)
		wk.endImport(j, up, report, err)
	}()
	return j
}

// endImport ends j with its work's report, kept as import.json, or err, and
// its folder goes. Under one hold of the lock a Cancel takes: cancelled
// before, it never waits; after, Cancel finds it waiting. A failed job stays
// to be asked why (ImportWork), for an hour at most (SweepImports) and until
// its user's next upload; a cancelled one goes at once.
func (wk *Wiki) endImport(j *ImportJob, up ImportUpload, report []byte, err error) {
	wk.ImportsMu.Lock()
	defer wk.ImportsMu.Unlock()
	if j.ctx.Err() != nil {
		err = refusal.Refuse(MsgImportGone)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(up.Waiting.Dir(wk), "import.json"), report, 0o600)
	}
	if err != nil {
		_ = os.RemoveAll(up.Waiting.Dir(wk))
		if _, ok := refusal.RefusalOf(err); !ok {
			oplog.Logf("an import's zip couldn't be unpacked and checked: %v", err)
		}
	}
	j.mu.Lock()
	j.state.Err, j.at = err, wk.Store.Now()
	j.mu.Unlock()
	if (err == nil || j.ctx.Err() != nil) && wk.ImportsMu.jobs[j.id] == j {
		delete(wk.ImportsMu.jobs, j.id)
	}
	if wk.ImportEnded != nil {
		wk.ImportEnded()
	}
	j.cancel()
	close(j.ended)
}

// workImport: the work of j, in its turn, and what import.json is to hold: a
// panic in it (a converter's bug) is its error, as it would be a request's,
// never the server's end.
func (wk *Wiki) workImport(j *ImportJob, up ImportUpload) (report []byte, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("the import's work panicked: %v", p)
		}
	}()
	j.say(ImportState{Step: "Waiting for another import"})
	select {
	case wk.importTurn <- struct{}{}:
		defer func() { <-wk.importTurn }()
	case <-j.ctx.Done():
		return nil, j.ctx.Err()
	}
	wi := up.Waiting
	j.say(ImportState{Step: "Unpacking"})
	err = wk.UnpackImport(&wi, up.Zip, up.Size, up.Name, func(done, total int) error {
		j.say(ImportState{Step: "Unpacking", Done: done, Total: total, Unit: "files"})
		return j.ctx.Err()
	})
	if rmErr := os.Remove(up.Zip); err == nil && rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) {
		err = rmErr
	}
	if err != nil {
		return nil, err
	}
	j.say(ImportState{Step: "Checking the pages"})
	opts := up.Options
	opts.Progress = func(done, total int) error {
		j.say(ImportState{Step: "Checking the pages", Done: done, Total: total, Unit: "pages"})
		return j.ctx.Err()
	}
	plan, err := wk.ConvertImport(wi, opts)
	if err != nil {
		return nil, err
	}
	if err := wk.Store.CheckRoom(PlanSize(plan, os.DirFS(wi.Notes(wk)))); err != nil {
		return nil, err
	}
	wi.At = wk.Store.Now()
	wi.KeepReport(plan)
	return json.Marshal(wi)
}

// ImportsBusy: an upload is being unpacked and converted, or waits its turn,
// so the process doesn't exit when idle (web's idleLongEnough).
func (wk *Wiki) ImportsBusy() bool {
	wk.ImportsMu.Lock()
	defer wk.ImportsMu.Unlock()
	for _, j := range wk.ImportsMu.jobs {
		if j.running() {
			return true
		}
	}
	return false
}

// ImportWork: how far the work on user's upload id is, or why it failed;
// ok false where no work is known by it: another's, one never there,
// or one that ended well and waits (UserImport).
func (wk *Wiki) ImportWork(user access.Asker, id string) (state ImportState, ok bool) {
	wk.ImportsMu.Lock()
	defer wk.ImportsMu.Unlock()
	j := wk.ImportsMu.jobs[id]
	if j == nil || !access.UploadedBy(user, j.user) {
		return ImportState{}, false
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.state, true
}

// CancelImportWork stops the work on user's upload id, whose folder goes as
// it ends; false where none is under way.
func (wk *Wiki) CancelImportWork(user access.Asker, id string) bool {
	wk.ImportsMu.Lock()
	defer wk.ImportsMu.Unlock()
	j := wk.ImportsMu.jobs[id]
	if !j.running() || !access.UploadedBy(user, j.user) {
		return false
	}
	j.cancel()
	delete(wk.ImportsMu.jobs, id)
	return true
}

// sweepImportWork forgets the failed jobs of which no one asked why within the
// hour. ImportsMu is held.
func (wk *Wiki) sweepImportWork() {
	for id, j := range wk.ImportsMu.jobs {
		if !j.running() && wk.Store.Now().Sub(j.at) > importWait {
			delete(wk.ImportsMu.jobs, id)
		}
	}
}

// stopImports ends the work on every upload and waits for it.
func (wk *Wiki) stopImports() {
	wk.ImportsMu.Lock()
	for _, j := range wk.ImportsMu.jobs {
		j.cancel()
	}
	wk.ImportsMu.Unlock()
	wk.ImportsMu.working.Wait()
}
