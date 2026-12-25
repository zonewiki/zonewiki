// The end of zonewiki space adopt: the staged repository put in place as
// the space. Under the settings lock, held exclusively from the last check
// to the space's file, in this order: the key's line on .zone/repos, the
// rename into the space's place (both store.AdoptTemp's Place), the space's
// file. The file comes last: until it is there nobody reads the space, and
// a member could write into it before its repository was there. A stop
// before the line changed nothing; after it the next start or run puts the
// repository in place (Store.FinishAdopts), and a second run of the same
// command writes the file (checkCut).

package main

import (
	"errors"
	"fmt"
	"zonewiki/internal/adopt"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// checkCut: the check of a second run, where an adopt cut off before the
// space's file left the repository in place (cut, its line of the list;
// the zero one: none did). Only this source's own is finished: Zonewiki's
// commit is still that repository's last, its files are that commit's
// (Store.AdoptedHead), and it lies on the source's head. Else refused, as this run's entries would read a
// history its report doesn't tell of: another source's, or the pages of a
// space adopted long ago that lost its file. Asked once the source's head
// is known.
func (r *adoptRun) checkCut(wk *wiki.Wiki, cut store.RepoMade) {
	r.cut = cut
	if cut.Key == "" || r.found.Head == "" {
		return
	}
	from, err := wk.Store.AdoptedHead(cut)
	switch {
	case err != nil && r.kind == adopt.KindPersonal:
		r.refuse("taken", "%s is there already. If an earlier adopt put it there and its pages and their history are as they should be, nothing needs doing. Otherwise: %v", r.key, err)
	case err != nil:
		r.refuse("taken", "%s was adopted already, and %v. If this is no adopt cut off but a space that lost its file, restore that file from a backup instead", r.key, err)
	case from != r.found.Head:
		r.refuse("taken", "%s holds the history of the commit %s, which an adopt put there, and %s is at %s. To finish that adopt, "+
			"give a clone of its source set to that commit; to adopt this one, stop Zonewiki, move %s out of the wiki's folder, take its line out of .zone/%s, then adopt again",
			r.key, from, r.source, r.found.Head, r.folderPath(), store.ReposListName)
	}
}

// homeFinished: a personal space an adopt cut off left in place, which has
// no file to write: it is adopted, and the run says so; exit 0.
func (r *adoptRun) homeFinished() int {
	r.summary(adoptSummary{Result: "adopted", Key: r.key, Source: r.source, Branch: r.found.Branch, Head: r.found.Head, Adopted: r.cut.Sha},
		"%s is adopted: its commit %s was put in place by a run before", r.key, r.found.Head)
	return 0
}

// placeMain: the staged repository committed and put in place, or for a
// second run only the space's file written; rep is the report the summary
// carries for --json. Exit 0, 3 where a check refuses, 4 for a stop that
// left the wiki as it was, 5 for one after the key was listed.
func (r *adoptRun) placeMain(wk *wiki.Wiki, rep *AdoptReport) int {
	made, err := r.cut, error(nil)
	if made.Key == "" {
		made, err = r.commit()
	}
	if err == nil {
		err = r.endWatch()
	}
	if err != nil {
		return r.stageStopped(err)
	}
	h, err := wk.Store.LockSettings()
	if err != nil {
		return r.stageStopped(adopt.Refused{{Word: "running", Text: fmt.Sprintf("the settings lock can't be had (%v)", err)}})
	}
	defer h.Unlock()
	if err := r.recheck(wk); err != nil {
		return r.stageStopped(err)
	}
	if r.cut.Key == "" {
		if err = r.point("list"); err == nil {
			err = r.temp.Place(h, made)
		}
		if err != nil {
			if _, listed, lerr := wk.Store.RepoListed(r.key); lerr == nil && !listed {
				return r.stageStopped(adoptStopped{err})
			}
			return r.placeStopped(err, "")
		}
	}
	if err = r.point("file"); err == nil {
		err = wk.Spaces.AdoptSpaceFileOnHost(h, r.key, r.title, r.entries)
	}
	if _, laid := refusal.RefusalOf(err); laid { // since recheck: the next run refuses it too
		file := people.SpaceFileName(spaces.SpaceFileOf(r.key))
		return r.placeStopped(fmt.Errorf("something lies at %s, put there meanwhile", file), "move "+file+" out of the wiki's folder first, then ")
	}
	if err != nil {
		return r.placeStopped(fmt.Errorf("the space's file: %w", err), "")
	}
	if said, removed := r.dropTemp(); !removed {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: %s\n", said)
	}
	r.summary(adoptSummary{Result: "adopted", Key: r.key, Source: r.source, Branch: r.found.Branch, Head: r.found.Head, Adopted: made.Sha, AdoptReport: rep},
		"%s is adopted: the branch %s of %s at %s, with Zonewiki's commit %s on top; %s is as it was", r.key, r.found.Branch, r.source, r.found.Head, made.Sha, r.source)
	return 0
}

// endWatch: the signals' watch ended (onSignal) before anything is put in
// place, so that a later signal ends the run as a kill does, which a second
// run finishes. Decided under stop.running (step): a signal that came
// before it has its cleanup, one that comes as it ends lets the run go on.
func (r *adoptRun) endWatch() error {
	return r.step("lock", func() error {
		if r.stop.ctx.Err() == nil {
			r.placing = true
			r.unwatch()
		}
		return nil
	})
}

// recheck: the checks run again under the settings lock, which a maker of
// a space, a format and a settings command wait for: the wiki's rows
// (checkWiki), the name, its place and the people with the settings read
// again (checkRegistry). The source isn't read again: its commits are here.
func (r *adoptRun) recheck(wk *wiki.Wiki) error {
	cut := r.cut
	r.refused = nil
	r.checkWiki(wk)
	r.checkRegistry(wk)
	if len(r.refused) == 0 && r.cut != cut {
		r.refuse("taken", "%s changed while the adopt ran: run it again", r.folderPath())
	}
	refused := r.refused
	if r.refused = nil; len(refused) > 0 {
		return refused
	}
	return nil
}

// point: a point where the space is put in place, at which a test stops
// the run (atStep) and the fault matrix's build kills it (atomicfile.Fault).
func (r *adoptRun) point(name string) error {
	err := atomicfile.Fault("adopt", name)
	if err == nil && r.atStep != nil {
		err = r.atStep(name)
	}
	if err != nil {
		return fmt.Errorf("at %s: %w", name, err)
	}
	return nil
}

// stageStopped: a refusal or stop before the key was listed, said after
// the temp folder is removed: exit 3 for a refusal, 4 for a stop; nothing
// in the wiki changed.
func (r *adoptRun) stageStopped(err error) int {
	said, _ := r.dropTemp()
	var refused adopt.Refused
	if errors.As(err, &refused) {
		r.refused = append(r.refused, refused...)
		return r.sayRefused()
	}
	fmt.Fprintf(r.stderr, "stopped: %v: %s; nothing else in the wiki changed, and %s is as it was\n", err, said, r.source)
	r.summary(adoptSummary{Result: "stopped", Key: r.key, Source: r.source}, "stopped, nothing in the wiki changed")
	return adoptExitStopped
}

// placeStopped: a stop once the key was listed: exit 5. The key is held,
// and nobody reads a made or private space, until the same command is run
// again, which finishes it, once what first says is done ("": nothing). The
// temp folder stays where the repository is still in it.
func (r *adoptRun) placeStopped(err error, first string) int {
	if r.cut.Key != "" {
		_, _ = r.dropTemp() // this run's, which put nothing in place
	}
	fmt.Fprintf(r.stderr, "stopped: %v\nzonewiki space adopt: %s was being put in place at %s: %srun the same command again, which finishes it\n",
		err, r.key, place.StoreFolder(r.key), first)
	r.summary(adoptSummary{Result: "stopped", Key: r.key, Source: r.source}, "stopped as %s was put in place: %srun the same command again", r.key, first)
	return adoptExitPlacing
}
