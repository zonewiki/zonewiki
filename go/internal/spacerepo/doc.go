// Package spacerepo does the git work on one space's repository on the
// disk: git run in it (Repo, repo.go), a new one made (MakeSpaceRepo,
// makerepo.go), its folder checked (folder.go; its owner, fileowner_*.go),
// stale locks removed (locks.go), its committer given (committer.go), a lost
// pack index made again (packindex.go), users looked for in its history
// (usersinhistory.go), it packed and pruned (Packing, pack.go), its branch
// served to a clone (Repo.CloneRefs and ClonePack, clone.go), and the one an
// adopted folder's history is staged in (StagedRepo, stagedrepo.go).
//
// It is handed the folder, and what it needs besides, by package store, its
// only importer, and must not know the wiki's table of stores, its settings
// or who asks: which repository it is, whether it may be opened and who
// may read it are asked before the call. A page is written and committed
// by package gitstore. Start reading at Repo.
package spacerepo
