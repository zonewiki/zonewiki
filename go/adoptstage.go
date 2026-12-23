// The stage of zonewiki space adopt (design-8 A2-A6): the folder's
// branch laid out as a skeleton with none of its .git's config, fetched
// from there into a repository Zonewiki makes itself under
// .zone/adopt/<n>/, checked there (4.2), checked out and given
// Zonewiki's commit. No git ever runs in or on the folder: git's runs
// are the store's (store.StagedRepo), the skeleton's files adopt's. A
// stop before the switch leaves the folder as it was; the stage and
// the journal go, by a signal's cleanup or by the next run.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"zonewiki/internal/adopt"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/reformat"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// adoptStopped: why a stage stopped that is no refusal (a fault point,
// a signal, a file that can't be written): said after the stage is
// removed, exit 4.
type adoptStopped struct{ error }

// stageMain: A2 to A6, the journal written (only by the holder of
// adopt's lock, which main holds), the stage's report said first
// (adoptreport.go; the head's paths judged by the space's store's
// rules); then the switch (switchMain, its summary carrying the
// report for --json, design-8 4.4), or for a dry run the stage
// removed again and what it made said: exit 0, 3 for a refusal of 4.2
// (the stage removed), 4 for a stop.
func (r *adoptRun) stageMain(wk *wiki.Wiki) int {
	done := r.onSignal()
	defer done()
	sha, rep, err := r.stage(wk.Access.SpaceStoreRules(r.key))
	if err != nil {
		return r.stageStopped(err)
	}
	if !r.json {
		for _, line := range rep.facts() {
			fmt.Fprintf(r.stdout, "adopt: %s\n", line)
		}
	}
	if !r.dryRun {
		return r.switchMain(wk, sha, &rep)
	}
	if removed, ok := r.unstageHeld(); !ok {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: %s\n", removed)
	}
	r.summary(adoptSummary{Result: "dry-run", Key: r.key, Branch: r.found.Branch, Head: r.found.Head, Adopted: sha, AdoptReport: &rep},
		"nothing refuses adopting %s: its branch %s at %s, staged with Zonewiki's commit %s; a run without --dry-run adopts it", r.key, r.found.Branch, r.found.Head, sha)
	return 0
}

// stage: A2-A6 (design-8 section 3), each step a fault point: the sha
// of Zonewiki's commit and the report of the checked-out head (its
// paths judged by rules), or a refusal (reformat.Refused) or a stop.
func (r *adoptRun) stage(rules storage.NameRules) (string, AdoptReport, error) {
	var head []store.TreeEntry
	var rep AdoptReport
	if err := r.step("journal", func() error { return adopt.WriteJournal(r.data, r.journal) }); err != nil {
		return "", rep, err
	}
	stage := adopt.StageDir(r.data, r.journal.N)
	skel, dir := filepath.Join(stage, "skeleton"), filepath.Join(stage, "repo")
	repo := store.StagedRepo{Dir: dir, Ctx: r.stop.ctx, Sync: r.sync}
	folder := r.folderPath()
	steps := []struct {
		name string
		run  func() error
	}{
		{"stage", func() error { return os.MkdirAll(stage, 0o700) }},
		{"skeleton", func() error { return adopt.MakeSkeleton(folder, skel, r.found.Branch, r.found.Head) }},
		{"init", func() error {
			if err := os.Mkdir(dir, 0o700); err != nil {
				return err
			}
			return repo.Init()
		}},
		{"fetch", func() error { return adoptGitRefused(repo.FetchSkeleton(skel, r.found.Branch)) }},
		{"checks", func() (err error) { head, err = r.checkStaged(repo); return err }},
		{"checkout", repo.CheckOut},
		{"report", func() (err error) { rep, err = adoptReportOf(repo, head, rules, r.adoptReaders()); return err }},
	}
	for _, s := range steps {
		if err := r.step(s.name, s.run); err != nil {
			return "", rep, err
		}
	}
	var sha string
	err := r.step("commit", func() (err error) {
		sha, err = r.commitAdopted(repo)
		return errors.Join(err, os.RemoveAll(skel))
	})
	if err != nil {
		return "", rep, err
	}
	r.journal.Head, r.journal.Adopted = r.found.Head, sha
	return sha, rep, r.step("staged", func() error {
		if r.sync { // the switch renames it into place whole, and git init's HEAD and config are never synced
			if err := atomicfile.SyncTree(dir); err != nil {
				return err
			}
		}
		return adopt.WriteJournal(r.data, r.journal)
	})
}

// step: the stage's step name, after its fault point (atomicfile.Fault
// "adopt") and a test's atStep, run with stop.running held, so that a
// signal's cleanup never runs beside it; once a signal has come, it
// waits for the cleanup's exit rather than go on.
func (r *adoptRun) step(name string, run func() error) error {
	if err := atomicfile.Fault("adopt", name); err != nil {
		return adoptStopped{fmt.Errorf("at %s: %w", name, err)}
	}
	if r.atStep != nil {
		if err := r.atStep(name); err != nil {
			return adoptStopped{err}
		}
	}
	r.stop.running.Lock()
	err := run()
	r.stop.running.Unlock()
	if r.stop.ctx.Err() != nil {
		select {} // the signal's cleanup removes the stage and exits
	}
	var refused reformat.Refused
	if err != nil && !errors.As(err, &refused) {
		return adoptStopped{fmt.Errorf("at %s: %w", name, err)}
	}
	return err
}

// adoptGitRefused: a git error of the stage as the git row's refusal
// (design-8 4.2: a damaged object, a ref name git refuses, SHA-256
// objects), nil for nil.
func adoptGitRefused(err error) error {
	if err == nil {
		return nil
	}
	return reformat.Refused{{Word: "git", Text: fmt.Sprintf("the history can't be fetched from its copy without the folder's config: %v", err)}}
}

// checkStaged: A5, 4.2's rows asked of the staged repository: the head's
// listing (submodules, special, tree, collision), its .gitattributes
// (filters) and its authors; every reason collected. A git that fails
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
	switch zone, err := store.ZoneAuthorsIn(repo.Ctx, repo.Dir); {
	case err != nil:
		refused = append(refused, reformat.Refusal{Word: "authors", Text: err.Error()})
	case zone:
		refused = append(refused, reformat.Refusal{Word: "authors", Text: "a commit of the history is by a user of a Zonewiki (…@zone>, …@leaf>), whom this wiki's users aren't known to be: such a history can't be adopted yet"})
	}
	if len(refused) > 0 {
		return nil, refused
	}
	return entries, nil
}

// commitAdopted: A6's commit in the checked-out stage: a .gitignore
// where its top has none (the store keeps one: place.StoreKeeps), then
// Zonewiki's commit, its key in the trailer, at the journal's date.
func (r *adoptRun) commitAdopted(repo store.StagedRepo) (string, error) {
	var add []string
	gitignore := filepath.Join(repo.Dir, place.StoreIgnoreFile)
	switch _, err := os.Lstat(gitignore); {
	case errors.Is(err, fs.ErrNotExist):
		if err := os.WriteFile(gitignore, nil, 0o666); err != nil {
			return "", err
		}
		add, r.gitignoreAdded = append(add, place.StoreIgnoreFile), true
	case err != nil:
		return "", err
	}
	msg := commitwords.SpaceAdopted.Say() + "\n\n" + history.SpaceTrailerKey + ": " + r.key
	return repo.CommitAdopted(msg, r.journal.At, add...)
}

// newJournal: the journal of this run's stage (A2): a stage cut off
// before for the same key (stale, staged) gives its date, so that a
// second stage of the same head makes the same sha; else now. The
// stage's number is one not there, and past the stale one's, so a git
// the cut-off run left running never writes into this stage.
func (r *adoptRun) newJournal(stale *adopt.Journal) error {
	n, err := adopt.NextStage(r.data)
	if err != nil {
		return err
	}
	at := time.Now().Unix()
	if stale != nil {
		at, n = stale.At, max(n, stale.N+1)
	}
	entries := make([]string, len(r.entries))
	for i, e := range r.entries {
		entries[i] = e.String()
	}
	r.journal = adopt.Journal{Key: r.key, Folder: r.key, N: n, Step: adopt.JournalStage, At: at, Branch: r.found.Branch, Entries: entries, Title: r.title}
	return nil
}

// unstageHeld: unstage with stop.running held, so never beside a
// signal's cleanup (which unstages too).
func (r *adoptRun) unstageHeld() (said string, removed bool) {
	r.stop.running.Lock()
	defer r.stop.running.Unlock()
	return r.unstage()
}

// unstage: the stage and the journal of r.journal removed, so the wiki
// is as it was; what it did as a stop says it, and whether both went.
func (r *adoptRun) unstage() (said string, removed bool) {
	stage := adopt.StageDir(r.data, r.journal.N)
	if err := os.RemoveAll(stage); err != nil {
		return fmt.Sprintf("the stage %s is left (%v): remove it by hand", stage, err), false
	}
	_ = os.Remove(filepath.Dir(stage)) // .zone/adopt where no other stage is left in it; one left keeps it, and an empty one left is no state
	if err := os.Remove(adopt.JournalPath(r.data)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Sprintf("the journal %s is left (%v): remove it by hand", adopt.JournalPath(r.data), err), false
	}
	return "the stage is removed", true
}

// onSignal: SIGINT and SIGTERM taken for the run (onInterruptExit;
// r.stop its stop): before the switch they end the git that runs,
// remove the stage and the journal and exit 4, the folder as it was;
// in the switch, or waiting to resume one, signalInSwitch's. What it
// returns ends the watch.
func (r *adoptRun) onSignal() func() {
	stop, done := onInterruptExit(formatExitStaged, nil, func() {
		r.signalInSwitch()
		said, _ := r.unstage()
		fmt.Fprintf(r.stderr, "stopped: signal: the adopt was stopped before its switch: %s, the folder as it was\n", said)
	}, os.Interrupt, syscall.SIGTERM)
	r.stop = stop
	return done
}
