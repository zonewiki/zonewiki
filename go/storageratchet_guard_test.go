package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
)

// The wiki's files are read through the store (storage plan, the ratchet):
// above it, in package main and the layers that hold the wiki's code
// (storageReadsAbove), what reads the disk itself is counted, by what it
// is (any import name, a call or a value handed on): whatever of the std
// packages reads a file or a folder (storageReadsStd: an open, a listing,
// a stat, a link read or followed, a walk, a Glob, an FS made of a folder
// or read, a file served or a template parsed from the disk, any use of
// http.Dir), a call of an fs.FS's methods through any type that holds one
// (storageReadsThroughFS), any method ModTime and ChangeTime (a file's
// facts read for its time), the disk half of pagefiles
// (storageReadsPagefiles), and every function of a package below that
// reads, itself or through others of the packages below (storageReadsBelow,
// found in their source), so a read moved one package down is still one.
// storageReadsToday lists today's, each function with how many; the list
// only gets shorter, as the pieces of the plan move each read onto the
// store's interface (storage.Pages), down to the readers that stay (the
// commands, the settings, .zone's files). Not seen: the tests; a read
// below reached through an interface of its own or a function held in a
// variable (the call names no function that reads); x/sys/unix (the
// store's SameMount alone imports it, for statx, which reads no file).
func TestTheWikisFilesAreReadThroughTheStore(t *testing.T) {
	s := readTypedSource(t)
	reads := storageReadNames(t, s)
	storageReadsBelow(s, reads)
	found := map[string][]string{}
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if fn, isFunc := s.info.Uses[id].(*types.Func); isFunc && fn.Name() == "ModTime" && fn.Signature().Recv() != nil {
				return true
			}
		}
		return storageReads(s, reads, n)
	}) {
		if storageReadAbove(where) {
			found[where] = append(found[where], at...)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, len(found[where])) }))
	}
	holdTo(t, nil, found, storageReadsToday, "the wiki's folder read past the store (an open, a listing, a stat, a link, a walk, a Glob, an FS, a file served, a template parsed, a ModTime, pagefiles' disk half, a function below that reads)",
		"Ask the store (storage.Pages: Read, Stat, Names, List, Texts, Folders), which keeps \"not there\" apart from \"failed\" and holds the name rules.")
}

// storageReads: n reads the disk: a name of a function of reads (of a
// generic one too) or of the type http.Dir, or a method of
// storageReadsThroughFS selected on a value whose type is an fs.FS but
// embed.FS (which reads no disk).
func storageReads(s *source, reads map[*types.Func]bool, n ast.Node) bool {
	switch x := n.(type) {
	case *ast.Ident:
		switch obj := s.info.Uses[x].(type) {
		case *types.Func:
			return reads[obj.Origin()]
		case *types.TypeName:
			return obj.Pkg() != nil && obj.Pkg().Path() == "net/http" && obj.Name() == "Dir"
		}
	case *ast.SelectorExpr:
		sel := s.info.Selections[x]
		if sel == nil || sel.Kind() == types.FieldVal || !slices.Contains(storageReadsThroughFS, x.Sel.Name) {
			return false
		}
		if fn, ok := sel.Obj().(*types.Func); ok && reads[fn.Origin()] {
			return false // its name is counted (the Ident)
		}
		return storageIsFS(sel.Recv())
	}
	return false
}

// storageReadsThroughFS: the methods of fs.FS and its extensions, which a
// call through any type holding an fs.FS reads the disk by.
var storageReadsThroughFS = []string{"Open", "ReadFile", "ReadDir", "Stat", "Lstat", "ReadLink", "Glob"}

// storageIsFS: a value of typ is an fs.FS (typ or its pointer has Open of
// fs.FS's signature), and not embed.FS.
func storageIsFS(typ types.Type) bool {
	fsys, _ := typedSource.im.pkgs["io/fs"].Scope().Lookup("FS").Type().Underlying().(*types.Interface)
	if p, ok := typ.(*types.Pointer); ok {
		typ = p.Elem()
	}
	if n, ok := types.Unalias(typ).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "embed" && n.Obj().Name() == "FS" {
		return false
	}
	return fsys != nil && (types.Implements(typ, fsys) || types.Implements(types.NewPointer(typ), fsys))
}

// storageReadsBelow adds to reads every function and method of the
// packages below the store's line (go/internal/ but storageReadsAbove and
// the store itself, storageTheStore) whose body reads (storageReads, a
// function literal in it too), until none more does: one that calls one
// that reads reads.
func storageReadsBelow(s *source, reads map[*types.Func]bool) {
	type body struct {
		fn   *types.Func
		decl *ast.FuncDecl
	}
	var below []body
	for name, f := range s.files {
		if storageReadAbove(name) || slices.ContainsFunc(storageTheStore, func(dir string) bool { return strings.HasPrefix(name, dir) }) {
			continue
		}
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				if fn, ok := s.info.Defs[fd.Name].(*types.Func); ok {
					below = append(below, body{fn, fd})
				}
			}
		}
	}
	for more := true; more; {
		more = false
		for _, b := range below {
			if reads[b.fn] {
				continue
			}
			ast.Inspect(b.decl.Body, func(n ast.Node) bool {
				if !reads[b.fn] && n != nil && storageReads(s, reads, n) {
					reads[b.fn], more = true, true
				}
				return !reads[b.fn]
			})
		}
	}
}

// storageTheStore: the store's own packages, from go/, through which a
// read is the store's (gitstore) or none (storage's names and scopes).
var storageTheStore = []string{"internal/storage/", "internal/gitstore/"}

// storageReadsAbove: the folders above the store, from go/, whose reads
// the ratchet counts; package main's files have no folder. taskfiles reads
// through the store (Store.Storage) and its own writes are counted until
// they land through it (the storage plan's B6.3b).
var storageReadsAbove = []string{"internal/access/", "internal/content/", "internal/shared/", "internal/pages/", "internal/tasks/", "internal/search/", "internal/news/", "internal/spaces/", "internal/wiki/",
	"internal/mcp/", "internal/web/", "internal/taskfiles/"}

// storageReadAbove: where ("file.go function") is in package main or a
// folder of storageReadsAbove.
func storageReadAbove(where string) bool {
	if !strings.HasPrefix(where, "internal/") {
		return true
	}
	for _, dir := range storageReadsAbove {
		if strings.HasPrefix(where, dir) {
			return true
		}
	}
	return false
}

// storageReadsPagefiles: pagefiles' disk helpers that read: a path's text,
// whether something is there, a path's links followed, the walk's steps.
var storageReadsPagefiles = []string{"ReadText", "CurrentText", "Exists", "IsDir", "ResolvePath", "WalkPagesFolder", "WalkPagesFile"}

// storageReadsStd: what of the std packages reads a file or a folder, by
// package; a "Type.Method" is a method (of an interface too: a call
// through fs.FS's Open counts, embed.FS's own Open doesn't, it reads no
// disk). Each package's exported functions were gone through; left out:
// what only writes (Create, WriteFile, Mkdir, Remove, Rename, Chmod, …,
// and Root's of these: a write is not a read past the store's name rules,
// and MkdirAll/RemoveAll look only to write); what doesn't read the wiki's
// folder (Getwd, Chdir, Executable, the user's folders, TempDir, Pipe,
// NewFile, StartProcess, filepath.Abs, which asks only Getwd); what reads
// nothing (fs.Sub, SameFile, FileInfoToDirEntry, the Format functions,
// filepath's names, http.FS, which only wraps an fs.FS); and what reads
// through a file already opened (File's Read, ReadAt, Stat, Seek, WriteTo,
// http.ServeContent, syscall's Read, Pread, Fstat: the open is counted),
// but for a folder's listing, which is a read of its own each time
// (syscall's Getdents and ReadDirent too).
var storageReadsStd = map[string][]string{
	"os": {"ReadFile", "Open", "OpenFile", "OpenInRoot", "OpenRoot", "ReadDir", "Stat", "Lstat", "Readlink", "DirFS", "CopyFS",
		"File.ReadDir", "File.Readdir", "File.Readdirnames",
		"Root.Open", "Root.OpenFile", "Root.OpenRoot", "Root.ReadFile", "Root.Readlink", "Root.Stat", "Root.Lstat", "Root.FS"},
	"path/filepath": {"WalkDir", "Walk", "Glob", "EvalSymlinks"},
	"io/fs": {"WalkDir", "ReadFile", "ReadDir", "Stat", "Lstat", "ReadLink", "Glob",
		"FS.Open", "ReadFileFS.ReadFile", "ReadDirFS.ReadDir", "StatFS.Stat", "GlobFS.Glob", "ReadLinkFS.ReadLink", "ReadLinkFS.Lstat",
		"ReadDirFile.ReadDir"},
	"net/http":      {"ServeFile", "ServeFileFS", "FileServer", "FileServerFS", "Dir.Open", "FileSystem.Open"},
	"html/template": {"ParseFiles", "ParseGlob", "ParseFS", "Template.ParseFiles", "Template.ParseGlob", "Template.ParseFS"},
	"text/template": {"ParseFiles", "ParseGlob", "ParseFS", "Template.ParseFiles", "Template.ParseGlob", "Template.ParseFS"},
	"syscall": {"Open", "Openat", "Stat", "Lstat", "Access", "Faccessat", "Readlink", "Getdents", "ReadDirent",
		"Statfs", "Getxattr", "Listxattr"},
}

// storageReadNames: the functions the ratchet counts but ModTime, found by
// their packages; fails where one isn't found, as the guard would pass
// whatever the source says.
func storageReadNames(t *testing.T, s *source) map[*types.Func]bool {
	t.Helper()
	reads := map[*types.Func]bool{}
	add := func(pkg *types.Package, names ...string) {
		for _, name := range names {
			if fn := storageReadFunc(pkg, name); fn != nil {
				reads[fn] = true
				continue
			}
			t.Fatalf("no function %s.%s: the guard would pass whatever the source says. Name what reads the disk now.", pkg, name)
		}
	}
	for path, names := range storageReadsStd {
		pkg := storageStdPackage(path)
		if pkg == nil {
			t.Fatalf("no package %s in the typed source: the guard would pass whatever the source says", path)
		}
		add(pkg, names...)
	}
	add(s.pagefiles, storageReadsPagefiles...)
	add(s.store, "ChangeTime") // a file's facts read for its time, as ModTime
	return reads
}

// storageStdPackage: the package path as the typed source has it, imported
// by one of its packages or by a package they import; nil where none does.
func storageStdPackage(path string) *types.Package {
	seen := map[*types.Package]bool{}
	var find func(ps []*types.Package) *types.Package
	find = func(ps []*types.Package) *types.Package {
		for _, p := range ps {
			if p == nil || seen[p] {
				continue
			}
			seen[p] = true
			if p.Path() == path {
				return p
			}
			if found := find(p.Imports()); found != nil {
				return found
			}
		}
		return nil
	}
	return find(slices.Collect(maps.Values(typedSource.im.pkgs)))
}

// storageReadFunc: pkg's function name, or the method "Type.Method" of
// one of its types (an interface's too); nil where there is none.
func storageReadFunc(pkg *types.Package, name string) *types.Func {
	if pkg == nil {
		return nil
	}
	typ, method, isMethod := strings.Cut(name, ".")
	if !isMethod {
		fn, _ := pkg.Scope().Lookup(name).(*types.Func)
		return fn
	}
	tn, _ := pkg.Scope().Lookup(typ).(*types.TypeName)
	if tn == nil {
		return nil
	}
	if iface, ok := tn.Type().Underlying().(*types.Interface); ok {
		for i := range iface.NumExplicitMethods() {
			if m := iface.ExplicitMethod(i); m.Name() == method {
				return m
			}
		}
		return nil
	}
	named, _ := tn.Type().(*types.Named)
	if named == nil {
		return nil
	}
	for i := range named.NumMethods() {
		if m := named.Method(i); m.Name() == method {
			return m
		}
	}
	return nil
}

// storageReadsToday: today's reads of the wiki's folder above the store,
// by function, with how many; ZONE_GUARD_LIST=1 go test -run
// TestTheWikisFilesAreReadThroughTheStore -v prints what the source has.
var storageReadsToday = map[string]int{
	// zonewiki space adopt's checks before it writes (design-8 A0, A1), on
	// a wiki a server may serve, no Store opened: each fails closed.
	"adopt.go adoptRun.main":          2, // the wiki's folder (LoadWiki), taken (TakeFolder)
	"adopt.go adoptRun.lock":          1, // adopt's lock (store.LockFileNow)
	"adopt.go adoptRun.checkWiki":     4, // the other store's files, the format and its journal, a format cut off; an import that didn't finish (UnfinishedImport)
	"adopt.go adoptRun.checkJournal":  1, // adopt's journal
	"adopt.go adoptRun.checkFolder":   1, // the folder's files (adopt.Check)
	"adopt.go adoptRun.checkRegistry": 2, // the settings (store.SettingsIn) and the registry's rows (Spaces.AdoptSpaceChecks)
	"adopt.go adoptRun.sayStatus":     1, // adopt's journal
	"adopt.go adoptRun.abortMain":     1, // adopt's journal
	// adopt's stage (design-8 A2-A6) under .zone/adopt/<n>: never the
	// folder adopted, read only by adopt.MakeSkeleton's links.
	"adoptstage.go adoptRun.stage":         5, // the stage's and the repository's folders made, the skeleton, the folder's skeleton removed, the repository synced whole
	"adoptstage.go adoptRun.commitAdopted": 1, // a .gitignore looked for in the staged repository
	"adoptstage.go adoptRun.newJournal":    1, // the stages left listed (adopt.NextStage)
	// adopt's switch (design-8 A7-A14): the folder again under the
	// settings lock (its fingerprint and compare before), its archive's
	// entry, the journal, the renames; no store opens the key until it
	// is listed.
	"adoptswitch.go adoptRun.switchMain": 3, // the folder's fingerprint, the compare with the stage, the settings lock
	"adoptswitch.go adoptRun.recheck":    3, // the folder's file reads (adopt.Check), its fingerprint again, the archive's entry looked for
	"adoptswitch.go adoptRun.toSwitch":   1, // the journal at switch
	"adoptswitch.go adoptRun.switchList": 2, // A13: the journal says Listed, the key on the list of the repositories made (store.ListRepos)
	"adoptswitch.go adoptRun.resumeMain": 1, // the settings lock
	"adoptreport.go adoptReportOf":       1, // the staged checkout opened as an os.Root, its pages read for their links
	"adoptreport.go AdoptReport.count":   1, // a page of the staged checkout read through that os.Root
	// zonewiki format's checks of a stopped wiki before it writes (design-6c
	// 6.1), no Store opened: each fails closed.
	"format.go formatRun.adoptExcluded":                     1, // adopt's lock, so no adopt stages beside a format
	"format.go formatOS":                                    5, // what a run asks the system (the lock, free space, write, a file opened, a folder listed; the mounts by statx, unseen), a test's to answer
	"format.go formatRun.main":                              2, // the wiki's folder (LoadWiki), taken (TakeFolder)
	"format.go formatRun.check":                             4, // the other store's files (OtherStoreError), who owns the folder (FolderOwnerError) and an import that didn't finish (UnfinishedImport), as the start; the format files' cut-off writes taken away (DropFormatTemps)
	"format.go formatRun.checkFormat":                       1, // the format and its journal (store.ReadFormatProgress)
	"format.go formatRun.checkOldFormatAtRoot":              1, // .zone/format looked for in a wiki in format 3, which has none
	"format.go formatRun.checkOlderStep":                    1, // 0.8's journal looked for
	"format.go formatRun.checkCutOff":                       1, // a format cut off in its switch (store.FormatCutOffIn): the stage left with the journal lost, or the archive with the tombstone lost
	"format.go formatNotServedWords":                        1, // the start's words for an older wiki (store.FormatRefusalIn), for the format and adopt
	"commands.go refuseFormatNotServed":                     1, // the wiki's format not served (store.FormatRefusalIn: the format file, the journal, the stage, the session key), which the settings commands refuse
	"format.go formatRun.checkGit":                          2, // .git and git's own marks of a merge or a rebase
	"format.go formatRun.checkAside":                        1,
	"format.go formatRun.checkDevice":                       2, // the root and .zone, what they link to (the listings: formatSystem.readDir)
	"format.go formatRun.checkFiles":                        2, // each file to stage looked at and opened, its links told apart
	"format.go linkLeaves":                                  1, // a link resolved: whether it leaves the wiki (checkFiles), or its space in the stage (findLinksOut)
	"format.go formatRun.makePlan":                          1, // the settings (SettingsIn)
	"format.go formatRun.sayStatus":                         3, // how far a format got, and whether a start would refuse it as cut off (store.FormatCutOffIn) or as the other store's (OtherStoreError)
	"formatreaders.go formatRun.checkReaders":               1, // the settings the stage wrote (SettingsAt), read for the readers check
	"formatstage.go copyFormatFile":                         2, // the format's stage (P3): a file of a stopped wiki copied into it
	"formatstage.go createFormatFile":                       1, // a page, its links rewritten, made new in the stage
	"formatstage.go formatRun.commitLeft":                   1, // the old repository synced whole once P1 has committed (Repo.SyncWhole)
	"formatstage.go formatRun.commitLeftovers":              1, // P1 writes the exclude rules (history.ExcludeState), as the start does
	"formatstage.go formatRun.walkKeptState":                1, // the old .zone walked: its kept files copied into the stage, sized for the disk check
	"formatstage.go formatRun.dropEmptied":                  3, // the stage's state/ walked, a folder left empty and its old one listed, then removed
	"formatstage.go formatRun.stage":                        1, // the old .zone handed to reformat.State (os.DirFS)
	"formatstage.go formatRun.stageFile":                    5, // a file looked at, a link read, a page read for its links, its time set back as it was (ModTime, Chtimes)
	"formatstage.go formatRun.stageLastChange":              1, // the last-change table written into the stage, for Zonewiki's user alone
	"formatstage.go formatRun.stageMain":                    1, // the settings lock held from the stage's start to its end (LockSettingsForFormat)
	"formatstage.go formatRun.stageRepos":                   1, // each space's folder in the stage made, its .gitignore looked for
	"formatstage.go formatRun.bindFirstShas":                2, // the staged .zone handed to reformat.BindFirstShas (os.DirFS), a file of it it changes taken away for the new one
	"formatstage.go formatRun.stagedFiles":                  1, // the stage's files walked, to check them against the old head's
	"formatstage.go formatRun.findLinksOut":                 2, // the links among the staged files looked for, their space's folder resolved
	"formatstill.go entrySum":                               2, // a staged entry of .zone walked and read for its sum, before the switch and at its place after it
	"formatstill.go formatRun.seeZone":                      1, // each .zone file's time looked at, whether a Zonewiki still writes there
	"format.go formatRun.checkSpaceFiles":                   1, // .zone/spaces a link that leads nowhere told from none
	"formatstage.go formatRun.stageState":                   1, // the new .zone's files written into the stage
	"formatstage.go formatRun.writeJournal":                 2, // the journal a cut-off stage left read for its at; a leftover stage removed
	"formatswitch.go formatRun.abortMain":                   2, // --abort: the other store's wiki refused first (OtherStoreError), then whether a stage is there to remove
	"formatswitch.go formatRun.checkSwitched":               1, // whether a space's folder has a repository at all, where git fails in it (history.HasGitDir)
	"formatswitch.go formatRun.checkStagedState":            2, // the staged state walked and each file read, to parse it before the switch
	"formatswitch.go formatRun.resumeMain":                  2, // a switch cut off: the settings lock held, the journal read
	"formatswitch.go formatRun.switchEnd":                   2, // P11: about.json written, the stage removed
	"formatswitch.go formatRun.stageOldFormat":              3, // the old root format file looked at and copied into the stage, its time kept
	"formatswitch.go formatRun.switchTombstone":             2, // the guard and the format file written (P6)
	"renamepairs.go dropEmptyAssets":                        3, // the empty _assets/ a refused older start made, looked at and removed
	"renamepairs.go takeRenamePair":                         1, // a journalled rename (the format's switch, P7 to P10), its target's folder made
	"formatswitch.go formatRun.switchRenames":               3, // the root, the old .zone and the staged state listed for the renames
	"formatswitch.go formatRun.switchSteps":                 1, // the list of the repositories made written whole (store.ListRepos)
	"formatswitch.go formatRun.syncStage":                   1, // the stage synced whole before the tombstone (atomicfile.SyncTree)
	"formatswitch.go formatRun.writeJournalStep":            1, // the journal written, its step moved on
	"renamepairs.go pathThere":                              1, // whether a rename's source or target is there (Lstat)
	"renamepairs.go madeFoldersOnly":                        1, // a rename's source that holds only folders MkdirAll made (walked)
	"commands.go openConfig":                                3,
	"commands.go spaceMain":                                 2,
	"commands.go takeFolder":                                2, // TakeFolder (OtherStoreError: the other store's files looked for, as the start does), and a .git at the root looked for (RootRepoError)
	"commands.go userCommand.remove":                        1,
	"commands.go userCommand.shareSettings":                 1, // the settings lock, shared (a flock), for user invite, reset and remove's writes of .zone beside the settings file
	"eval.go evalConfig":                                    3, // TakeFolder (OtherStoreError: the other store's files looked for, as the start does)
	"eval.go evalSample":                                    5, // --sample's folder copied, no wiki, and its copy made one as --init does (InitFolder)
	"eval.go evalSampleFits":                                3, // --sample's folder, no wiki, asked for a .zone, a history and anything beside main/
	"eval.go loadFloors":                                    1,
	"eval.go loadQuestions":                                 1,
	"eval.go newQueries":                                    2,
	"internal/access/accessstruct.go commitTasks":           1,
	"internal/access/clone.go Clone":                        2, // a clone's advertisement and pack, git reading the space's repository (store's CloneRefs, ClonePack), run only after the judge said Clones
	"internal/access/grants.go ChangeGrants":                2,
	"internal/access/grants.go ReadGrants":                  2,
	"internal/access/grants.go RegroupGrants":               1,
	"internal/access/grants.go RevokeGrants":                1,
	"internal/access/guides.go PullTarget":                  1,
	"internal/access/opensequences.go openTaskMoves":        1, // .zone/sequences listed (store.OpenSequences) for the task files' open moves: Zonewiki's own state, no store's file
	"internal/access/opensequences.go closeTaskMove":        1, // an intent in .zone/sequences removed (store.CloseGivenBack) once a move back took over its files: Zonewiki's own state, no store's file
	"internal/access/opensequences.go giveTaskBack":         1, // an intent in .zone/sequences read and written (store.GiveBack) for a task moved back: Zonewiki's own state, no store's file
	"internal/access/closedspaces.go madeTaskSpacesLeft":    2, // the spaces whose repository is on .zone/repos and their folder away (store.ReposAway), and the spaces' folders at the top that no store lists (store.UnlistedSpaces), whose tasks would read as none: Zonewiki's own state, no store's file
	"internal/access/opensequences.go OpenSequencesSeen":    2, // .zone/sequences listed (store.OpenSequences) for the admin page's notice: Zonewiki's own state, no store's file
	"internal/access/pagepaths.go WikiRoot":                 1,
	"internal/access/pagepaths.go walkPages":                3,
	"internal/access/pagepaths.go wikiPages":                1, // the git store's NoRepository (.git looked for), handed in by OpenPages for its Log: HistoryHas's before
	"internal/access/place.go madeSpacesOnDisk":             1,
	"internal/access/place.go readDirThere":                 1,
	"internal/access/place.go spacedStrayEntries":           1, // the stores' folders on disk (store.StoreFoldersOnDisk, the scan's own listing): a stray is what no space lists, which the router's table leaves out
	"internal/access/placefolders.go PlaceLeftRefused":      1, // what no store keeps at exactly a space's folder (store.StorePlaceAt), before its end or removal
	"internal/access/placefolders.go PlaceOnDisk":           1, // a store's folder no store keeps (store.StorePlaceOnDisk): the stores' "nothing there" would call a stray folder free
	"internal/access/spacefile.go AppendSpaceLog":           1,
	"internal/access/spacefile.go EditHeldSpaceFile":        1,
	"internal/access/spacefile.go LockSpaceFile":            2, // its own lock under the settings lock, shared (ShareSettings)
	"internal/access/spacefile.go MainSpaceFileThere":       1,
	"internal/access/spacefile.go SpaceFileCutOff":          2,
	"internal/access/spacefile.go TakeSpaces":               2, // PutInEffect: the stores read again (rescanStores)
	"internal/access/spacefile.go WriteGroupSpaces":         1,
	"internal/access/spacefile.go WriteMainSpaceAtStart":    1,
	"internal/access/spacefile.go WriteMainSpaceUntaken":    1,
	"internal/access/spacefile.go WriteTombstone":           2,
	"internal/access/spacefile.go SpaceFileNow":             4, // a deletion's look at the space's own file
	"internal/access/spacefile.go RemoveHeldSpaceFile":      1,
	"internal/access/spacefile.go LogSpaceDeleted":          1,
	"internal/access/spacefile.go writeHeldSpaceFile":       2,
	"internal/access/spacefileread.go HasPrivateSpaceFiles": 1,
	"internal/access/spacefileread.go ReadSpace":            1,
	"internal/access/spacefileread.go ReadSpaceFile":        1,
	"internal/access/spacefileread.go SpaceFileNames":       1,
	"internal/access/spacefileread.go SpaceFileThere":       1,
	"internal/access/spacefileread.go SpacesLog":            1,
	"internal/access/spacefileread.go WithSpaceFiles":       1,
	"internal/access/access.go storeOrSpace":                1, // the spaces' folders at the top that no store lists (store.UnlistedSpaces): the router leaves them out, and a URL naming one would show it
	"internal/access/spacelists.go listNameOwners":          1, // the spaces' folders at the top that no store lists (store.UnlistedSpaces): the router leaves them out, and their lists' names would show
	"internal/access/spacelists.go spaceMoving":             1, // .zone/sequences listed (store.OpenSpaceIntents): Zonewiki's own state, no store's file
	"internal/access/spacelists.go unlistedFiles":           1, // the registry of a space no store lists, opened by its folder (store.UnlistedFiles): read for its lists' names, which are then hidden
	"internal/access/unsaved.go LoadUnsaved":                1,
	"internal/access/unsaved.go WriteUnsaved":               1,
	"internal/content/contentstruct.go NewIn":               1,
	"internal/pages/cuttemps.go SweepAtStart":               4,
	"internal/pages/cuttemps.go cutPacks":                   2,
	"internal/pages/cuttemps.go cutTempsInnerRepo":          1,
	"internal/pages/cuttemps.go cutTempsRealFolder":         1,
	"internal/pages/cuttemps.go sweepAsides":                2,
	"internal/shared/files.go DocsRoot":                     4,
	"internal/shared/files.go ModTime":                      1,
	"internal/shared/files.go PublicFiles":                  1,
	"internal/shared/files.go PublicNear":                   3,
	"internal/shared/files.go ReadDoc":                      1,
	"internal/shared/files.go builtTime":                    2,
	"internal/shared/files.go fsExists":                     1,
	"internal/shared/files.go publicStampOf":                2,
	"internal/shared/manual.go ManualFind":                  2,
	"internal/shared/manual.go ManualPages":                 1,
	"internal/shared/manual.go ManualTopics":                1,
	"internal/pages/lastchange.go lastChangeRows":           1,
	"internal/pages/spacedrop.go DropSpaceDrafts":           2,
	"internal/pages/spacedrop.go DropUserDrafts":            1,
	"internal/pages/spacedrop.go dropDraftsIn":              1,
	"internal/search/spacedrop.go dropQueriesOf":            2,
	"internal/search/spacedrop.go dropSpaceIndex":           1,
	"internal/search/spacedrop.go dropSpaceVectors":         3,
	"internal/shared/watchdrop.go DropSpaceWatches":         2,
	"internal/shared/watchdrop.go DropWatchFile":            1,
	"internal/spaces/spacedrop.go DropSpacePlaces":          3,
	"internal/spaces/spacedrop.go dropRemovedUsersFiles":    1,
	"internal/spaces/spacedrop.go userThere":                1,
	"internal/tasks/spacedrop.go DropArchiveDocs":           3,
	"internal/tasks/spacedrop.go DropTasksMark":             2,
	"internal/tasks/taskseen.go DropSeenFile":               1,
	"internal/pages/merge.go CleanLeftDrafts":               2,
	"internal/pages/pagelog.go movePartOf":                  1, // a move's pairing (.zone/moves: store.MovePairingOf), no file of the wiki's
	"internal/content/namehistory.go WatchesUnder":          1,
	"internal/content/namehistory.go nameHistoryThere":      1,
	"internal/shared/placelanding.go CommitThere":           1, // the pending text landed (LandWrites), as the six Land calls it replaces were
	"internal/pages/merge.go DraftLeft":                     1,
	"internal/pages/merge.go DropDraft":                     1,
	"internal/pages/merge.go LeaveDraft":                    1,
	"internal/pages/takennote.go NoteTaken":                 1,
	"internal/pages/takennote.go Taken":                     1,
	"internal/pages/moveuploads.go DropStagedCopies":        2,
	"internal/pages/moveuploads.go untrackedIn":             1,
	"internal/shared/placelanding.go landFileWrites":        2, // LandFiles' writes landed (LandWrites, or LandSequence across stores), as WritePagesOp's and CreateQuicknote's Land were
	"internal/pages/pageopsimport.go ImportOp":              1,
	"internal/pages/pageopsimport.go importBody":            1, // the converter's folder, not the wiki's
	// A space's deletion for good: its intent in .zone/sequences and the store's own steps of it.
	"internal/spaces/spaceerase.go deletesRemoved":            1, // .zone/repos, whether a removed user's home is a store
	"internal/spaces/spaceerase.go deleteAsk":                 1, // whether the copy from before the change of format is there
	"internal/spaces/spaceerase.go eraseLocked":               1, // the settings lock
	"internal/spaces/spaceerase.go eraseIntentWritten":        1, // the intent
	"internal/spaces/spaceerase.go eraseHeld":                 6, // which spaces are going (.zone/sequences) read again, before its steps and after a failure, among them
	"internal/spaces/spaceerase.go goingAgain":                1, // which spaces are going (.zone/sequences), once an intent is removed
	"internal/spaces/spaceerase.go eraseRest":                 4,
	"internal/spaces/spaceerase.go eraseWaits":                1,
	"internal/spaces/spaceend.go RestoreSpaceOp":              1, // .zone/sequences listed (store.OpenSequences) for the space's own deletion left open: Zonewiki's own state, no store's file
	"internal/spaces/spaceend.go unfinishedRefused":           1, // .zone/sequences listed (store.OpenSequences) for a move or deletion of the space left open: Zonewiki's own state, no store's file
	"internal/tasks/taskfilesmend.go openSequenceRels":        1, // .zone/sequences listed (store.OpenSequences) for the files the start's mend leaves alone: Zonewiki's own state, no store's file
	"internal/tasks/taskrecords.go SaveArchiveDocs":           1,
	"internal/tasks/taskrecords.go archiveDocs":               1,
	"internal/tasks/taskseen.go loadSeen":                     2,
	"internal/tasks/taskseen.go setLook":                      1,
	"internal/tasks/tasksetup.go tasksUnchecked":              1,
	"internal/tasks/tasksetup.go hasHistory":                  1,
	"internal/tasks/tasksetup.go taskDirs":                    1,
	"internal/shared/unversioned.go UncommittedSeen":          1, // each file's time on disk (UncommittedFileOf), as UncommittedEntries, pendingSaid and the commit routes had it
	"internal/shared/watchfile.go ChangeWatches":              1,
	"internal/shared/watchfile.go loadWatches":                1,
	"internal/shared/watchfile.go ReadWatched":                1,
	"internal/mcp/mcp.go Tools.HandleMCP":                     2,
	"internal/news/digest.go WriteWake":                       1,
	"internal/news/digest.go loadDigests":                     1,
	"internal/news/digest.go sendDigests":                     2,
	"internal/news/mentions.go pageMentionMail":               1,
	"internal/news/notify.go TellAssigned":                    1,
	"internal/news/notify.go taskMail":                        1,
	"internal/news/tell.go tellMail":                          1,
	"internal/search/retrieval.go LogQuery":                   2,
	"internal/search/searchindex.go DocSet.Load":              1,
	"internal/search/searchindex.go DocSet.build":             3,
	"internal/search/searchindex.go IndexCache.startFiles":    1,
	"internal/search/searchindex.go groupIndexDirs":           1,
	"internal/search/searchindex.go throughLink":              1,
	"internal/search/semantic.go SemanticForTest":             1,
	"internal/search/semantic.go SemanticFromEnv":             1,
	"internal/taskfiles/fileio.go writeTasksFile":             4,
	"internal/web/email.go Server.countMail":                  3,
	"internal/web/email.go Server.mailConfirm":                1,
	"internal/web/help.go Server.ManualMain":                  2,
	"internal/web/help.go specDocs":                           1,
	"internal/web/importsweb.go Server.importApply":           1,
	"internal/web/importsweb.go Server.importUpload":          1,
	"internal/web/importsweb.go Server.readImportForm":        1,
	"internal/web/security.go Server.setSessionHash":          1,
	"internal/web/server.go Listen":                           1,
	"internal/web/server.go Server.checks":                    1, // PutInEffect: the stores read again (rescanStores)
	"internal/web/server.go Server.countRequests":             1,
	"internal/web/server.go Server.exitWhenIdle":              1,
	"internal/web/signout.go Server.signOut":                  1,
	"internal/web/signout.go readSignedOut":                   1,
	"internal/web/static.go serveFS":                          1,
	"internal/web/static.go serveGzipped":                     2,
	"internal/web/static.go servePacked":                      2,
	"internal/web/usageweb.go Server.usageGate":               1,
	"internal/web/usageweb.go Server.usagePage":               1,
	"internal/web/views.go partials":                          1,
	"internal/web/views.go views":                             1,
	"internal/spaces/forgot.go MailReset":                     1,
	"internal/wiki/gettingstarted.go examplePages":            1,
	"internal/wiki/imports.go ConvertImport":                  2,
	"internal/wiki/imports.go DropImportsOf":                  1,
	"internal/wiki/imports.go PlanSize":                       1,
	"internal/wiki/imports.go SweepImports":                   3,
	"internal/wiki/imports.go UnpackImport":                   3,
	"internal/wiki/imports.go readWaiting":                    1,
	"internal/spaces/links.go ReadLinks":                      1,
	"internal/spaces/links.go changeLinks":                    2,
	"internal/spaces/naming.go NamingRefused":                 2,
	"internal/spaces/naming.go ReadyForFirstUser":             3, // user add: the main space's file looked for, the settings file read again, and the settings lock around the sweep of .zone's connections and links
	"internal/spaces/spaceadopt.go adoptNotNamed":             1, // the format file's word that the wiki is not named yet
	"internal/spaces/naming.go nameAtReload":                  1, // the format file asked before the naming writes it (store.NotNamedYet), as NamingRefused does
	"internal/spaces/naming.go nameWiki":                      2,
	"internal/spaces/settingsedit.go WhileAdmin":              2,
	"internal/spaces/settingsedit.go changeSettings":          1,
	"internal/spaces/settingsedit.go lookAtSettings":          2, // PutInEffect: the stores read again (rescanStores)
	"internal/spaces/settingsedit.go saveConfig":              3,
	"internal/spaces/settingsedit.go settingsChangeTakenBack": 3,
	"internal/spaces/signup.go MailSignup":                    2,
	"internal/spaces/signup.go NoteRemoved":                   2,
	"internal/spaces/signup.go removedUsers":                  2,
	"internal/spaces/spaceask.go askMail":                     1,
	"internal/spaces/spaceentries.go rewriteSpaceMembers":     1,
	"internal/spaces/spaceprivate.go writePrivateTitle":       1,
	"internal/spaces/spaceclosing.go changeClosing":           1,
	"internal/spaces/spaceadopt.go AdoptSpaceChecks":          1, // the list of the repositories Zonewiki made (Store.RepoListed)
	"internal/spaces/spaceadopt.go adoptCutOffAt":             1, // adopt's journal (Store.AdoptSwitchKey)
	"internal/spaces/spaceadopt.go folderHoldsOthersGit":      2, // a space folder's .git and the list of the repositories Zonewiki made
	"internal/wiki/startup.go MakeReady":                      1,
	"internal/wiki/startup.go OpenFolder":                     4, // TakeFolder: its format file read, the layout set by it; under --init, InitFolder and TakeFolder again
	"internal/wiki/startup.go folderError":                    3, // the format's cut-off temps dropped, then its one check (store.FormatRefusalIn, a free function of the folder, as the commands ask it), under the lock, before the start writes anything
	"internal/wiki/startup.go StartFromSettings":              1, // the start's stores (StartFolder): a new wiki's format file and main
	"internal/wiki/startup.go lockFolder":                     1, // the folder's lock (TakeFolderLock), first
	"internal/wiki/startup.go cutOffMove":                     1,
	"internal/wiki/startup.go adoptCutOffLine":                1, // adopt's journal (Store.AdoptSwitchKey): an adopt cut off in its switch logged
	"internal/wiki/startup.go finishSequences":                1, // .zone/sequences, store's: the intents a stop left
	"internal/wiki/startup.go startKind":                      2,
	"internal/wiki/wiki.go NewWikiIn":                         1,
	"main.go licenseFiles":                                    1,
	"main.go licensesMain":                                    1,
	"transfer.go archiveBranch":                               1,
	"transfer.go countPages":                                  1,
	"transfercut.go exportRun.copySettings":                   2,
	"transfer.go exportRun.cloneWiki":                         2, // the attributes and excludes of the export's copy, not the wiki's
	"transfer.go importRun.fetchRepo":                         1, // the attributes of a repository in the import's stage
	"transfer.go exportRun.destination":                       1,
	"transfer.go exportRun.openWiki":                          3, // and who owns the folder (OwnerError) and the other store's files (OtherStoreError), as the start
	"transfer.go reposWithHistory":                            1, // whether each repository to copy is there (NoRepository), openWiki's before
	"transfer.go newFolder":                                   1, // the format file, for a folder that is no wiki yet: nothing to export, whatever its settings say
	"transfer.go exportRun.writeArchive":                      1,
	"transfer.go importRun.moveIntoPlace":                     1, // the settings lock
	"transfermove.go importRun.toMove":                        2, // the stage listed, and its .zone, whose entries are moved one by one
	"transfermove.go importRun.beginMove":                     3, // the wiki in the stage synced whole, then the list of what is moved, written into the stage and synced
	"transfermove.go importRun.syncMoved":                     1, // the folders of what was moved in, synced
	"transfermove.go importRun.moveSteps":                     1, // whether something lies by now at a name about to be renamed to
	"transfermove.go emptyStage":                              1, // the stage listed, to be emptied but for its list
	"transfermove.go notMovedIn":                              2, // the list an import cut off in its move left in its stage, and what the stage still holds
	"transfer.go importRun.openWiki":                          4, // and who owns the folder (OwnerError) and the other store's files (OtherStoreError), as the start
	"transfer.go writtenBeside":                               2, // the folder and its .zone listed under the settings lock, for what a command wrote during the import
	"transfer.go importRun.readSettings":                      1,
	"transfer.go importRun.unpack":                            1,
	"transfer.go importRun.writeState":                        6, // the format file, one of two writes; and the list of the repositories it brought (store.ListImported)
	"transfer.go exportRun.readFormat":                        1, // the wiki's format file (FormatSaidIn), which its archive says
	"transfer.go importRun.checkFormat":                       1, // the format file of the wiki kept whole in the archive (ReadFormatIn), read from writeState before
	"transfer.go listedRepos":                                 1, // the spaces the settings list and the list of the repositories made (ListedRepos), before the copy
	"transfer.go exportRun.checkSpaces":                       1, // the same after it
	"transfer.go noSpaceUnderway":                             1, // the open intents of spaces' moves and deletions (SpaceUnderway), as the start reads them
	"transfercut.go noMoveOpen":                               1, // the open changes across spaces (OpenSequences), as the admin page's notice reads them
	"transfer.go takeStores":                                  2, // a wiki per space: its settings (SettingsIn) put in effect and its stores read from its folders (StartStores), as the start
	"transfer.go importWiki":                                  2,
	"transfer.go writeArchiveFile":                            1,
	"transferstate.go exportPrivateSpaceFiles":                3,
	"transferstate.go exportSpaceFiles":                       5,
	"transferstate.go exportUserFiles":                        2,
	"transferstate.go exportLastChange":                       4,
	"transferstate.go readSpaceFiles":                         2,
	"transferstate.go spaceFiles.readMade":                    1,
	"transferstate.go readUserFiles":                          2,
	"transferstate.go spaceFiles.readPrivate":                 2,
	"transferstate.go spaceFiles.write":                       2,
	"transferstate.go userFiles.write":                        1,
	// A space's open operation (spacemove.go): its intent in
	// .zone/sequences (store's, read by its owner).
	"internal/spaces/spacemove.go FinishSpaceMove": 1, // the open intents
	"internal/spaces/spaceadopt.go keyHeld":        1, // an open intent naming a new space's key (.zone/sequences)
	"internal/spaces/spaceadopt.go adoptUsersRows": 1, // the same of a user's space adopt takes in
	"internal/spaces/spacemove.go moveIntentsRead": 1, // that the open intents can be read
}

// storageReadsStay: the entries of storageReadsToday that stay, each with
// why: what they read is not the wiki's data, or is local under every
// store, so no store's interface is to answer it; .zone's files are read
// by their owner alone (TestEachZoneFileHasOneOwner).
var storageReadsStay = map[string]string{
	"internal/shared/files.go ModTime":                        "static and the manual: Zonewiki's own files, not the wiki's data",
	"internal/shared/files.go builtTime":                      "static and the manual: Zonewiki's own files, not the wiki's data",
	"internal/shared/manual.go ManualFind":                    "static and the manual: Zonewiki's own files, not the wiki's data",
	"internal/pages/cuttemps.go SweepAtStart":                 "an age sweep at start: what a stopped write left, by its age",
	"internal/pages/cuttemps.go cutPacks":                     "an age sweep at start: what a stopped write left, by its age",
	"internal/wiki/imports.go SweepImports":                   "a waiting import in .zone/imports: local under every store, its age the folder's own",
	"internal/spaces/settingsedit.go WhileAdmin":              "the settings file: store's, through its lock handle",
	"internal/spaces/settingsedit.go changeSettings":          zoneSettingsFirstRead,
	"internal/spaces/spaceadopt.go AdoptSpaceChecks":          zoneOwnFile,
	"internal/spaces/spaceadopt.go adoptCutOffAt":             zoneOwnFile,
	"internal/spaces/spaceadopt.go folderHoldsOthersGit":      "a .git in a folder --existing-folder is to take, no store's yet (design-8 check S4), and .zone's list of repositories",
	"internal/spaces/settingsedit.go saveConfig":              "the settings file: store's, through its lock handle",
	"internal/spaces/settingsedit.go settingsChangeTakenBack": "the settings file: store's, through its lock handle",
	"internal/access/grants.go ChangeGrants":                  zoneOwnFile,
	"internal/access/grants.go ReadGrants":                    zoneOwnFile,
	"internal/access/grants.go RegroupGrants":                 zoneOwnFile,
	"internal/access/grants.go RevokeGrants":                  zoneOwnFile,
	"internal/access/spacefile.go AppendSpaceLog":             zoneOwnFile,
	"internal/access/spacefile.go EditHeldSpaceFile":          zoneOwnFile,
	"internal/access/spacefile.go LockSpaceFile":              zoneOwnFile,
	"internal/access/spacefile.go MainSpaceFileThere":         zoneOwnFile,
	"internal/access/spacefile.go SpaceFileCutOff":            zoneOwnFile,
	"internal/access/spacefile.go TakeSpaces":                 zoneOwnFile,
	"internal/access/spacefile.go WriteGroupSpaces":           zoneOwnFile,
	"internal/access/spacefile.go WriteMainSpaceAtStart":      zoneOwnFile,
	"internal/access/spacefile.go WriteMainSpaceUntaken":      zoneOwnFile,
	"internal/access/spacefile.go WriteTombstone":             zoneOwnFile,
	"internal/access/spacefile.go SpaceFileNow":               zoneOwnFile,
	"internal/access/spacefile.go RemoveHeldSpaceFile":        zoneOwnFile,
	"internal/access/spacefile.go LogSpaceDeleted":            zoneOwnFile,
	"internal/access/spacefile.go writeHeldSpaceFile":         zoneOwnFile,
	"internal/access/spacefileread.go HasPrivateSpaceFiles":   zoneOwnFile,
	"internal/access/spacefileread.go ReadSpace":              zoneOwnFile,
	"internal/access/spacefileread.go ReadSpaceFile":          zoneOwnFile,
	"internal/access/spacefileread.go SpaceFileNames":         zoneOwnFile,
	"internal/access/spacefileread.go SpaceFileThere":         zoneOwnFile,
	"internal/access/spacefileread.go SpacesLog":              zoneOwnFile,
	"internal/access/spacefileread.go WithSpaceFiles":         zoneOwnFile,
	"internal/access/unsaved.go LoadUnsaved":                  zoneOwnFile,
	"internal/access/unsaved.go WriteUnsaved":                 zoneOwnFile,
	"internal/pages/lastchange.go lastChangeRows":             zoneOwnFile,
	"internal/pages/spacedrop.go DropSpaceDrafts":             zoneOwnFile,
	"internal/pages/spacedrop.go DropUserDrafts":              zoneOwnFile,
	"internal/pages/spacedrop.go dropDraftsIn":                zoneOwnFile,
	"internal/search/spacedrop.go dropQueriesOf":              zoneOwnFile,
	"internal/search/spacedrop.go dropSpaceIndex":             zoneOwnFile,
	"internal/search/spacedrop.go dropSpaceVectors":           zoneOwnFile,
	"internal/shared/watchdrop.go DropSpaceWatches":           zoneOwnFile,
	"internal/shared/watchdrop.go DropWatchFile":              zoneOwnFile,
	"internal/spaces/spacedrop.go DropSpacePlaces":            zoneOwnFile,
	"internal/spaces/spacedrop.go dropRemovedUsersFiles":      zoneOwnFile,
	"internal/spaces/spacedrop.go userThere":                  zoneOwnFile,
	"internal/tasks/spacedrop.go DropArchiveDocs":             zoneOwnFile,
	"internal/tasks/spacedrop.go DropTasksMark":               zoneOwnFile,
	"internal/tasks/taskseen.go DropSeenFile":                 zoneOwnFile,
	"internal/pages/merge.go CleanLeftDrafts":                 zoneOwnFile,
	"internal/pages/merge.go DraftLeft":                       zoneOwnFile,
	"internal/pages/merge.go DropDraft":                       zoneOwnFile,
	"internal/pages/merge.go LeaveDraft":                      zoneOwnFile,
	"internal/pages/takennote.go NoteTaken":                   zoneOwnFile,
	"internal/pages/takennote.go Taken":                       zoneOwnFile,
	"internal/content/namehistory.go WatchesUnder":            zoneOwnFile,
	"internal/content/namehistory.go nameHistoryThere":        zoneOwnFile,
	"internal/tasks/taskfilesmend.go openSequenceRels":        zoneOwnFile,
	"internal/tasks/taskseen.go loadSeen":                     zoneOwnFile,
	"internal/tasks/taskseen.go setLook":                      zoneOwnFile,
	"internal/shared/watchfile.go ChangeWatches":              zoneOwnFile,
	"internal/shared/watchfile.go loadWatches":                zoneOwnFile,
	"internal/shared/watchfile.go ReadWatched":                zoneOwnFile,
	"internal/news/digest.go WriteWake":                       zoneOwnFile,
	"internal/news/digest.go loadDigests":                     zoneOwnFile,
	"internal/news/digest.go sendDigests":                     zoneOwnFile,
	"internal/web/email.go Server.countMail":                  zoneOwnFile,
	"internal/web/email.go Server.mailConfirm":                zoneOwnFile,
	"internal/web/signout.go Server.signOut":                  zoneOwnFile,
	"internal/web/signout.go readSignedOut":                   zoneOwnFile,
	"internal/spaces/links.go ReadLinks":                      zoneOwnFile,
	"internal/spaces/links.go changeLinks":                    zoneOwnFile,
	"internal/spaces/signup.go NoteRemoved":                   zoneOwnFile,
	"internal/spaces/signup.go removedUsers":                  zoneOwnFile,
	"internal/wiki/startup.go cutOffMove":                     zoneOwnFile,
	"internal/wiki/startup.go adoptCutOffLine":                zoneOwnFile,
	"internal/wiki/startup.go finishSequences":                zoneOwnFile,
	"internal/spaces/spacemove.go FinishSpaceMove":            zoneOwnFile,
	"internal/search/retrieval.go LogQuery":                   zoneLocal,
	"internal/search/searchindex.go groupIndexDirs":           zoneLocal,
	"internal/search/searchindex.go throughLink":              zoneLocal,
	"internal/search/semantic.go SemanticForTest":             zoneLocal,
	"internal/search/semantic.go SemanticFromEnv":             zoneLocal,
	"internal/wiki/imports.go DropImportsOf":                  zoneLocal,
	"internal/wiki/imports.go readWaiting":                    zoneLocal,
	"transfercut.go exportRun.copySettings":                   zoneTransfer,
	"transferstate.go exportPrivateSpaceFiles":                zoneTransfer,
	"transferstate.go exportSpaceFiles":                       zoneTransfer,
	"transferstate.go exportUserFiles":                        zoneTransfer,
	"transferstate.go exportLastChange":                       zoneTransfer,
	"transferstate.go readSpaceFiles":                         zoneTransfer,
	"transferstate.go spaceFiles.readMade":                    zoneTransfer,
	"transferstate.go readUserFiles":                          zoneTransfer,
	"transferstate.go spaceFiles.readPrivate":                 zoneTransfer,
	"transferstate.go spaceFiles.write":                       zoneTransfer,
	"transferstate.go userFiles.write":                        zoneTransfer,
}

// Each read that stays (storageReadsStay) is one storageReadsToday still
// counts, and says why: a reason doesn't outlive its read, nor is a read
// kept without one.
func TestEachStorageReadThatStaysSaysWhy(t *testing.T) {
	for where, why := range storageReadsStay {
		if storageReadsToday[where] == 0 {
			t.Errorf("%s: kept with a reason, but storageReadsToday counts no read there: take it out of storageReadsStay", where)
		}
		if strings.TrimSpace(why) == "" {
			t.Errorf("%s: stays without a reason", where)
		}
	}
}

// The store keeps the page store it was first opened on, with the name
// rules of that first call (store.OpenPages: functions can't be compared,
// so a later caller's are never looked at): a second caller, opening it
// first with rules of its own, would hold the access layer's page store to
// those. So OpenPages has one caller, access's wikiPages (Access.PageStore
// and what access asks of the store beside the pages), which hands the
// access layer's pageRules every time; a use anywhere else (a call or a
// value handed on) fails here. Not seen: the tests, which open stores of
// their own folders, and a call through an interface of the caller's own
// (a review reads for one).
func TestThePageStoreIsOpenedByAccessAlone(t *testing.T) {
	s := readTypedSource(t)
	var open types.Object
	if tn, _ := s.store.Scope().Lookup("Store").(*types.TypeName); tn != nil {
		open, _, _ = types.LookupFieldOrMethod(types.NewPointer(tn.Type()), true, s.store, "OpenPages")
	}
	if _, ok := open.(*types.Func); !ok {
		t.Fatal("the store has no method Store.OpenPages: the guard would pass whatever the source says. Name what opens the pages now.")
	}
	found := s.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		return ok && s.info.Uses[id] == open
	})
	holdTo(t, nil, found, map[string]int{"internal/access/pagepaths.go wikiPages": 1}, "an opening of the pages' store (Store.OpenPages) but access's wikiPages'",
		"Ask Access.PageStore for the pages, which opens them on the access layer's name rules.")
}
