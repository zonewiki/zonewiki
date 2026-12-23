// The git store's own work at a start and in the background, its
// storage.Upkeep (the git side's): the folder checked before anything is
// written (Check), the repository set up and .zone/ kept out of it
// (AtStart), the start's pack (Soon), and whether a pack runs (Busy).
// They stay here, where git, CommitMu (the lock gitstore's Land is handed
// as Options.CommitLock) and the folder's lock are. Each does its work in
// every repository of the wiki (allRepos): Check and AtStart end at the
// first error, Busy is any repository's pack.

package store

import (
	"context"

	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// Check: storage.Upkeep's, the git side's: why Zonewiki doesn't use the
// wiki's folder or one of its repositories' (WikiFolderError), asked by the start first, before
// anything is written there. A pack's lost index is mended later, under
// the folder's lock (StartKind's mendPackIndex): mended here, it would be
// mended beside a running Zonewiki's bulk add.
func (g gitSide) Check(_ context.Context) error { return g.st.WikiFolderError() }

// AtStart: storage.Upkeep's, the git side's: each repository made or
// found (GitSetup, whose error stops the start), uploads stored without
// deltas in each, by the layout's globs inside it (history's
// NoDeltaForUploadsIn), and in the repository "" alone, the one that
// holds the wiki's .zone/, .zone/ excluded (ExcludeState) and what git
// still tracks there untracked (UntrackState): neither where the wiki
// has no store "" (a repository per space). What it finds it says in
// the log itself: no warnings to hand back.
func (g gitSide) AtStart(_ context.Context) ([]storage.Warning, error) {
	if err := g.st.GitSetup(); err != nil {
		return nil, err
	}
	rs, err := g.st.allRepos()
	if err != nil {
		return nil, err
	}
	globs := g.st.Layout().UploadFolderGlobs()
	for _, r := range rs {
		if r.key == "" {
			history.ExcludeState(r.dir()) // .zone/: the settings file, the secret key, the caches
			g.st.UntrackState()
		}
		history.NoDeltaForUploadsIn(r.dir(), globs, place.StoreFolder(string(r.key)), g.st.Cfg.Sync)
	}
	return nil, nil
}

// Soon: storage.Upkeep's, the git side's: every repository's prune, in
// one pass, and the loose objects an earlier run left packed, in the
// background (PackAtStart), at the start's end.
func (g gitSide) Soon() { g.st.PackAtStart() }

// Busy: storage.Upkeep's, the git side's: a pack or a join runs
// in any repository (PackingNow), so the process doesn't exit when idle.
func (g gitSide) Busy() bool { return g.st.PackingNow() }
