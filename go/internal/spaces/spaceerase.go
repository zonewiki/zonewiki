// A closed space deleted for good (docs/spec/spaces.md, A space deleted
// for good): DeleteSpaceOp, asked first, and what a stop left of one
// finished at the start (FinishSpaceMove, spacemove.go). Its intent
// (store.SpaceIntent) once written, the space is certain to go. Which
// space it is of is a closing's (spaceclosing.go).
//
// The locks, in their order: the page lock, which the caller holds; the
// pack waited for (ClaimSpacePack); ReloadMu, the task files', the
// settings file's, CommitMu, the pack claimed. Under all of them the space
// is judged once more, the intent written and the space taken away
// (eraseHeld); the rest (eraseRest) under the page lock alone, which takes
// the settings file's again for a removed user's own files
// (dropRemovedUsersFiles).
//
// Close and Reopen take the task lock under the settings lock, the other
// way round. So who takes the task lock under the settings lock holds the
// page lock: else it and a deletion could wait on each other for good.

package spaces

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The stops of a deletion for good beside the store's (a test's, Steps).
const (
	stepEraseIntent store.Step = "erase-intent" // its intent written
	stepEraseFile   store.Step = "erase-file"   // the space's file a tombstone, or removed
	stepEraseTaken  store.Step = "erase-taken"  // that in effect
	stepEraseGone   store.Step = "erase-gone"   // the stage gone noted
	stepErasePlaces store.Step = "erase-places" // what other places keep of it dropped
	stepEraseClean  store.Step = "erase-clean"  // the stage clean noted
)

// eraseStep: a test's stop after step at.
func (sps *Spaces) eraseStep(at store.Step) error {
	if sps.Steps == nil {
		return nil
	}
	return sps.Steps(at, store.Landing{})
}

// deletingOf: the space DeleteSpaceOp's file names: one closingOf knows,
// or a user's home, ~alice (a closing without a name).
func (sps *Spaces) deletingOf(file string) (c closing, ok bool) {
	user, private := strings.CutPrefix(file, place.UserMark)
	if !private || strings.Contains(user, "/") {
		return sps.closingOf(file)
	}
	_, ok = place.PrivateSpaceFolder(user, "")
	return closing{user: user}, ok && user != ""
}

// typed: the word whose typing confirms the deletion of c: its name, a
// home's its user's.
func (c closing) typed() string {
	if c.name == "" {
		return c.user
	}
	return c.name
}

// logged: the space c in the server's log, by its name and owner alone.
func (c closing) logged() string {
	if c.name == "" {
		return place.UserMark + c.user
	}
	return c.file()
}

// calledDeleting: what the space c, sp as its file says it, is called to
// user at the start of a sentence (called, and a home's words) and in one.
func (c closing) calledDeleting(user access.Asker, sp people.Space) (first, within string) {
	switch {
	case c.name == "":
		first = msgHomeOf.With(c.user).String()
	case !c.theirs(user):
		return sp.Title, sp.Title
	default:
		first = c.called(user, sp)
	}
	return first, "the " + strings.TrimPrefix(first, "The ")
}

// DeletesSpace: user may delete for good the space file names, and it is
// there to delete (deletes).
func (sps *Spaces) DeletesSpace(user access.Asker, file string) bool {
	c, ok := sps.deletingOf(file)
	return ok && sps.deletes(user, c)
}

// deletes: user deletes the space c for good, asked as a write is
// (UnderBoth): a closed made space its owner
// or an admin (ClosedTo), never the main space (a second lock:
// it is never closed, so ClosedTo says no already); a
// closed private one who reopens it (reopensPrivate); and one of a user
// the settings no longer have, closed or not, their home too, an admin
// alone (deletesRemoved).
func (sps *Spaces) deletes(user access.Asker, c closing) bool {
	if c.user == "" {
		p, ok := managedPlace(c.name)
		return ok && c.name != place.MainSpaceFile && sps.UnderBoth(user, func(u access.Asker) bool { return sps.ClosedTo(p, u) })
	}
	return sps.UnderBoth(user, func(u access.Asker) bool {
		if sps.SettingsUnder(u).Users[c.user] != nil {
			return c.name != "" && sps.reopensPrivate(u, c.user, c.name)
		}
		return sps.deletesRemoved(u, c)
	})
}

// deletesRemoved: u, an admin whose connection reaches all they do and who
// may make private spaces, deletes the space c of a user who is none any
// more: a private one with a file that can be read, or their home, where
// the wiki keeps or kept anything in it, or its title (HomeOwners), which
// the next user of the name would get; not where that can't be told,
// which is logged.
func (sps *Spaces) deletesRemoved(u access.Asker, c closing) bool {
	if !sps.AdminWrites(u) || sps.ReachesLess(u) || !sps.MayMakePrivateSpace(u) {
		return false
	}
	if c.name != "" {
		k := sps.SettingsUnder(u).Spaces().PrivateKept(c.user, c.name)
		return k != nil && k.Broken == ""
	}
	key := c.key()
	_, listed, err := sps.RepoFirstCommit(storage.StoreKey(key))
	if err != nil {
		oplog.Logf("whether the space %s is there to delete for good can't be told: %v", c.logged(), err)
		return false
	}
	return listed || slices.Contains(sps.SettingsUnder(u).Spaces().HomeOwners(), c.user) || sps.FolderHasHistory(key)
}

// DeleteSpaceOp deletes the space file names (deletingOf: garden,
// ~alice/journal, a removed user's home ~alice) for good for user, who may
// (deletes); to anyone else there is no such space. Asked first (AskError);
// it goes ahead where confirmed is the yes to that question and typed the
// word it asks for, both checked before any lock is waited for and again
// under all of them. answer: what to tell who asked once the space is
// gone, that a rest waits for the next start too. An error: it isn't
// deleted and nothing changed, or it is certain to go but waits
// (msgSpaceDeleteWaits). search: the search's part of what other places
// keep of the space (DropSpacePlaces).
func (sps *Spaces) DeleteSpaceOp(ph shared.PagesHeld, user access.Asker, file, typed, confirmed string, search func(key storage.StoreKey) error) (answer string, err error) {
	if err := sps.CheckHeld(ph, "DeleteSpaceOp"); err != nil {
		return "", err
	}
	c, ok := sps.deletingOf(file)
	if !ok {
		return "", refusal.ErrNotFound
	}
	title, err := sps.deleteRefused(user, c, typed, confirmed)
	if err != nil {
		return "", err
	}
	var refused error // under the locks, in words
	si, err := sps.eraseLocked(c.key(), sps.packWait, func() (si store.SpaceIntent, err error) {
		if _, refused = sps.deleteRefused(user, c, typed, confirmed); refused == nil {
			si, refused = sps.eraseIntent(user, c, title)
		}
		return si, refused
	})
	switch {
	case err == nil:
	case refused != nil:
		return "", refused
	case errors.Is(err, store.ErrSpacePacking):
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgSpaceDeletePacked, title)
	case si.ID == "" || errors.Is(err, store.ErrEraseTakenBack): // no lock had, or taken back
		oplog.Logf("the space %s isn't deleted for good: %v", c.logged(), err)
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgSpaceNotDeleted, title)
	case errors.Is(err, store.ErrEraseBackUnsynced):
		eraseUnsyncedSaid(si, err)
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgSpaceNotDeletedUnsynced, title)
	default:
		sps.eraseWaits(si, err)
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgSpaceDeleteWaits, title)
	}
	oplog.Logf("%s deleted the space %s for good", user.Name, c.logged())
	if err := sps.eraseRest(ph, si.ID, search); err != nil {
		sps.eraseWaits(si, err)
		return msgSpaceDeletedRest.With(title).String(), nil
	}
	return msgSpaceDeleted.With(title).String(), nil
}

// deleteRefused: why user's deletion of the space c isn't there to do, is
// refused, or is asked first (its question, or the word typed is another
// one); nil where it goes ahead. title: what the space is called to user.
// The space's file is read from the disk, as it says now that the space is
// closed and who owns it.
func (sps *Spaces) deleteRefused(user access.Asker, c closing, typed, confirmed string) (title string, err error) {
	if !sps.deletes(user, c) {
		return "", refusal.ErrNotFound
	}
	sp, err := sps.deletedFile(c)
	title, within := c.calledDeleting(user, sp)
	if err != nil {
		if open := sps.unfinishedRefused(c, title); open != nil {
			return "", open // one under way goes on: "nothing changed" was wrong
		}
		oplog.Logf("the space %s isn't deleted for good: %v", c.logged(), err)
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgSpaceNotDeleted, title)
	}
	removed := c.user != "" && sps.Settings().Users[c.user] == nil
	if sp.Erased || !removed && !sp.Ended {
		return "", refusal.ErrNotFound // deleted, or reopened, meanwhile
	}
	if !sps.endedTheirs(user, c, sp) {
		return "", refusal.ErrNotFound
	}
	if err := sps.unfinishedRefused(c, title); err != nil {
		return "", err
	}
	newest, err := sps.newestIn(c.key())
	if err != nil {
		oplog.Logf("the space %s isn't deleted for good: its newest version can't be told: %v", c.logged(), err)
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgSpaceNotDeleted, title)
	}
	archive, err := sps.FormatArchiveKept()
	if err != nil { // never asked as if it were there, or none: a yes would hold for neither
		oplog.Logf("the space %s isn't deleted for good: whether the copy of the wiki from before its change of format is there, "+
			"which the question before a deletion says, can't be told: %v", c.logged(), err)
		return "", refusal.RefuseAs(refusal.RefusedConflict, msgSpaceNotDeleted, title)
	}
	if ask := sps.deleteAsk(c, sp, within, removed, archive, newest); confirmed != ask.Digest() {
		return "", ask
	}
	if strings.TrimSpace(typed) != c.typed() {
		return "", refusal.Refuse(msgSpaceDeleteTyped, within, c.typed())
	}
	return title, nil
}

// deletedFile: the file of the space c as it is on the disk (SpaceFileNow).
// Of a home's, which says a title alone, only whether it can be removed
// (SpaceFileRemovable): a home needs none, and one that can't be read holds
// no deletion up.
func (sps *Spaces) deletedFile(c closing) (people.Space, error) {
	if c.name == "" {
		return people.Space{}, sps.SpaceFileRemovable(PrivateSpaceFile(c.user, place.HomeSpaceName))
	}
	return sps.SpaceFileNow(c.file(), c.user, c.name)
}

// newestIn: the newest version that changed something in the space's folder;
// "" where there is none, or the wiki keeps no history. An error where that
// can't be told, never read as none.
func (sps *Spaces) newestIn(folder string) (newest storage.Version, err error) {
	if !sps.Cfg.Caps.History {
		return "", nil
	}
	ask := storage.LogAsk{In: storage.Under(folder), Max: 1}
	err = sps.HistoriesIn(ask, func(h storage.History) error {
		return h.Log(context.Background(), ask, func(c storage.Change) bool {
			newest = c.ID
			return false
		})
	})
	return newest, err
}

// deleteAsk: what a deletion for good asks first: what goes, what stays,
// by the space's kind, and the word to type. The space's file, its list
// and the people it takes in, by name, as restoreAsk's, and its newest
// version (newest, newestIn) are its facts: a yes is none to another space
// of the title, and holds no longer once the space was reopened to others
// or written in; that its user is removed (removed) its words say, and
// that the copy of the wiki from before its change of format is there
// (archive).
func (sps *Spaces) deleteAsk(c closing, sp people.Space, title string, removed, archive bool, newest storage.Version) *shared.AskError {
	ask, in := msgSpaceDeleteAsk.With(title), []string{c.user}
	if c.user == "" {
		ask, in = msgSpaceDeleteMade.With(ask), sps.ListPeople(sp.Name, sp.Entries).In()
	}
	if sps.KeptWhole() { // SQLite: one history for all spaces
		ask = msgSpaceDeleteShared.With(ask)
	}
	if archive {
		ask = msgSpaceDeleteArchive.With(ask)
	}
	if removed {
		ask = msgSpaceDeleteRemoved.With(ask, c.user)
	}
	return &shared.AskError{Said: msgSpaceDeleteType.With(ask, c.typed()),
		Facts: fmt.Sprintf("delete %q\nentries %q\nseers %q\nnewest %q\n", c.logged(), SpaceEntriesText(sp.Entries), in, newest)}
}

// eraseLocked: a deletion's steps up to the stage gone, of the space at
// key, with its locks held in their order (this file's head): intent, which
// writes the intent or hands back one open, then eraseHeld. A pack of its
// repository is waited for wait long (store.ErrSpacePacking).
// The intent as intent gave it, its ID "" where there is none. Once the
// locks are let go, whatever came of it, the stores missing are made
// (MakeStores): SwapGoingNow and SwapSpacesNow may have taken up a space
// another made meanwhile. Before that each set these put in effect ends
// the share links it refuses (their rest).
func (sps *Spaces) eraseLocked(key string, wait time.Duration, intent func() (store.SpaceIntent, error)) (store.SpaceIntent, error) {
	var h *store.SettingsLock
	release, err := sps.ClaimSpacePack(storage.StoreKey(key), wait, func() (func(), error) {
		sps.ReloadMu.Lock()
		sps.TaskFiles.Lock()
		var err error
		if h, err = sps.LockSettings(); err != nil {
			sps.TaskFiles.Unlock()
			sps.ReloadMu.Unlock()
			return nil, err
		}
		sps.CommitMu.Lock()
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
	var rests []func()
	defer sps.MakeStores() // after release, and the rests
	defer func() {
		for _, rest := range rests {
			rest()
		}
	}()
	defer release()
	si, err := intent()
	if err == nil {
		err = sps.eraseHeld(h, si, func(rest func()) { rests = append(rests, rest) })
	}
	return si, err
}

// eraseIntent: the intent of the deletion of the space c, called title to
// user, written, all its locks held; refused, nothing written or what was
// taken back, for a cause only the log says (eraseIntentWritten).
func (sps *Spaces) eraseIntent(user access.Asker, c closing, title string) (store.SpaceIntent, error) {
	si, err := sps.eraseIntentWritten(user, c)
	if errors.Is(err, store.ErrEraseBackUnsynced) {
		eraseUnsyncedSaid(si, err)
		return store.SpaceIntent{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceNotDeletedUnsynced, title)
	}
	if err != nil {
		oplog.Logf("the space %s isn't deleted for good, nothing changed: %v", c.logged(), err)
		return store.SpaceIntent{}, refusal.RefuseAs(refusal.RefusedConflict, msgSpaceNotDeleted, title)
	}
	return si, nil
}

// eraseIntentWritten: the intent of the deletion of the space c. An error,
// nothing written, where a removed user is in the settings file again or
// that can't be told (userThere), or the store can't delete the space.
func (sps *Spaces) eraseIntentWritten(user access.Asker, c closing) (store.SpaceIntent, error) {
	key := c.key()
	e := store.SpaceErased{Owner: c.user}
	if c.user != "" && sps.Settings().Users[c.user] == nil {
		there, err := sps.userThere(c.user)
		if err != nil {
			return store.SpaceIntent{}, fmt.Errorf("whether %s is a user again can't be told: %w", c.user, err)
		}
		if there {
			return store.SpaceIntent{}, fmt.Errorf("%s is a user again", c.user)
		}
	}
	return sps.WriteSpaceIntent(store.SpaceIntent{User: user.Name, Key: storage.StoreKey(key), Direction: store.SpaceErase, Erase: &e})
}

// eraseHeld: the steps of the open deletion si up to the stage gone, its
// locks held, h among them; each may run again, at any later stage too
// (SQLite may lose its transaction in a power cut and keep the stage).
// Before them all the space is put in effect as going, so that no one sees
// it any more (SwapGoingNow). The space's file goes after its folder,
// and the stage gone is noted only once the file is in effect: from then on
// a made space's tombstone keeps its name taken. later: told the rest of
// each set put in effect, to run once the locks are let go.
func (sps *Spaces) eraseHeld(h *store.SettingsLock, si store.SpaceIntent, later func(rest func())) error {
	later(sps.SwapGoingNow()) // before anything else, a stop too: who asked is answered only after it
	if err := sps.eraseStep(stepEraseIntent); err != nil {
		return err
	}
	if err := sps.EraseSpaceStore(si.ID); err != nil {
		later(sps.SwapGoingNow()) // taken back, its intent is gone
		return err
	}
	if err := sps.DropSpaceRepo(si.ID); err != nil {
		return err
	}
	if err := sps.eraseFile(h, si); err != nil {
		return err
	}
	if err := sps.eraseStep(stepEraseFile); err != nil {
		return err
	}
	rest, err := sps.SwapSpacesNow()
	later(rest)
	if err != nil {
		return err
	}
	if err := sps.eraseStep(stepEraseTaken); err != nil || si.Stage != store.SpaceStageStart {
		return err
	}
	if err := sps.StageSpaceIntent(si.ID, store.SpaceStageGone); err != nil {
		return err
	}
	return sps.eraseStep(stepEraseGone)
}

// eraseFile: the file of the deletion si's space: a private one's removed,
// a home's too, where it has one, so that no later user of the name gets its
// title; a made one's a tombstone, and its line in .zone/spaces.log.
func (sps *Spaces) eraseFile(h *store.SettingsLock, si store.SpaceIntent) error {
	key := string(si.Key)
	if owner := si.Erase.Owner; owner != "" {
		return sps.RemoveHeldSpaceFile(h, PrivateSpaceFile(owner, key[strings.LastIndex(key, "/")+1:]))
	}
	if err := sps.WriteTombstone(h, key); err != nil {
		return fmt.Errorf("what is left of the space can't be written into its file: %w", err)
	}
	return sps.LogSpaceDeleted(h, si.User, key)
}

// eraseRest: the open deletion id from the stage gone to its end, the page
// lock alone held: what other places keep of the space, the stage clean,
// its bytes, its intent. The space's file is in effect as it is now
// (eraseHeld) and the page lock held since, so no door leaves anything new
// of the space in those places. search: DropSpacePlaces's.
func (sps *Spaces) eraseRest(ph shared.PagesHeld, id string, search func(key storage.StoreKey) error) error {
	if err := sps.CheckHeld(ph, "eraseRest"); err != nil {
		return err
	}
	si, err := sps.SpaceIntentNow(id)
	if err != nil {
		return err
	}
	if si.Stage == store.SpaceStageGone {
		if err := sps.DropSpacePlaces(ph, si.Key, search); err != nil {
			return err
		}
		if err := sps.eraseStep(stepErasePlaces); err != nil {
			return err
		}
		if err := sps.StageSpaceIntent(id, store.SpaceStageClean); err != nil {
			return err
		}
		if err := sps.eraseStep(stepEraseClean); err != nil {
			return err
		}
	}
	if err := sps.EraseSpaceBytes(id); err != nil {
		return err
	}
	err = sps.RemoveSpaceIntent(id)
	sps.goingAgain() // whatever err: the intent may be gone, only not synced
	return err
}

// goingAgain: which spaces are going read again and in effect at once
// (SwapGoingNow), once an intent is removed, the page lock alone held; then
// its rest and the stores missing made, as eraseLocked does.
func (sps *Spaces) goingAgain() {
	swap := func() (rest func()) {
		sps.ReloadMu.Lock()
		defer sps.ReloadMu.Unlock()
		return sps.SwapGoingNow()
	}
	swap()()
	sps.MakeStores()
}

// eraseWaits: the log's word that the deletion si, certain to go, waits
// where it is for the cause why to be mended, and what that holds back.
func (sps *Spaces) eraseWaits(si store.SpaceIntent, why error) {
	stage := si.Stage // as it was read, where it can't be read now
	if now, err := sps.SpaceIntentNow(si.ID); err == nil {
		stage = now.Stage
	}
	oplog.Logf("the deletion for good of the space %s (%s/%s) waits, at the stage %q: %v. It can't be undone and goes on at the next start once that is mended. Until then nothing can be written at its name",
		si.Key, moveIntentsFolder, si.ID, stage, why)
}

// eraseUnsyncedSaid: the log's word that the deletion si is taken back but
// may come back (ErrEraseBackUnsynced).
func eraseUnsyncedSaid(si store.SpaceIntent, why error) {
	oplog.Logf("the space %s isn't deleted for good, nothing changed: %v. The next start may still delete it: "+
		"to keep the space, look for %s/%s before that start and remove it", si.Key, why, moveIntentsFolder, si.ID)
}

// finishErase: the deletion si an earlier run left open finished, whoever
// asked for it, a user no more or not, and whether its removed user is one
// again: from its first step whatever its stage (eraseHeld), then the
// rest (search: eraseRest's). What can't be done keeps it, said in the log.
func (sps *Spaces) finishErase(ph shared.PagesHeld, si store.SpaceIntent, search func(key storage.StoreKey) error) {
	_, err := sps.eraseLocked(string(si.Key), store.SpacePackWait, func() (store.SpaceIntent, error) { return si, nil })
	switch {
	case errors.Is(err, store.ErrEraseTakenBack):
		oplog.Logf("the space %s, whose deletion for good an earlier run began, isn't deleted: %v", si.Key, err)
		return
	case errors.Is(err, store.ErrEraseBackUnsynced):
		eraseUnsyncedSaid(si, err)
		return
	case err == nil:
		err = sps.eraseRest(ph, si.ID, search)
	}
	if err != nil {
		sps.eraseWaits(si, err)
		return
	}
	oplog.Logf("the deletion for good of the space %s, left open by an earlier run, is finished", si.Key)
}
