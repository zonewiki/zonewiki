// The switch of zonewiki space adopt (design-8 A7-A12 and A14, ordered
// as check F5 asks): the staged checkout compared with the folder and
// the folder's fingerprint taken, both without a lock; then the settings
// lock, under which every check is run again (the wiki's rows, the
// folder's file reads but the disk's, HEAD, the fingerprint, the name
// and the people); then the journal at switch, and the two renames
// (takeRenamePair): the folder into the archive, the staged repository
// into its place. From the journal's switch on the run only goes
// forward: a stop there is finished by a rerun of the same FOLDER
// (resumeMain), a signal waits for the switch's end.

package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/adopt"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/reformat"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// switchMain: A9 (unlocked), A7, A8, A10-A12 and A14 after a whole stage
// (its commit sha, its report rep, which the summary carries): exit 0,
// 3 where a check refuses (the stage removed, the folder as it was), 4
// for a stop before the journal's switch, 5 for one in it.
func (r *adoptRun) switchMain(wk *wiki.Wiki, sha string, rep *AdoptReport) int {
	folder := r.folderPath()
	staged := filepath.Join(adopt.StageDir(r.data, r.journal.N), "repo")
	var print string
	err := r.step("fingerprint", func() (err error) {
		print, err = adopt.Fingerprint(folder)
		return adoptDirty(err)
	})
	if err == nil {
		err = r.step("compare", func() error { return adopt.Compare(folder, staged, r.gitignoreAdded) })
	}
	if err == nil {
		err = r.step("lock", func() error { return nil })
	}
	if err != nil {
		return r.stageStopped(err)
	}
	sayFormatWait(wk, r.stderr)
	h, err := wk.Store.LockSettings()
	if err != nil {
		return r.stageStopped(reformat.Refused{{Word: "running", Text: fmt.Sprintf("the settings lock can't be had (%v)", err)}})
	}
	defer h.Unlock()
	err = r.step("recheck", func() error { return r.recheck(wk, folder, print) })
	if err == nil {
		err = r.toSwitch()
	}
	if err != nil {
		return r.stageStopped(err)
	}
	file := func() (string, error) { return wk.Spaces.AdoptSpaceFileOnHost(h, r.key, r.title, r.entries) }
	if code := r.switchOver(file); code != 0 {
		return code
	}
	r.summary(adoptSummary{Result: "adopted", Key: r.key, Branch: r.journal.Branch, Head: r.journal.Head, Adopted: sha, Archive: r.journal.Archive, AdoptReport: rep},
		"%s is adopted: its branch %s with Zonewiki's commit %s; the folder as it was is in %s", r.key, r.journal.Branch, sha, r.journal.Archive)
	return 0
}

// adoptDirty: a fingerprint that can't be taken as the dirty row's
// refusal (a file written just now, one that can't be read: never a
// fingerprint of less, check F3), nil for nil.
func adoptDirty(err error) error {
	if err == nil {
		return nil
	}
	return reformat.Refused{{Word: "dirty", Text: err.Error()}}
}

// stageStopped: a refusal or stop before the journal's switch, said
// after the stage and the journal are removed: exit 3 for a refusal, 4
// for a stop; the folder as it was.
func (r *adoptRun) stageStopped(err error) int {
	removed, _ := r.unstageHeld()
	var refused reformat.Refused
	if errors.As(err, &refused) {
		r.refused = append(r.refused, refused...)
		return r.sayRefused()
	}
	fmt.Fprintf(r.stderr, "stopped: %v: %s, the folder as it was\n", err, removed)
	return formatExitStaged
}

// recheck: A8, under the settings lock: the wiki's store and format rows
// (checkWiki), the folder's file reads (adopt.Check) but the disk's (the
// stage holds its room now, and renames take none), its HEAD and branch
// as staged (adopt.HeadStill), its fingerprint as before the compare,
// the archive's entry free, then the name and the people with the
// settings read again (checkRegistry); every reason collected.
func (r *adoptRun) recheck(wk *wiki.Wiki, folder, print string) error {
	r.refused = nil
	r.checkWiki(wk)
	_, refused := adopt.Check(r.data, folder)
	for _, ref := range refused {
		if ref.Word != "disk" {
			r.refused = append(r.refused, ref)
		}
	}
	var head reformat.Refusal
	switch err := adopt.HeadStill(folder, r.journal.Branch, r.journal.Head); {
	case errors.As(err, &head):
		r.refused = append(r.refused, head)
	case err != nil:
		r.refuse("head", "the folder's HEAD and branch can't be read again (%v)", err)
	}
	switch now, err := adopt.Fingerprint(folder); {
	case err != nil:
		r.refuse("dirty", "%v", err)
	case now != print:
		r.refuse("dirty", "the folder changed after it was compared with its history: run the adopt again once nothing writes in it")
	}
	archive := filepath.Join(r.data, filepath.FromSlash(adopt.ArchivePath(r.key, r.journal.At)))
	if there, err := pathThere(archive); there || err != nil {
		r.refuse("taken", "the archive's entry %s is there already, or can't be looked at (%v)", archive, err)
	}
	r.checkRegistry(wk)
	refused, r.refused = r.refused, nil
	if len(refused) > 0 {
		return refused
	}
	return nil
}

// toSwitch: A10, the journal at switch with the folder's archive,
// written under stop.running with switching set, so that a signal
// either removes the stage before it or lets the switch finish after it
// (onSignal); its fault point first.
func (r *adoptRun) toSwitch() error {
	if err := r.switchPoint("switch", adopt.JournalPath(r.data)); err != nil {
		return adoptStopped{fmt.Errorf("at switch: %w", err)}
	}
	r.stop.running.Lock()
	defer r.stop.running.Unlock()
	if r.stop.ctx.Err() != nil {
		return adoptStopped{errors.New("at switch: a signal came")}
	}
	j := r.journal
	j.Step, j.Archive = adopt.JournalSwitch, adopt.ArchivePath(r.key, r.journal.At)
	if err := adopt.WriteJournal(r.data, j); err != nil {
		return adoptStopped{fmt.Errorf("at switch: %w", err)}
	}
	r.journal = j
	r.switching.Store(true)
	return nil
}

// switchOver: A11-A14 from the journal at switch: each rename taken on
// as the folder has it (takeRenamePair), the key listed and the space's
// file written (switchList, file its write), then the stage's folder
// and the journal removed; 0, or 5 where a step fails, said with what
// to do. Its caller holds the settings lock it ran the checks under, to
// its end, and builds file on it (Spaces.AdoptSpaceFileOnHost): no
// space's file is written here but under that lock.
func (r *adoptRun) switchOver(file func() (left string, err error)) int {
	err := r.switchRenames()
	if err == nil {
		err = r.switchList(file)
	}
	if err == nil {
		err = r.switchPoint("done", adopt.JournalPath(r.data))
	}
	if err == nil {
		if said, removed := r.unstage(); !removed {
			err = errors.New(said)
		}
	}
	if err != nil {
		fmt.Fprintf(r.stderr, "stopped: switch: %v\nzonewiki space adopt: stopped in the switch of %s: run zonewiki space adopt %s again, which finishes it\n", err, r.key, r.key)
		r.summary(adoptSummary{Result: "stopped", Key: r.key}, "stopped in the switch: run zonewiki space adopt %s again", r.key)
		return formatExitSwitch
	}
	return 0
}

// switchList: A13: the journal says the list is written (Listed, which
// a rerun takes as the adopt's own writing: checkRegistry), the key put
// on .zone/repos by adopt with Zonewiki's commit (store.ListRepos), then
// the space's file by file, a file there left and said; each again
// where a run before was cut off between them.
func (r *adoptRun) switchList(file func() (string, error)) error {
	if !r.journal.Listed {
		if err := r.switchPoint("list", adopt.JournalPath(r.data)); err != nil {
			return err
		}
		j := r.journal
		j.Listed = true
		if err := adopt.WriteJournal(r.data, j); err != nil {
			return fmt.Errorf("at list: %w", err)
		}
		r.journal = j
	}
	if err := store.ListRepos(r.data, false, store.RepoMade{Key: r.journal.Key, How: store.RepoByAdopt, Sha: r.journal.Adopted}); err != nil {
		return fmt.Errorf("at list: %w", err)
	}
	if err := r.switchPoint("file", adopt.JournalPath(r.data)); err != nil {
		return err
	}
	left, err := file()
	if err != nil {
		return fmt.Errorf("the space's file: %w", err)
	}
	if left != "" {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: %s has a space's file already (written by the run before, or by hand): left as it is, %s; zonewiki space list shows its members\n", r.journal.Key, left)
	}
	return nil
}

// switchRenames: the journal's two renames, A11 the folder into its
// archive, A12 the staged repository into the folder's place, each
// taken on as the folder has it (takeRenamePair: done ones passed, one
// whose source and target are both there or both gone refused).
func (r *adoptRun) switchRenames() error {
	stage, err := filepath.Rel(r.data, filepath.Join(adopt.StageDir(r.data, r.journal.N), "repo"))
	if err != nil {
		return err
	}
	folder := r.folderRel()
	rs := []formatRename{{From: folder, To: r.journal.Archive}, {From: filepath.ToSlash(stage), To: folder}}
	by := renameCaller{archive: path.Dir(r.journal.Archive), command: "the adopt", point: r.switchPoint}
	for i := range rs {
		if err := takeRenamePair(r.data, rs, i, by); err != nil {
			return err
		}
	}
	return nil
}

// switchPoint: a point of the switch, where a test stops the run
// (atStep) and the fault matrix's build kills it (atomicfile.Fault,
// adopt:<n>). Unlike step it never takes stop.running: once the journal
// says switch a signal's cleanup holds it while it waits for the end.
func (r *adoptRun) switchPoint(step, at string) error {
	if err := atomicfile.Fault("adopt", at); err != nil {
		return err
	}
	if r.atStep != nil {
		return r.atStep(step)
	}
	return nil
}

// resumeMain: a rerun of the FOLDER whose adopt was cut off in its
// switch (journal j), with the journal's entries and title (resumeWords):
// it goes on at A11 under the settings lock, once the rows that don't
// read the folder (which may be in the archive already) are run again
// under it: the wiki's (checkWiki), the name and the people
// (checkRegistry); 0 once it is finished, 3 where those refuse (the
// journal left at switch), 5 where it stops again. A dry run is refused.
func (r *adoptRun) resumeMain(wk *wiki.Wiki, j adopt.Journal) int {
	if r.dryRun {
		r.refuse("format", "the adopt of %s was cut off in its switch, which a dry run doesn't finish: run zonewiki space adopt %s without --dry-run", j.Key, j.Key)
	}
	if r.resumeWords(j); len(r.refused) > 0 {
		return r.sayRefused()
	}
	r.journal, r.resuming = j, true
	done := r.onSignal()
	defer done()
	sayFormatWait(wk, r.stderr)
	h, err := wk.Store.LockSettings()
	if err != nil {
		fmt.Fprintf(r.stderr, "stopped: the settings lock can't be had (%v): run zonewiki space adopt %s again\n", err, j.Key)
		return formatExitSwitch
	}
	defer h.Unlock()
	if r.checkWiki(wk); len(r.refused) == 0 {
		r.checkRegistry(wk)
	}
	if len(r.refused) > 0 {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: the adopt of %s stays cut off in its switch (its journal %s): run it again once nothing below refuses\n", j.Key, adopt.JournalPath(r.data))
		return r.sayRefused()
	}
	r.stop.running.Lock()
	r.switching.Store(true)
	r.stop.running.Unlock()
	file := func() (string, error) { return wk.Spaces.AdoptSpaceFileOnHost(h, j.Key, r.title, r.entries) }
	if code := r.switchOver(file); code != 0 {
		return code
	}
	r.summary(adoptSummary{Result: "adopted", Key: j.Key, Branch: j.Branch, Head: j.Head, Adopted: j.Adopted, Archive: j.Archive},
		"the switch of the adopt of %s a run before began is finished; the folder as it was is in %s", j.Key, j.Archive)
	return 0
}

// resumeWords: a resume's entries and title are the journal's: those the
// rerun gives must be the same (each one that differs refuses, both
// named), those it leaves out are taken from the journal; added to
// r.refused.
func (r *adoptRun) resumeWords(j adopt.Journal) {
	given := make([]string, len(r.entries))
	for i, e := range r.entries {
		given[i] = e.String()
	}
	switch {
	case len(given) == 0:
		for _, w := range j.Entries {
			e, ok := people.ParseSpaceEntry(w)
			if !ok {
				r.refuse("format", "adopt's journal %s names %q, which is no space's entry", adopt.JournalPath(r.data), w)
			}
			r.entries = append(r.entries, e)
		}
	case !slices.Equal(slices.Sorted(slices.Values(given)), slices.Sorted(slices.Values(j.Entries))):
		r.refuse("members", "the adopt of %s was cut off in its switch with the entries %s, not %s: run it again with those, or with none", j.Key, adoptWordsSaid(j.Entries), adoptWordsSaid(given))
	}
	switch {
	case r.title == "":
		r.title = j.Title
	case r.title != j.Title:
		r.refuse("name", "the adopt of %s was cut off in its switch with the title %q, not %q: run it again with that title, or with none", j.Key, j.Title, r.title)
	}
}

// adoptWordsSaid: entries as a rerun gives them (+alice:owns, …), or
// "none".
func adoptWordsSaid(entries []string) string {
	if len(entries) == 0 {
		return "none"
	}
	return "+" + strings.Join(entries, " +")
}

// signalInSwitch: what onSignal's cleanup does first: in the switch,
// finish it (the run ends as it would); before a resume has the lock,
// end with exit 5, nothing changed. It returns only where neither, and
// the stage is removed then.
func (r *adoptRun) signalInSwitch() {
	switch {
	case r.switching.Load():
		fmt.Fprintln(r.stderr, "zonewiki space adopt: a signal in the switch: finishing the switch first, which is renames alone…")
		select {} // the run ends when the switch does
	case r.resuming:
		fmt.Fprintf(r.stderr, "stopped: signal: the adopt of %s is still cut off in its switch: run it again\n", r.journal.Key)
		os.Exit(formatExitSwitch)
	}
}
