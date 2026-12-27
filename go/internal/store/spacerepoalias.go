// What package spacerepo gives the doors, under the names they have for it
// here: a door imports the store and never spacerepo, and its marks are
// read in this package.

package store

import (
	"context"

	"zonewiki/internal/spacerepo"
)

// MakeSpaceRepo: spacerepo.MakeSpaceRepo.
// Open to the doors for a space's repository made with no Store, as adopt
// and storetest make theirs.
//
//zone:door
func MakeSpaceRepo(dir, key string, at int64, run SpaceRepoRun) (string, error) {
	return spacerepo.MakeSpaceRepo(dir, key, at, run)
}

// SpaceRepoRun: how MakeSpaceRepo runs git (spacerepo.SpaceRepoRun).
// Open to the doors for a space's repository made with no Store, as adopt
// and storetest make theirs.
//
//zone:door
type SpaceRepoRun = spacerepo.SpaceRepoRun

// RepoMakeError: why MakeSpaceRepo stopped (spacerepo.RepoMakeError).
// Open to the doors for a space's repository made with no Store, as adopt
// and storetest make theirs.
//
//zone:door
type RepoMakeError = spacerepo.RepoMakeError

// StagedRepo: adopt's staged repository (spacerepo.StagedRepo).
// Open to the doors for adopt's stage: git asked of the staged repository
// in .zone/tmp, never of the folder adopted.
//
//zone:door
type StagedRepo = spacerepo.StagedRepo

// TreeEntry: one line of the staged head's listing (spacerepo.TreeEntry).
// Open to the doors for adopt's stage: git asked of the staged repository
// in .zone/tmp, never of the folder adopted.
//
//zone:door
type TreeEntry = spacerepo.TreeEntry

// StagedHistory: what the staged head's history holds
// (spacerepo.StagedHistory).
// Open to the doors for adopt's stage: git asked of the staged repository
// in .zone/tmp, never of the folder adopted.
//
//zone:door
type StagedHistory = spacerepo.StagedHistory

// ZoneAuthorsIn: spacerepo.ZoneAuthorsIn.
// Open to the doors for adopt's stage: git asked of the staged repository
// in .zone/tmp, never of the folder adopted.
//
//zone:door
func ZoneAuthorsIn(ctx context.Context, dir string) (bool, error) {
	return spacerepo.ZoneAuthorsIn(ctx, dir)
}
