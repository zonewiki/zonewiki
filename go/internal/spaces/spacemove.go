// The intents of a space's operation an earlier run left open
// (store.SpaceIntent, .zone/sequences/), as every later one asks for them:
// each holds the store keys it names (unfinishedRefused, keyHeld), and the
// start finishes it.

package spaces

import (
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
)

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

// FinishSpaceMove: every space's deletion for good left open by an earlier
// run finished at the start (MakeReady), the oldest first (finishErase). One
// that can't be finished is kept, said in the log, and what it names stays
// held back (keyHeld, unfinishedRefused); the start goes on. While one
// can't be read, as an older version's that moved a space to another key,
// none is finished, and every write is refused.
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
		sps.finishErase(ph, si)
	}
}
