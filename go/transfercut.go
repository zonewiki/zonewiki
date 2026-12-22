// The export's cut over all of a wiki's repositories (How an export is made
// in docs/spec/deployment.md): each is cloned whole, but one after the
// other, and a page moved from one space to another meanwhile, a commit in
// each, would be in the archive at neither place. So the copies are held
// against the repositories until all stood together as they were copied.

package main

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

const (
	cutRounds   = 10                     // how often the copies are held against the repositories before the export gives up
	moveLooks   = 10                     // how often an open change across spaces is looked for again before it is refused
	moveLookGap = 300 * time.Millisecond // between two of those looks
)

// wholeCut: the copies made one state of the wiki, or an error. A round
// first looks for a change across spaces still open (noMoveOpen), then
// holds the last commit of every repository against its copy's (catchUp).
// None open and all as copied: every repository stood so when the comparing
// began. In that order, as a change begun after the look shows as a new
// commit, and one begun before it as open. Where a repository has gone on,
// its new commits are fetched and another round begins. The settings and
// who is in each space are copied at the start of each round
// (copySettings): in the one that ends it no page came or went from before
// they were read until all was compared, so nobody is let into a space who
// was put in once a page had left it, or taken off before one came. A wiki
// kept whole has one repository, which a clone reads at one moment.
func (r *exportRun) wholeCut(wk *wiki.Wiki) error {
	if wk.Store.Layout() != place.SpaceStores {
		return r.copySettings(wk)
	}
	for range cutRounds {
		if err := r.copySettings(wk); err != nil {
			return err
		}
		if err := noMoveOpen(wk); err != nil {
			return err
		}
		whole := true
		for _, repo := range r.repos {
			moved, err := r.catchUp(repo)
			if err != nil {
				return err
			}
			whole = whole && !moved
		}
		if whole {
			return nil
		}
	}
	return errors.New("The wiki kept changing while the copy was made: export again, best when fewer people write in it.")
}

// copySettings: the settings file into the clone, if the wiki has one, and
// the spaces' files, in place of those of a round before; the spaces' files
// without a settings file too, as one deleted for good keeps its name.
func (r *exportRun) copySettings(wk *wiki.Wiki) error {
	if err := dropClonedState(r.clone); err != nil {
		return err
	}
	b, err := os.ReadFile(wk.Store.ConfigPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s: %v", people.ConfigName(), err)
	}
	r.config, r.hasConfig = string(b), err == nil
	if r.hasConfig {
		// Zonewiki writes the file whole, by a rename: never half of it.
		if err := settingsfile.Write(filepath.Join(r.clone, people.StateDirName, "config"), r.config); err != nil {
			return err
		}
	}
	// Who is in each space: without them every made space and the main
	// space are no one's where the wiki moves to.
	r.spaces, r.spacesOut, err = exportSpaceFiles(wk, r.clone)
	return err
}

// noMoveOpen: no change across spaces (a move of a page, a folder or a
// task: a commit in each space's repository) is halfway, or an error saying
// what finishes it, once it was waited for: a running Zonewiki lands one in
// a moment. A space's own move or deletion is noSpaceUnderway's.
func noMoveOpen(wk *wiki.Wiki) error {
	var open error
	for look := range moveLooks {
		if look > 0 {
			time.Sleep(moveLookGap)
		}
		all, err := wk.Store.OpenSequences()
		if err != nil {
			return fmt.Errorf("whether a move of pages between spaces is finished can't be told: %w", err)
		}
		open = nil
		for _, o := range all {
			if space := len(o.Rename) > 0 || o.Erase != ""; open == nil && !space {
				open = moveOpenError(o)
			}
		}
		if open == nil {
			return nil
		}
	}
	return open
}

// moveOpenError: the export's refusal over o, an open change across spaces:
// which, and what finishes it, as the Admin page's notice has it.
func moveOpenError(o store.OpenSequence) error {
	at := fmt.Sprintf("%s/sequences/%s", people.StateDirName, o.ID)
	switch {
	case o.Unreadable:
		return fmt.Errorf("%s, the record of a change across spaces, can't be read, so whether a move of pages is finished can't be told. "+
			"Mend it, or check the spaces it was about and remove its folder, then export again.", at)
	case o.Stuck():
		return fmt.Errorf("A move of pages or tasks between spaces isn't finished (%s), and Zonewiki won't finish it by itself: "+
			"the Admin page says what is left of it. Clear that up and remove its folder, then export again.", at)
	}
	return fmt.Errorf("A move of pages or tasks between spaces isn't finished (%s). Start Zonewiki once (restart it where it runs) "+
		"to finish it, then export again.", at)
}

// catchUp: whether the repository repo has other commits than its copy,
// which then has them too. An error where either's last commit can't be
// told, none made yet too, and where the repository no longer holds the
// copy's: a history made anew, whose old commits, perhaps taken out on
// purpose, the copy would keep.
func (r *exportRun) catchUp(repo exportRepo) (moved bool, err error) {
	name := cmp.Or(repo.folder, repo.dir)
	copied := gitrepo.Repo{Dir: r.cloneDir(repo)}
	was, err := lastCommit(r.stop, copied)
	if err != nil {
		return false, fmt.Errorf("the copy of %s: %w", name, err)
	}
	now, err := lastCommit(r.stop, gitrepo.Repo{Dir: repo.dir})
	if err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	if now == was {
		return false, nil
	}
	if res := transferGit(r.stop, copied, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", repo.dir, "HEAD"); res.Code != 0 {
		return false, fmt.Errorf("%s changed while the copy was made, and its new commits couldn't be copied: %s", name, strings.TrimSpace(res.Stderr))
	}
	switch res := transferGit(r.stop, copied, "merge-base", "--is-ancestor", was, now); res.Code {
	case 0:
	case 1:
		return false, fmt.Errorf("%s: its history was made anew while the copy was made. Export again.", name)
	default:
		return false, fmt.Errorf("%s: whether its history was made anew can't be told: %s", name, strings.TrimSpace(res.Stderr))
	}
	if res := transferGit(r.stop, copied, "reset", "--hard", "--quiet", now); res.Code != 0 {
		return false, fmt.Errorf("%s: its new commits couldn't be copied: %s", name, strings.TrimSpace(res.Stderr))
	}
	return true, dropClonedState(copied.Dir)
}

// lastCommit: the commit repo's HEAD is at; an error where there is none or
// git can't tell it.
func lastCommit(stop *transferStop, repo gitrepo.Repo) (string, error) {
	res := transferGit(stop, repo, "rev-parse", "--verify", "HEAD^{commit}")
	sha := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || sha == "" {
		return "", fmt.Errorf("its last commit can't be read (%s), so whether the copy is whole can't be told. "+
			"Where the space was moved or deleted just now, export again.", strings.TrimSpace(res.Stderr))
	}
	return sha, nil
}

// cloneDir: where the export's copy of repo is.
func (r *exportRun) cloneDir(repo exportRepo) string {
	return filepath.Join(r.clone, filepath.FromSlash(repo.folder))
}

// dropClonedState: the .zone/ of the clone in dir removed. What git still
// keeps there (a git add -f, a wiki not started since its import) is checked
// out, but isn't the wiki's: the archive's .zone/ is what addSettings writes.
func dropClonedState(dir string) error { return os.RemoveAll(filepath.Join(dir, people.StateDirName)) }
