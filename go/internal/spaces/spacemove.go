// The intents of a space's operation an earlier run left open
// (store.SpaceIntent, .zone/sequences/), as every later one asks for them:
// each holds the store keys it names (spaceMoveNaming, keyHeld).

package spaces

import (
	"errors"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// spaceMoveNaming: SequencesNaming of keys for the user of a space's
// operation: a space's deletion open there is said as that; what can't be
// read, or a move of pages still to finish there, in words that name no
// file of the server, which the log does.
func (sps *Spaces) spaceMoveNaming(keys ...storage.StoreKey) error {
	err := sps.SequencesNaming(keys...)
	if err == nil || errors.Is(err, storage.ErrSpaceErasing) {
		return err
	}
	oplog.Logf("a space isn't made or removed: %v", err)
	return refusal.RefuseAs(refusal.RefusedConflict, msgSpaceMoveUntold)
}

// moveIntentsFolder: the folder of the open intents, as a refusal to an
// admin and the log name it.
const moveIntentsFolder = people.StateDirName + "/sequences"

// moveIntentsRead: that the open intents can be read, else what can't be
// (file) and why: no user or group comes while one can't, as whom it is of
// isn't known (rewriteEntries).
func (sps *Spaces) moveIntentsRead() (file string, err error) {
	if _, err := sps.OpenSpaceIntents(); err != nil {
		return moveIntentsFolder, err
	}
	return "", nil
}

// FinishSpaceMove: every space's deletion left open by an earlier run,
// said in the log at the start (MakeReady), each by its name and its key.
// None is finished: it is kept as it is, and what it names is held back
// (keyHeld, spaceMoveNaming) for as long as it is there. So is one that
// can't be read, as an older version's that moved a space to another key,
// and with it every write.
func (sps *Spaces) FinishSpaceMove(ph shared.PagesHeld) {
	if err := sps.CheckHeld(ph, "FinishSpaceMove"); err != nil {
		panic(err)
	}
	open, err := sps.OpenSpaceIntents()
	if err != nil {
		oplog.Logf("the spaces' operations left open can't be read: kept, and every write refused, as which spaces they name can't be told: %v", err)
		return
	}
	for _, si := range open {
		oplog.Logf("a space's operation is left open and isn't finished by this version: %s/%s (%s of %s, at %q). It is kept, and the space names in it stay taken",
			moveIntentsFolder, si.ID, si.Direction, si.Old, si.Stage)
	}
}
