// The stage of zonewiki space adopt: the source's branch laid out as a
// skeleton with none of its .git's config, fetched from there into a
// repository Zonewiki makes itself in a temp folder of the wiki's
// (store.AdoptTemp), checked there, checked out and given Zonewiki's
// commit. No git ever runs in or on the source, and nothing is written
// there: git's runs are the store's (store.StagedRepo), the skeleton's
// files adopt's copies. A stop here leaves the wiki as it was; the temp
// folder goes, by a signal's cleanup, or by the next start or run.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"zonewiki/internal/adopt"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptStopped: why a stage stopped that is no refusal (a fault point,
// a file that can't be written): said after the temp folder is removed,
// exit 4.
type adoptStopped struct{ error }

// stageMain: the stage, then its report said (adoptreport.go: who will
// read what, before anyone can), then for a dry run the temp folder
// removed, else the space put in place (placeMain). Exit 0, 3 for a
// refusal, 4 for a stop, 5 for one as it was put in place.
func (r *adoptRun) stageMain(wk *wiki.Wiki) int {
	r.onSignal()
	defer r.unwatch()
	rep, err := r.stage(wk)
	if err != nil {
		return r.stageStopped(err)
	}
	if !r.json {
		for _, line := range append(rep.facts(), r.takenLine()) {
			fmt.Fprintf(r.stdout, "adopt: %s\n", line)
		}
	}
	if !r.dryRun {
		return r.placeMain(wk, &rep)
	}
	if said, removed := r.dropTemp(); !removed {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: %s\n", said)
	}
	r.summary(adoptSummary{Result: "dry-run", Key: r.key, Source: r.source, Branch: r.found.Branch, Head: r.found.Head, AdoptReport: &rep},
		"nothing refuses adopting %s as %s; a run without --dry-run adopts it", r.source, r.key)
	return 0
}

// takenLine: the report's line of what of the source is taken: Zonewiki
// didn't look for the rest, as telling it takes a git on the source.
func (r *adoptRun) takenLine() string {
	return fmt.Sprintf("taken: the branch %s at %s. Not taken: files not committed there (those git ignores too) or changed by a filter, ident or a sparse checkout alone, other branches, tags. Zonewiki didn't look whether there are any",
		r.found.Branch, r.found.Head)
}

// staged: the repository in the temp folder, its git ended by a signal.
func (r *adoptRun) staged() store.StagedRepo {
	return store.StagedRepo{Dir: r.temp.Repo(), Ctx: r.stop.ctx, Sync: r.sync}
}

// stage: the temp folder made and the source's branch staged in it, each
// step a fault point: the report of the checked-out head (its paths judged
// by the space's store's rules), or a refusal (adopt.Refused) or a stop.
func (r *adoptRun) stage(wk *wiki.Wiki) (rep AdoptReport, err error) {
	var head []store.TreeEntry
	steps := []struct {
		name string
		run  func() error
	}{
		{"stage", func() (err error) { r.temp, err = wk.Store.NewAdoptTemp(); return err }},
		{"skeleton", func() error {
			return adopt.MakeSkeleton(r.found, r.temp.Skeleton())
		}},
		{"init", func() error {
			if err := os.Mkdir(r.temp.Repo(), 0o700); err != nil {
				return err
			}
			return r.staged().Init()
		}},
		{"fetch", func() error { return adoptGitRefused(r.staged().FetchSkeleton(r.temp.Skeleton(), r.found.Branch)) }},
		{"checks", func() (err error) { head, err = r.checkStaged(r.staged()); return err }},
		{"checkout", func() error { return r.staged().CheckOut() }},
		{"report", func() (err error) {
			rep, err = adoptReportOf(r.staged(), head, wk.Access.SpaceStoreRules(r.key), r.adoptReaders())
			return err
		}},
	}
	for _, s := range steps {
		if err := r.step(s.name, s.run); err != nil {
			return rep, err
		}
	}
	return rep, nil
}

// commit: Zonewiki's commit made on the staged head, the skeleton removed,
// and the repository's line of the list written beside it once it is synced
// (store.AdoptTemp's Ready): the line.
func (r *adoptRun) commit() (made store.RepoMade, err error) {
	err = r.step("commit", func() error {
		sha, err := r.commitAdopted(r.staged())
		made = store.RepoMade{Key: r.key, How: store.RepoByAdopt, Sha: sha}
		return errors.Join(err, os.RemoveAll(r.temp.Skeleton()))
	})
	if err == nil {
		err = r.step("staged", func() error { return r.temp.Ready(made) })
	}
	return made, err
}

// step: the stage's step name, after its fault point (atomicfile.Fault
// "adopt") and a test's atStep, run with stop.running held, so that a
// signal's cleanup never runs beside it; once a signal has come, it
// waits for the cleanup's exit rather than go on.
func (r *adoptRun) step(name string, run func() error) error {
	if err := r.point(name); err != nil {
		return adoptStopped{err}
	}
	r.stop.running.Lock()
	err := run()
	r.stop.running.Unlock()
	if r.stop.ctx.Err() != nil && !r.placing {
		select {} // the signal's cleanup removes the temp folder and exits
	}
	var refused adopt.Refused
	if err != nil && !errors.As(err, &refused) {
		return adoptStopped{fmt.Errorf("at %s: %w", name, err)}
	}
	return err
}

// adoptGitRefused: a git error of the stage as the git row's refusal
// (a damaged object, one gone since, a ref name git refuses, SHA-256
// objects), nil for nil.
func adoptGitRefused(err error) error {
	if err == nil {
		return nil
	}
	return adopt.Refused{{Word: "git", Text: fmt.Sprintf("the history can't be fetched from its copy without the source's config: %v. If git worked in the source meanwhile, run it again", err)}}
}

// checkStaged: the rows asked of the staged repository: the head's
// listing (submodules, special, tree, collision), its .gitattributes
// (filters), its authors and co-authors; every reason collected. A git that fails
// refuses, never reads as nothing found (F3). The head's listing too,
// which the report counts.
func (r *adoptRun) checkStaged(repo store.StagedRepo) ([]store.TreeEntry, error) {
	entries, err := repo.ListHead()
	if err != nil {
		return nil, adoptGitRefused(err)
	}
	refused, attributes := adopt.TreeRefusals(entries)
	texts := map[string][]byte{}
	for _, e := range attributes {
		if texts[e.Path], err = repo.ReadBlob(e.ID); err != nil {
			return nil, adoptGitRefused(err)
		}
	}
	refused = append(refused, adopt.AttributesRefuse(texts)...)
	author, coAuthor, err := store.ZoneAuthorsIn(repo.Ctx, repo.Dir)
	if err != nil {
		refused = append(refused, adopt.Refusal{Word: "authors", Text: err.Error()})
	}
	if author != "" {
		refused = append(refused, adopt.Refusal{Word: "authors", Text: fmt.Sprintf("a commit of the history is by a user of a Zonewiki (…@zone>, …@leaf>; the first: %s), whom this wiki's users aren't known to be: such a history can't be adopted yet", author)})
	}
	if coAuthor != "" {
		refused = append(refused, adopt.Refusal{Word: "authors", Text: fmt.Sprintf("a commit of the history names a user of a Zonewiki as its co-author (a line Co-authored-by: … <…@zone>, <…@leaf>; the first: %s), whom this wiki's users aren't known to be: such a history can't be adopted yet", coAuthor)})
	}
	if len(refused) > 0 {
		return nil, refused
	}
	return entries, nil
}

// commitAdopted: the commit in the checked-out stage: a .gitignore
// where its top has none (the store keeps one: place.StoreKeeps), then
// Zonewiki's commit, its key in the trailer.
func (r *adoptRun) commitAdopted(repo store.StagedRepo) (string, error) {
	var add []string
	gitignore := filepath.Join(repo.Dir, place.StoreIgnoreFile)
	switch _, err := os.Lstat(gitignore); {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.WriteFile(gitignore, nil, 0o666); err != nil {
			return "", err
		}
		add = append(add, place.StoreIgnoreFile)
	case err != nil:
		return "", err
	}
	msg := history.WithTrailers(commitwords.SpaceAdopted.Say(), []string{history.SpaceTrailerKey + ": " + r.key})
	return repo.CommitAdopted(msg, time.Now().Unix(), add...)
}

// dropTemp: the run's temp folder removed, never beside a signal's
// cleanup, which does it too (stop.running, but once the space is put in
// place, when no cleanup runs); what it did, as a stop says it, and
// whether the folder went.
func (r *adoptRun) dropTemp() (said string, removed bool) {
	if !r.placing {
		r.stop.running.Lock()
		defer r.stop.running.Unlock()
	}
	return r.removeTemp()
}

// removeTemp: dropTemp, stop.running held or no cleanup to come.
func (r *adoptRun) removeTemp() (said string, removed bool) {
	if r.temp == nil {
		return "nothing was staged", true
	}
	if err := r.temp.Remove(); err != nil {
		return fmt.Sprintf("the temp folder of the adopt is left (%v): the next start or adopt removes it", err), false
	}
	return "the temp folder of the adopt is removed", true
}

// onSignal: SIGINT and SIGTERM taken for the run (onInterruptExit; r.stop
// its stop) until r.unwatch: they end the git that runs, remove the temp
// folder and exit 4, the wiki and the source as they were. One that comes
// as the watch ends (endWatch) does nothing: the run goes on to its end.
func (r *adoptRun) onSignal() {
	stop, done := onInterruptExit(adoptExitStopped, func() {
		if r.placing {
			select {} // the run ends the process
		}
		said, _ := r.removeTemp()
		fmt.Fprintf(r.stderr, "stopped: signal: %s; nothing in the wiki changed, and %s is as it was\n", said, r.source)
	}, os.Interrupt, syscall.SIGTERM)
	r.stop, r.unwatch = stop, sync.OnceFunc(done)
}
