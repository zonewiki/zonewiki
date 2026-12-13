// The git store's own work at a start and in the background, its
// storage.Upkeep (the git side's): the folder checked before anything is
// written (Check), the repository set up and .zone/ kept out of it
// (AtStart), the start's pack (Soon), and whether a pack runs (Busy).
// They stay here, where git, CommitMu (the lock gitstore's Land is handed
// as Options.CommitLock) and the folder's lock are.

package store

import (
	"context"

	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// Check: storage.Upkeep's, the git side's: why Zonewiki doesn't use the
// wiki's folder (WikiFolderError), asked by the start first, before
// anything is written there. A pack's lost index is mended later, under
// the folder's lock (StartKind's mendPackIndex): mended here, it would be
// mended beside a running Zonewiki's bulk add.
func (g gitSide) Check(_ context.Context) error { return g.st.WikiFolderError() }

// AtStart: storage.Upkeep's, the git side's: the repository made or found
// (GitSetup, whose error stops the start), .zone/ excluded and uploads
// stored without deltas (history's ExcludeState, NoDeltaForUploads), and
// what git still tracks in .zone/ untracked (UntrackState). What it finds
// it says in the log itself: no warnings to hand back.
func (g gitSide) AtStart(_ context.Context) ([]storage.Warning, error) {
	if err := g.st.GitSetup(); err != nil {
		return nil, err
	}
	history.ExcludeState(g.st.Cfg.Data) // .zone/: the settings file, the secret key, the caches
	history.NoDeltaForUploads(g.st.Cfg.Data)
	g.st.UntrackState()
	return nil, nil
}

// Soon: storage.Upkeep's, the git side's: the loose objects an earlier
// run left packed in the background (PackAtStart), at the start's end.
func (g gitSide) Soon() { g.st.PackAtStart() }

// Busy: storage.Upkeep's, the git side's: a pack or a join runs
// (PackingNow), so the process doesn't exit when idle.
func (g gitSide) Busy() bool { return g.st.PackingNow() }
