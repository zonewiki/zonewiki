// A space moved to another store key with its repository (Share… of a
// private space under SpaceStores, Make private the reverse;
// docs/spec/spaces.md, A space's move with its history): its folder is
// renamed with its .git, under one intent (store.SpaceIntent) that the
// operation and the start (FinishSpaceMove) both drive forward from the
// stage it reached, never back. In a store that keeps the wiki whole
// (SQLite) its entries are moved to the new key's folder in one version
// instead (store.RenameSpaceStore), its earlier versions staying at the
// old names; what holds the space is asked of the store (SpaceHeld).
//
// Locks, in one order (design N1): the page lock (the door's, held
// throughout) → ReloadMu → the task lock → the settings lock, exclusive
// → CommitMu → the old repository's pack claimed → the tables (inside
// the store's calls). The pack is waited for with the page lock alone
// (ClaimSpacePack). They are held from the intent's writing to the stage
// "renamed"; the own commit (step 4) and the links elsewhere (step 5)
// lock as any landing does.

package spaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"syscall"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// spaceMoveFile: what a space's move writes besides its folder, as its
// intent keeps it (SpaceIntent.File): the space's name (the made
// space's and the private space's, one name: design M8), the title of
// the space file written (the made space's for Share…, the private
// space's for Make private), the made space's entries (Share…), the
// private space's title its home was written with (Share…: the home is
// made a made space's where it still says that) and the private space's
// lists at the intent's writing (Share…: step 4 shares only those, not a
// list made in the made space since).
type spaceMoveFile struct {
	Name         string              `json:"name"`
	Title        string              `json:"title"`
	Entries      []people.SpaceEntry `json:"entries,omitempty"`
	PrivateTitle string              `json:"private_title,omitempty"`
	Lists        []string            `json:"lists,omitempty"`
}

// spaceMoveFileOf: si's file; an error where it isn't one, which keeps
// the intent (never guessed).
func spaceMoveFileOf(si store.SpaceIntent) (spaceMoveFile, error) {
	var f spaceMoveFile
	if err := json.Unmarshal(si.File, &f); err != nil || f.Name == "" {
		return f, fmt.Errorf("the space's move %s holds no space file Zonewiki can read (%v): kept", si.ID, err)
	}
	return f, nil
}

// spaceMoveOwners: the task owner of si's space before and after its
// move.
func spaceMoveOwners(si store.SpaceIntent, f spaceMoveFile) (from, to access.Owner) {
	private, made := taskmodel.PrivateSpaceOwner(si.User, f.Name), taskmodel.SpaceOwner(f.Name)
	if si.Direction == store.SpaceShare {
		return private, made
	}
	return made, private
}

// moveSpaceStore: the space's move si (Old, New, Direction) by user
// with f, its checks and question asked by the caller: what old's pages
// hold uncommitted committed first (KeepPendingPages; a landing in old
// is refused once the intent is written, and its task files' drafts go
// along with the repository: HandOverRepo), then, under the move's
// locks, no other move left open naming either key (spaceMoveNaming; asked
// here for a space with no intent of its own too), the new key found taken
// by no adopt cut off in its switch (adoptCutOffAt: adopt holds the
// settings lock from its last check to its journal, as for
// writeNewSpace), recheck asked of what is on disk (the settings lock held:
// nothing changed the space since the question) and the repository found
// one the move can carry (SpaceRepoMoves: what would stop the move after
// its folder is renamed), the intent written
// (renameSpace) and the move driven to its end (finishSpaceMove). A
// refusal before the intent leaves nothing written; one after leaves
// the intent for a start to finish, said in the log and on the admin
// page. A space that holds nothing (made and never written to: on git its
// store is made by its first write; or emptied, in a store that keeps
// the wiki whole) has nothing to rename: its spaces' files alone are written under the same locks,
// with no intent (design step 0), then what is left of the move
// (spaceMoveFilesOnly).
func (sps *Spaces) moveSpaceStore(ph shared.PagesHeld, user access.Asker, si store.SpaceIntent, f spaceMoveFile, recheck func(h *store.SettingsLock) error) error {
	paths, _, _ := sps.FolderHolds(string(si.Old))
	if _, err := sps.KeepPendingPages(ph, paths, "pages before moving their space"); err != nil {
		return err
	}
	file, err := json.Marshal(f)
	if err != nil {
		return err
	}
	si.User, si.File, si.Stage = user.Name, file, store.SpaceStageStart
	si, err = sps.renameSpace(ph, si.Old, func(h *store.SettingsLock) (store.SpaceIntent, error) {
		if err := sps.spaceMoveNaming(si.Old, si.New); err != nil {
			return store.SpaceIntent{}, err
		}
		if err := sps.spaceMoveFolderFree(si); err != nil {
			return store.SpaceIntent{}, err
		}
		if err := sps.adoptCutOffAt(string(si.New)); err != nil {
			oplog.Logf("a space's move to %s is refused: %v", si.New, err)
			return store.SpaceIntent{}, refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, path.Base(string(si.New)))
		}
		if err := recheck(h); err != nil {
			return store.SpaceIntent{}, err
		}
		if there, err := sps.SpaceHeld(si.Old); err != nil || !there {
			return si, err // nothing held: no intent (si.ID ""), the files alone
		}
		if err := sps.SpaceRepoMoves(si.Old, si.New); err != nil {
			return store.SpaceIntent{}, err
		}
		return sps.WriteSpaceIntent(si)
	})
	switch {
	case err != nil:
		return err
	case si.ID == "":
		return sps.spaceMoveFilesOnly(ph, si, f)
	}
	return sps.finishSpaceMove(ph, si)
}

// spaceMoveNaming: SequencesNaming of keys for the user of a space's
// operation: a space's move open there is said as that; what can't be
// read, or a move of pages still to finish there, in words that name no
// file of the server, which the log does.
func (sps *Spaces) spaceMoveNaming(keys ...storage.StoreKey) error {
	err := sps.SequencesNaming(keys...)
	if err == nil || errors.Is(err, storage.ErrSpaceMoving) {
		return err
	}
	oplog.Logf("a space isn't shared, made private or removed: %v", err)
	return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceMoveUntold)
}

// spaceMoveFilesOnly: what is left of the move si of a space whose
// store held nothing, its spaces' files written and taken up
// (renameSpace, no intent): of one with a past (emptied, in a store that
// keeps the wiki whole) the links elsewhere, the watches and the follows
// carried, and for Make private the connections' limits
// (spaceMoveElsewhere; what is left is said in the log, no intent there
// to try it again). Else, for Make private, every connection's limit
// naming the made space let go of it, as a space's end does: no page,
// task, list or watch of it to carry, as none was ever kept.
func (sps *Spaces) spaceMoveFilesOnly(ph shared.PagesHeld, si store.SpaceIntent, f spaceMoveFile) error {
	if sps.FolderHasHistory(string(si.Old)) {
		left, err := sps.spaceMoveElsewhere(ph, si, f)
		if left {
			oplog.Logf("the space moved from %s to %s: links, watches or follows elsewhere still name %s", si.Old, si.New, si.Old)
		}
		return err
	}
	if si.Direction != store.SpacePrivate {
		return nil
	}
	return sps.RegroupGrants([]string{f.Name}, "")
}

// spaceMoveFolderFree: nil where nothing is at the store key si moves its
// space to; refused where something is, in the words of its operation
// (Make private: rename what is there, as its name can't be another's),
// or where it can't be told.
func (sps *Spaces) spaceMoveFolderFree(si store.SpaceIntent) error {
	there, err := sps.SpaceHeld(si.New)
	switch {
	case err != nil && !errors.Is(err, syscall.ENOTDIR): // a file or a link there takes it too
		return err
	case err == nil && !there:
		return nil
	case si.Direction == store.SpacePrivate:
		return refusal.RefuseAs(refusal.RefusedExists, msgMakePrivateFolderThere, string(si.New))
	}
	return refusal.RefuseAs(refusal.RefusedExists, msgSpaceNameTaken, path.Base(string(si.New)))
}

// renameSpace: the move's locks taken in their order, the old
// repository's pack claimed (ClaimSpacePack: waited for with none of
// them held), intent called under them for the intent (writing it, or
// handing back one open before "renamed"), then its rename's steps
// (renameSpaceHeld) and the stage "renamed", all under the locks; the
// swap's rest run once they are let go. The intent as it is then. An
// intent without an ID (a space that holds nothing: none
// written) has its spaces' files alone written and taken up.
func (sps *Spaces) renameSpace(ph shared.PagesHeld, old storage.StoreKey, intent func(h *store.SettingsLock) (store.SpaceIntent, error)) (store.SpaceIntent, error) {
	if err := sps.CheckHeld(ph, "renameSpace"); err != nil {
		return store.SpaceIntent{}, err
	}
	var held *store.SettingsLock
	release, err := sps.ClaimSpacePack(old, func() (func(), error) {
		sps.ReloadMu.Lock()
		sps.TaskFiles.Lock()
		h, err := sps.LockSettings()
		if err != nil {
			sps.TaskFiles.Unlock()
			sps.ReloadMu.Unlock()
			return nil, err
		}
		sps.CommitMu.Lock()
		held = h
		return func() {
			sps.CommitMu.Unlock()
			h.Unlock()
			sps.TaskFiles.Unlock()
			sps.ReloadMu.Unlock()
		}, nil
	})
	if err != nil {
		return store.SpaceIntent{}, err
	}
	si, err := intent(held)
	rest := func() {}
	switch {
	case err != nil:
	case si.ID == "":
		rest, err = sps.spaceFilesHeld(held, si)
	default:
		rest, err = sps.renameSpaceHeld(held, si)
		if err == nil {
			err = sps.StageSpaceIntent(si.ID, store.SpaceStageRenamed)
			si.Stage = store.SpaceStageRenamed
		}
	}
	release()
	// The swap's rest (the log, SettingsTaken) once the task lock is let
	// go; a reload between is harmless (SwapSpacesNow says why).
	rest()
	return si, err
}

// renameSpaceHeld: steps 3a–3e of the open intent si before "renamed",
// the move's locks held (renameSpace): at its start the spaces' files
// judged first (spaceFilesJudged: a space that is someone else's by now is
// never moved into), then the folder renamed
// with its .git, the list of repositories and the last-change table
// carried (RenameSpaceStore) and the spaces' files written
// (spaceFilesWritten), then the stage "files"; the task files' mark
// re-keyed; the repository's entry handed over; the settings and the
// table swapped now (SwapSpacesNow), whose rest is returned. Each judged
// from disk, so a run after a stop finishes what is left; the files
// once at "files" never again (their text may have changed since), but
// the entries moved again where a power cut lost their landing
// (SpaceLandedAgain).
func (sps *Spaces) renameSpaceHeld(h *store.SettingsLock, si store.SpaceIntent) (rest func(), err error) {
	rest = func() {}
	if _, err := spaceMoveFileOf(si); err != nil {
		return rest, err // before anything is renamed
	}
	if si.Stage == store.SpaceStageStart {
		if err := sps.spaceFilesJudged(h, si); err != nil {
			return rest, err
		}
		if err := sps.RenameSpaceStore(si.ID); err != nil {
			return rest, err
		}
		if err := sps.spaceFilesWritten(h, si); err != nil {
			return rest, err
		}
		if err := sps.StageSpaceIntent(si.ID, store.SpaceStageFiles); err != nil {
			return rest, err
		}
		if err := spaceMoveStop(store.SpaceStageFiles); err != nil {
			return rest, err
		}
	} else if err := sps.SpaceLandedAgain(si.ID); err != nil {
		return rest, err
	}
	sps.SpaceStoreRekeyed(si.Old, si.New)
	if err := sps.HandOverRepo(si.Old, si.New); err != nil {
		return rest, err
	}
	return sps.SwapSpacesNow()
}

// spaceFilesHeld: the spaces' files of si written (spaceFilesWritten)
// and taken up now (SwapSpacesNow, whose rest is returned), the move's
// locks held: a space that holds nothing, moved with no intent.
func (sps *Spaces) spaceFilesHeld(h *store.SettingsLock, si store.SpaceIntent) (rest func(), err error) {
	if err := sps.spaceFilesWritten(h, si); err != nil {
		return func() {}, err
	}
	return sps.SwapSpacesNow()
}

// spaceFilesJudged: nil where the spaces' files of the open intent si, not
// yet at "files", still let its space move: asked by every run before it
// moves anything, as a file written since the intent (by hand; the wiki's
// own ways ask keyHeld) may make the space someone else's. Its mover is a
// user still, for Share… one its list names owning (rewriteMoveEntries takes
// a removed one out). Share…: the made
// file is one Share… may write, the private space still there
// (ShareHeldMayWrite). Make private: the made
// space is its mover's alone or ended by this move already (with no list
// where its file was gone), or its file is gone, and the private file, where there, can be read. Else an error for
// the log, the intent kept: it says what an admin can do.
func (sps *Spaces) spaceFilesJudged(h *store.SettingsLock, si store.SpaceIntent) error {
	f, err := spaceMoveFileOf(si)
	if err != nil {
		return err
	}
	owner := people.SpaceEntry{Who: si.User, Role: people.SpaceOwns}
	if s := sps.LatestSettings(); s == nil || s.Users[si.User] == nil || si.Direction == store.SpaceShare && !slices.Contains(f.Entries, owner) {
		err = fmt.Errorf("%s, who asked for it, is no user of the wiki any more, or was removed since", si.User)
	} else if si.Direction == store.SpaceShare {
		err = sps.ShareHeldMayWrite(h, si.User, f.Name, f.Title, f.Entries)
	} else {
		err = sps.privateFilesJudged(h, si.User, f.Name)
	}
	if err != nil {
		return fmt.Errorf("%w. Nothing is moved into or out of it. An admin can put the spaces' files right in %s/%s/ and start Zonewiki again; "+
			"or, only while the space's pages are still at %s, give the move up: stop Zonewiki, remove %s/sequences/%s and start it again",
			err, people.StateDirName, people.SpaceFilesDir, si.Old, people.StateDirName, si.ID)
	}
	return nil
}

// moveIntentsFolder: the folder of the open moves' intents, as a refusal
// to an admin and the log name it.
const moveIntentsFolder = people.StateDirName + "/sequences"

// rewriteMoveEntries: change (rewriteEntries') made to the list of every
// open Share… whose spaces' files aren't written yet, which its next start
// writes as the made space's: a name ended is taken out and a group renamed
// carried, as in a space's own list, so nobody who has the name later is
// let in. file: the one that can't be read or written (err). The caller
// holds the settings lock.
func (sps *Spaces) rewriteMoveEntries(change map[string]string) (file string, err error) {
	open, err := sps.OpenSpaceIntents()
	if err != nil {
		return moveIntentsFolder, err
	}
	for _, si := range open {
		if si.Direction != store.SpaceShare || si.Stage != store.SpaceStageStart {
			continue
		}
		file := moveIntentsFolder + "/" + si.ID
		f, err := spaceMoveFileOf(si)
		if err != nil {
			return file, err
		}
		var entries []people.SpaceEntry
		for _, e := range f.Entries {
			if to, named := change[e.Who]; !named {
				entries = append(entries, e)
			} else if to != "" {
				entries = append(entries, people.SpaceEntry{Who: to, Role: e.Role})
			}
		}
		if slices.Equal(entries, f.Entries) {
			continue
		}
		f.Entries = entries
		text, err := json.Marshal(f)
		if err == nil {
			err = sps.RefileSpaceIntent(si.ID, text)
		}
		if err != nil {
			return file, err
		}
	}
	return "", nil
}

// privateFilesJudged: spaceFilesJudged of user's Make private of name.
func (sps *Spaces) privateFilesJudged(h *store.SettingsLock, user, name string) error {
	text, there, err := sps.ReadSpaceFile(name)
	if err != nil {
		return err
	}
	if sp := people.ParseSpace(name, text); there && !soleOwner(sp, user) && !sp.EndedPrivateOf(user) && !(sp.EndedPrivate && len(sp.Entries)+len(sp.Unread) == 0) {
		return fmt.Errorf("%s says that the space %s isn't %s's alone (or can't be read), so it isn't made private", people.SpaceFileName(name), name, user)
	}
	file := privateSpaceFile(user, name)
	path, err := sps.HeldSpaceFile(h, file)
	if err == nil {
		text, _, err = sps.ReadSpaceFile(file)
	}
	if err == nil && strings.TrimSpace(text) != "" {
		if sp := people.ReadPrivateSpace(path, user, name); sp.Broken != "" {
			err = fmt.Errorf("%s can't be read (%s)", people.SpaceFileName(file), sp.Broken)
		} else if sp.Ended {
			err = fmt.Errorf("%s has a closed private space %s (%s), so the space of the name isn't made private", user, name, people.SpaceFileName(file))
		}
	}
	return err
}

// spaceFilesWritten: step 3c of si, the spaces' files written by the
// settings lock's holder (ShareHeldSpaceFiles, MakePrivateHeldSpaceFiles:
// the name was checked free, or taken back, and the space live, under
// this same hold). Make private writes its repository's first commit,
// as .zone/repos names it at the new key after 3b, into the ended file
// (Share…'s take-back compares it); none where the list doesn't name the
// key (3b found no .git in its folder) or there is no intent (si.ID "":
// no folder); a list that can't be read stops it there, the intent kept.
func (sps *Spaces) spaceFilesWritten(h *store.SettingsLock, si store.SpaceIntent) error {
	f, err := spaceMoveFileOf(si)
	if err != nil {
		return err
	}
	if si.Direction == store.SpaceShare {
		return sps.ShareHeldSpaceFiles(h, si.User, f.Name, f.Title, f.Entries)
	}
	repo := ""
	if si.ID != "" {
		if repo, _, err = sps.RepoFirstCommit(si.New); err != nil {
			return err
		}
	}
	return sps.MakePrivateHeldSpaceFiles(h, si.User, f.Name, f.Title, repo)
}

// spaceMoving: nil, but for a test's stop of a space's move once it
// reached stage (its error stops the move there, the intent kept).
var spaceMoving func(stage string) error

// spaceMoveStop: a test's stop at stage (spaceMoving), else nil.
func spaceMoveStop(stage string) error {
	if spaceMoving == nil {
		return nil
	}
	return spaceMoving(stage)
}

// finishSpaceMove: the open intent si driven from its stage to its end:
// before "renamed" the rename (renameSpace, the intent read again under
// its locks: a command beside this start may have taken a user out of its
// list since, rewriteMoveEntries), at
// "renamed" the space's own commit (spaceOwnCommit), at "own" the links
// elsewhere, the follows and the connections' limits
// (spaceMoveElsewhere), the intent removed once nothing is left (left
// where its mover doesn't see it, or a user's watches or follows not
// carried: logged, kept, not their error). The
// first step that stops stops the rest, the intent kept at the stage
// reached.
func (sps *Spaces) finishSpaceMove(ph shared.PagesHeld, si store.SpaceIntent) error {
	var err error
	if si.Stage == store.SpaceStageStart || si.Stage == store.SpaceStageFiles {
		si, err = sps.renameSpace(ph, si.Old, func(*store.SettingsLock) (store.SpaceIntent, error) { return sps.SpaceIntentNow(si.ID) })
		if err != nil {
			return err
		}
	}
	f, err := spaceMoveFileOf(si)
	if err == nil {
		err = spaceMoveStop(si.Stage)
	}
	if err != nil {
		return err
	}
	if si.Stage == store.SpaceStageRenamed {
		if err := sps.spaceOwnCommit(ph, si, f); err != nil {
			return err
		}
		if err := sps.StageSpaceIntent(si.ID, store.SpaceStageOwn); err != nil {
			return err
		}
		if err := spaceMoveStop(store.SpaceStageOwn); err != nil {
			return err
		}
	}
	left, err := sps.spaceMoveElsewhere(ph, si, f)
	switch {
	case err != nil:
		return err // what the mover sees left (pages.LinksLeft), the intent kept
	case left:
		oplog.Logf("the space's move %s left links to %s not re-pointed where its mover doesn't see them, or watches or follows not carried: kept for the next start", si.ID, si.Old)
		return nil
	}
	return sps.RemoveSpaceIntent(si.ID)
}

// spaceMover: who asked for si, asked under the settings in effect (the
// space at its new key).
func (sps *Spaces) spaceMover(si store.SpaceIntent) access.Asker {
	user := access.AsUser(si.User)
	user.Under = sps.LatestSettings()
	return user
}

// spaceOwnCommit: step 4, one commit in the space's repository at its
// new key, in its mover's name and Zonewiki's words (SpaceShared,
// SpaceMadePrivate), landed by SpaceStoreOwn: its pages' own addresses
// re-pointed, Share…'s home made a made space's where it still holds
// what Zonewiki wrote for the private space (spaceHomeShared), and its
// tasks (SpaceRenamedTasksLocked: shared or made no one's, their own
// addresses re-pointed). Done only where every file was read and
// landed: else the error, the stage kept, read again by the next run.
func (sps *Spaces) spaceOwnCommit(ph shared.PagesHeld, si store.SpaceIntent, f spaceMoveFile) error {
	user := sps.spaceMover(si)
	old, new := string(si.Old), string(si.New)
	words := commitwords.SpaceMadePrivate.Say()
	home := func(string, bool) (string, bool) { return "", false }
	if si.Direction == store.SpaceShare {
		words = commitwords.SpaceShared.Say()
		home = f.spaceHomeShared
	}
	from, to := spaceMoveOwners(si, f)
	return sps.SpaceStoreOwn(ph, user, old, new, words, home, from, to, f.Lists)
}

// spaceHomeShared: Share…'s home text, a made space's home titled
// f.Title, where the home (text, there) still holds what Zonewiki wrote
// for the private space (f.PrivateTitle); false where it is changed by
// hand or gone, left as it is.
func (f spaceMoveFile) spaceHomeShared(text string, there bool) (string, bool) {
	if !there || text != access.PrivateSpaceHomeText(f.PrivateTitle) {
		return "", false
	}
	return spaceHomeText(f.Title), true
}

// spaceMoveElsewhere: step 5 of si: the links to its old key in every
// other place whose readers all see the new one re-pointed
// (RepointRekeyed), the watches and the lists' follows carried (each
// kept only by who sees the space there), and for Make private every
// connection's limit naming the made space let go of it, as a space's
// end does. left: something wasn't re-pointed (the intent is kept).
func (sps *Spaces) spaceMoveElsewhere(ph shared.PagesHeld, si store.SpaceIntent, f spaceMoveFile) (left bool, err error) {
	user := sps.spaceMover(si)
	from, to := spaceMoveOwners(si, f)
	left, err = sps.SpaceStoreElsewhere(ph, user, string(si.Old), string(si.New), from, to)
	if si.Direction == store.SpacePrivate {
		err = errors.Join(err, sps.RegroupGrants([]string{f.Name}, ""))
	}
	if err != nil {
		oplog.Logf("the space's move %s from %s to %s: %v", si.ID, si.Old, si.New, err)
	}
	return left, err
}

// FinishSpaceMove: every space's move left open by an earlier run
// finished at the start (MakeReady, before any landing of users), each
// from the stage it reached (finishSpaceMove); one that can't be read, or
// stops, is kept, said in the log (and on the admin page: OpenSequences)
// and holds back what names its keys (one done, only its folder not
// removed, is said in the log alone and holds back nothing); the start
// goes on.
func (sps *Spaces) FinishSpaceMove(ph shared.PagesHeld) {
	if err := sps.CheckHeld(ph, "FinishSpaceMove"); err != nil {
		panic(err)
	}
	sps.PageStore() // opened: a store that keeps the wiki whole moves the space's entries itself
	open, err := sps.OpenSpaceIntents()
	if err != nil {
		oplog.Logf("the spaces' moves left open can't be read: kept, moves naming them refused: %v", err)
		return
	}
	for _, si := range open {
		if err := sps.finishSpaceMove(ph, si); err != nil {
			oplog.Logf("the space's move %s from %s to %s isn't finished and removed: %v", si.ID, si.Old, si.New, err)
		}
	}
}
