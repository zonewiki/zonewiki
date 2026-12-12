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
// variable (the call names no function that reads); x/sys/unix (no
// package here imports it).
func TestTheWikisFilesAreReadThroughTheStore(t *testing.T) {
	s, _ := readTypedSource(t)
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
// the ratchet counts; package main's files have no folder.
var storageReadsAbove = []string{"internal/access/", "internal/content/", "internal/search/", "internal/news/", "internal/wiki/",
	"internal/mcp/", "internal/web/"}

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
	add(s.wiki, "ChangeTime")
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
	"commands.go openConfig":                                     2,
	"commands.go spaceMain":                                      2,
	"commands.go userCommand.remove":                             1,
	"eval.go evalMain":                                           1,
	"eval.go loadFloors":                                         1,
	"eval.go loadQuestions":                                      1,
	"eval.go newQueries":                                         2,
	"internal/access/access.go SeenFolders":                      1,
	"internal/access/access.go UnseenAtTop":                      1,
	"internal/access/access.go seenPlacesIn":                     1,
	"internal/access/access.go spaceGuidesReading":               3,
	"internal/access/accessstruct.go commitTasks":                1,
	"internal/access/grants.go ChangeGrants":                     2,
	"internal/access/grants.go ReadGrants":                       3,
	"internal/access/grants.go RegroupGrants":                    1,
	"internal/access/grants.go RevokeGrants":                     1,
	"internal/access/guides.go ForgetGuideReadings":              1,
	"internal/access/guides.go GuideReading.pulledSlugs":         1,
	"internal/access/guides.go MovePullsRefused":                 1,
	"internal/access/guides.go PullTarget":                       1,
	"internal/access/guides.go wikiGuideReading":                 3,
	"internal/access/membership.go SeesTaskFiles":                1,
	"internal/access/ownerholds.go OwnerHolds":                   2,
	"internal/access/ownerholds.go StrictRegistry":               2,
	"internal/access/ownerholds.go listFolders":                  2,
	"internal/access/pagepaths.go SafePath":                      2,
	"internal/access/pagepaths.go WikiRoot":                      1,
	"internal/access/pagepaths.go walkPages":                     3,
	"internal/access/place.go StrayMarksLine":                    1,
	"internal/access/place.go TaskFilesFolders":                  1,
	"internal/access/place.go TaskFolderAnywhere":                1,
	"internal/access/place.go foldersOnDisk":                     1,
	"internal/access/place.go madeSpacesOnDisk":                  1,
	"internal/access/place.go readDirThere":                      1,
	"internal/access/place.go spacesFolderStat":                  1,
	"internal/access/place.go taskFilesOwner":                    1,
	"internal/access/placefolders.go FolderHasHistory":           1,
	"internal/access/placefolders.go FolderHolds":                1,
	"internal/access/placefolders.go Missing":                    1,
	"internal/access/placefolders.go RemovePlaceFolder":          4,
	"internal/access/placefolders.go UploadsKept":                1,
	"internal/access/placefolders.go liesFolded":                 1,
	"internal/access/private.go SharedNewOffer":                  1,
	"internal/access/spacefile.go AppendSpaceLog":                1,
	"internal/access/spacefile.go EditHeldSpaceFile":             1,
	"internal/access/spacefile.go LockSpaceFile":                 1,
	"internal/access/spacefile.go MainSpaceFileThere":            1,
	"internal/access/spacefile.go SpaceFileCutOff":               2,
	"internal/access/spacefile.go TakeSpaces":                    1,
	"internal/access/spacefile.go UnmakeSpace":                   1,
	"internal/access/spacefile.go WriteGroupSpaces":              1,
	"internal/access/spacefile.go WriteMainSpaceAtStart":         1,
	"internal/access/spacefile.go WriteMainSpaceUntaken":         1,
	"internal/access/spacefile.go writeHeldSpaceFile":            2,
	"internal/access/spacelists.go spaceListNames":               1,
	"internal/access/spacelists.go spaceListsLook":               2,
	"internal/access/unsaved.go ClaimUnsaved":                    1,
	"internal/access/unsaved.go LoadUnsaved":                     1,
	"internal/access/unsaved.go WriteUnsaved":                    1,
	"internal/content/changes.go ChangesSeen":                    1,
	"internal/content/changes.go GitLog":                         1,
	"internal/content/changes.go UncommittedEntries":             2,
	"internal/content/changes.go renameCut":                      1,
	"internal/content/changes.go renames.of":                     1,
	"internal/content/contentstruct.go NewIn":                    1,
	"internal/content/cuttemps.go SweepAtStart":                  4,
	"internal/content/cuttemps.go cutTempsInnerRepo":             1,
	"internal/content/cuttemps.go cutTempsRealFolder":            1,
	"internal/content/files.go DocsRoot":                         4,
	"internal/content/files.go ModTime":                          1,
	"internal/content/files.go PublicFiles":                      1,
	"internal/content/files.go PublicNear":                       3,
	"internal/content/files.go ReadDoc":                          1,
	"internal/content/files.go builtTime":                        2,
	"internal/content/files.go fsExists":                         1,
	"internal/content/folders.go folderPage":                     2,
	"internal/content/folders.go folderSummary":                  3,
	"internal/content/grep.go GrepPages":                         1,
	"internal/content/grep.go plainGrep":                         1,
	"internal/content/lastchange.go LastCommitsNow":              1,
	"internal/content/lastchange.go startScan":                   1,
	"internal/content/listfollow.go FollowListOp":                1,
	"internal/content/listrename.go ApplyListRename":             3,
	"internal/content/listrename.go listRenamePlan.scanPages":    1,
	"internal/content/listrename.go listRenamePlan.scanTasks":    2,
	"internal/content/listrename.go newListPlan":                 1,
	"internal/content/listrename.go writeListRefs":               1,
	"internal/content/manual.go ManualFind":                      2,
	"internal/content/manual.go ManualPages":                     1,
	"internal/content/manual.go ManualTopics":                    1,
	"internal/content/merge.go CleanLeftDrafts":                  2,
	"internal/content/merge.go CommitDrafts":                     1,
	"internal/content/merge.go CommitFile":                       1,
	"internal/content/merge.go CommitOthersDraft":                2,
	"internal/content/merge.go CommitOthersDrafts":               3,
	"internal/content/merge.go DraftLeft":                        1,
	"internal/content/merge.go DropDraft":                        1,
	"internal/content/merge.go LeaveDraft":                       1,
	"internal/content/moveuploads.go DropStagedCopies":           2,
	"internal/content/moveuploads.go PlanUploads":                2,
	"internal/content/moveuploads.go copyUpload":                 2,
	"internal/content/moveuploads.go makeFolders":                2,
	"internal/content/moveuploads.go untracked":                  1,
	"internal/content/moveuploads.go uploadCopy.stillAsPlanned":  2,
	"internal/content/moveuploads.go uploadCopyOf":               4,
	"internal/content/pagemoves.go MoveFolder":                   3,
	"internal/content/pagemoves.go movePage":                     1,
	"internal/content/pageops.go EnsurePrivateHome":              2,
	"internal/content/pageops.go KeepPending":                    3,
	"internal/content/pageops.go KeepPendingPages":               2,
	"internal/content/pageops.go WritablePage":                   1,
	"internal/content/pageops.go heldBefore":                     1,
	"internal/content/pageops.go stagedTexts":                    1,
	"internal/content/pageops.go textBatch.write":                1,
	"internal/content/pageops.go writesOver":                     1,
	"internal/content/pageopsedit.go ChangePageOp":               2,
	"internal/content/pageopsedit.go DeletePageOp":               1,
	"internal/content/pageopsedit.go RelinkOp":                   1,
	"internal/content/pageopsedit.go RestoreDeletedOp":           1,
	"internal/content/pageopsedit.go SetAsideOp":                 2,
	"internal/content/pageopsedit.go WritePagesOp":               3,
	"internal/content/pageopsedit.go restoreText":                2,
	"internal/content/pageopsedit.go writeDraft":                 2,
	"internal/content/pageopsimport.go ImportOp":                 4,
	"internal/content/pageopsimport.go checkImportFolder":        1,
	"internal/content/pageopsimport.go copyNewFiles":             2,
	"internal/content/pageopsimport.go freeImportName":           1,
	"internal/content/pageopsimport.go importHome":               3,
	"internal/content/pageopsimport.go isEmptyFolder":            2,
	"internal/content/pageopsrename.go CheckFolderPages":         1,
	"internal/content/pageopsrename.go RenameTagOp":              4,
	"internal/content/pageopsrename.go checkTarget":              1,
	"internal/content/pageopsrename.go readTagFiles":             2,
	"internal/content/pageopsrename.go tagSeenInPages":           1,
	"internal/content/pageopsundo.go ApplyUndo":                  2,
	"internal/content/pageopsundo.go CheckUndo":                  1,
	"internal/content/pageopsundo.go UndoChangesOp":              1,
	"internal/content/pageopsundo.go undoLookups":                1,
	"internal/content/pageopsundo.go undoPlan.page":              1,
	"internal/content/pageopsundo.go undoPlan.upload":            1,
	"internal/content/pages.go IsNoshare":                        4,
	"internal/content/pages.go ListQuicknote":                    1,
	"internal/content/pages.go PageFromInput":                    1,
	"internal/content/pages.go PageMetaEntryOf":                  4,
	"internal/content/pages.go Req.OpenTasks":                    2,
	"internal/content/pages.go Req.PageStats":                    2,
	"internal/content/pages.go Req.tasksStamp":                   2,
	"internal/content/pages.go listsKept":                        1,
	"internal/content/pages.go movedText":                        1,
	"internal/content/quicknotes.go AppendQuicknote":             1,
	"internal/content/quicknotes.go CreateQuicknote":             3,
	"internal/content/quicknotes.go appendAsked":                 3,
	"internal/content/repointlinks.go commitApart":               1,
	"internal/content/repointlinks.go referenceWrites":           1,
	"internal/content/taskfilesmend.go MayCarryTaskFiles":        3,
	"internal/content/taskfilesmend.go MendTaskFiles":            3,
	"internal/content/taskfilesmend.go TaskFolderElsewhere":      1,
	"internal/content/taskfilesmend.go taskFilesHome":            1,
	"internal/content/tasklists.go ApplyListDelete":              2,
	"internal/content/tasklists.go CheckListDelete":              1,
	"internal/content/tasklists.go CommitLists":                  1,
	"internal/content/tasklists.go CreateListOp":                 3,
	"internal/content/tasklists.go EnsureGeneralLocked":          2,
	"internal/content/tasklists.go GeneralFor":                   1,
	"internal/content/tasklists.go MineOrder":                    1,
	"internal/content/tasklists.go MoveListTo":                   4,
	"internal/content/tasklists.go PinListOp":                    2,
	"internal/content/tasklists.go PinOrderOp":                   2,
	"internal/content/tasklists.go PinnedLists":                  1,
	"internal/content/tasklists.go PlanListDelete":               2,
	"internal/content/tasklists.go ReorderMine":                  3,
	"internal/content/tasklists.go SetListSettingsOp":            2,
	"internal/content/tasklists.go SetMineParams":                2,
	"internal/content/tasklists.go listPlaceAsked":               2,
	"internal/content/tasklists.go listRegistries":               3,
	"internal/content/tasklists.go listShareAsked":               2,
	"internal/content/tasklists.go mineRegistry":                 1,
	"internal/content/tasklists.go newListRegistry":              1,
	"internal/content/tasklogic.go ClosedYearsIn":                1,
	"internal/content/tasklogic.go RecentUpdates":                1,
	"internal/content/tasklogic.go catchUpTasks":                 1,
	"internal/content/tasklogic.go closedPrivateOwners":          2,
	"internal/content/tasklogic.go pageRefs":                     3,
	"internal/content/tasklogic.go taskFileChangedIDs":           1,
	"internal/content/taskrecords.go SaveArchiveDocs":            1,
	"internal/content/taskrecords.go TaskRecord.FullTask":        1,
	"internal/content/taskrecords.go TaskRecords":                1,
	"internal/content/taskrecords.go TasksMtimes":                3,
	"internal/content/taskrecords.go archiveDocs":                1,
	"internal/content/taskrecords.go taskFileRecords":            3,
	"internal/content/tasks.go AddComment":                       1,
	"internal/content/tasks.go AssignedOpen":                     1,
	"internal/content/tasks.go CreateTask":                       2,
	"internal/content/tasks.go DeleteTasksLocked":                2,
	"internal/content/tasks.go FindForWriteLocked":               1,
	"internal/content/tasks.go ReorderTasks":                     2,
	"internal/content/tasks.go TagTasks":                         2,
	"internal/content/tasks.go taskUndoLocked":                   2,
	"internal/content/tasks.go updateTaskLocked":                 1,
	"internal/content/tasks.go writeNewTaskLocked":               1,
	"internal/content/taskseen.go loadSeen":                      2,
	"internal/content/taskseen.go setLook":                       1,
	"internal/content/tasksetup.go FileInGeneral":                6,
	"internal/content/tasksetup.go SetUpTasks":                   2,
	"internal/content/tasksetup.go TasksChecked":                 2,
	"internal/content/tasksetup.go taskDirs":                     1,
	"internal/content/uploads.go FreeUploadName":                 1,
	"internal/content/uploads.go StoreUpload":                    5,
	"internal/content/uploads.go UploadPath":                     2,
	"internal/content/uploads.go carryTaskFiles":                 2,
	"internal/content/watchfile.go ChangeWatches":                1,
	"internal/content/watchfile.go loadWatches":                  1,
	"internal/content/watchfile.go readWatched":                  1,
	"internal/mcp/mcp.go Tools.HandleMCP":                        2,
	"internal/mcp/mcpargs.go Tools.hostFile":                     1,
	"internal/mcp/mcpargs.go Tools.mcpPageSlug":                  1,
	"internal/mcp/mcpargs.go readPageText":                       1,
	"internal/mcp/mcpfiles.go Tools.UploadFile":                  1,
	"internal/mcp/mcpfiles.go Tools.readFileTool":                3,
	"internal/mcp/mcpfiles.go Tools.uploadTaskRef":               1,
	"internal/mcp/mcpguides.go Tools.folderGuides":               4,
	"internal/mcp/mcpguides.go Tools.guideText":                  2,
	"internal/mcp/mcpguides.go Tools.guidedFolders":              3,
	"internal/mcp/mcpreplace.go replaceSpec.hits":                1,
	"internal/mcp/mcptasks.go Tools.matchingTasks":               1,
	"internal/mcp/mcptasks.go Tools.mcpLinkedTasks":              1,
	"internal/mcp/mcptasks.go Tools.minePositionText":            1,
	"internal/mcp/mcptasks.go Tools.moveBatch":                   1,
	"internal/mcp/mcptasks.go Tools.positionText":                1,
	"internal/mcp/mcptasks.go Tools.taskUpdateText":              1,
	"internal/mcp/mcptools.go Tools.history":                     1,
	"internal/mcp/mcptools.go Tools.listPages":                   2,
	"internal/mcp/mcptools.go Tools.listTags":                    1,
	"internal/mcp/mcptools.go Tools.mcpListsText":                1,
	"internal/mcp/mcptools.go Tools.pageChange":                  1,
	"internal/mcp/mcptools.go Tools.pendingSaid":                 1,
	"internal/mcp/mcpwrite.go Tools.fileNote":                    1,
	"internal/mcp/mcpwrite.go Tools.restorePage":                 1,
	"internal/news/digest.go WriteWake":                          1,
	"internal/news/digest.go digestFor":                          1,
	"internal/news/digest.go loadDigests":                        1,
	"internal/news/digest.go sendDigests":                        2,
	"internal/news/mentions.go MentionsFor":                      1,
	"internal/news/mentions.go pageMentionMail":                  1,
	"internal/news/mentions.go pageTextNow":                      1,
	"internal/news/notify.go TellAssigned":                       1,
	"internal/news/notify.go taskMail":                           1,
	"internal/news/tell.go tellMail":                             1,
	"internal/news/watch.go WatchKey":                            1,
	"internal/search/retrieval.go LogQuery":                      2,
	"internal/search/searchdocs.go PerPage":                      1,
	"internal/search/searchdocs.go TextCache.of":                 3,
	"internal/search/searchindex.go DocSet.Load":                 1,
	"internal/search/searchindex.go DocSet.build":                3,
	"internal/search/searchindex.go IndexCache.startFiles":       1,
	"internal/search/searchindex.go groupIndexDirs":              1,
	"internal/search/searchindex.go throughLink":                 1,
	"internal/search/semantic.go SemanticForTest":                1,
	"internal/search/semantic.go SemanticFromEnv":                1,
	"internal/search/semantic.go SemanticSource":                 1,
	"internal/search/semantic.go semanticFiles":                  2,
	"internal/web/admin.go Server.usersData":                     1,
	"internal/web/admin.go Server.usersPage":                     1,
	"internal/web/editweb.go Server.newPageOfferOf":              2,
	"internal/web/editweb.go Server.readEditAsked":               3,
	"internal/web/editweb.go Server.readEditorSave":              1,
	"internal/web/email.go Server.countMail":                     2,
	"internal/web/email.go Server.mailConfirm":                   1,
	"internal/web/gettingstartedweb.go Server.examplePagesRoute": 1,
	"internal/web/gettingstartedweb.go Server.gettingStarted":    1,
	"internal/web/help.go Server.ManualMain":                     2,
	"internal/web/help.go specDocs":                              1,
	"internal/web/history.go Server.apiCommitAll":                1,
	"internal/web/history.go Server.apiCommitFile":               1,
	"internal/web/history.go Server.diffUncommitted":             3,
	"internal/web/history.go Server.diffView":                    3,
	"internal/web/history.go Server.historyView":                 3,
	"internal/web/history.go Server.revisionView":                3,
	"internal/web/importsweb.go Server.importApply":              1,
	"internal/web/importsweb.go Server.importUpload":             2,
	"internal/web/importsweb.go Server.readImportForm":           1,
	"internal/web/pagemenuweb.go Server.apiPagesList":            4,
	"internal/web/pagemenuweb.go Server.appendAsk":               1,
	"internal/web/pagemenuweb.go Server.linkFrom":                1,
	"internal/web/pagemenuweb.go Server.promotePage":             1,
	"internal/web/privateweb.go Server.groupRoute":               1,
	"internal/web/privateweb.go Server.privateRoute":             1,
	"internal/web/routes.go Server.apiPagePreview":               2,
	"internal/web/routes.go Server.apiToggleCheckbox":            3,
	"internal/web/routes.go Server.viewPage":                     2,
	"internal/web/security.go Server.setSessionHash":             1,
	"internal/web/server.go Listen":                              1,
	"internal/web/server.go Server.checks":                       1,
	"internal/web/server.go Server.countRequests":                1,
	"internal/web/server.go Server.exitWhenIdle":                 1,
	"internal/web/signout.go Server.signOut":                     1,
	"internal/web/signout.go readSignedOut":                      1,
	"internal/web/static.go serveFS":                             1,
	"internal/web/static.go serveGzipped":                        2,
	"internal/web/static.go servePacked":                         2,
	"internal/web/static.go servePath":                           1,
	"internal/web/tasksapi.go Server.apiBatchComplete":           2,
	"internal/web/tasksapi.go Server.apiBatchUpdate":             2,
	"internal/web/tasksapi.go Server.apiClosed":                  2,
	"internal/web/tasksapi.go Server.apiClosedCount":             1,
	"internal/web/tasksapi.go Server.apiDeleteComment":           1,
	"internal/web/tasksapi.go Server.apiEditComment":             1,
	"internal/web/tasksapi.go Server.apiExport":                  1,
	"internal/web/tasksapi.go Server.apiImport":                  1,
	"internal/web/tasksapi.go Server.apiListTasks":               1,
	"internal/web/tasksapi.go Server.apiReorder":                 2,
	"internal/web/tasksapi.go Server.apiRestore":                 3,
	"internal/web/tasksapi.go Server.planImport":                 2,
	"internal/web/tasksembed.go Server.allTasksParams":           1,
	"internal/web/tasksembed.go Server.setAllTasksParams":        2,
	"internal/web/tellweb.go Server.tellRoute":                   1,
	"internal/web/uploadsweb.go Server.apiUpload":                1,
	"internal/web/usageweb.go Server.usageGate":                  1,
	"internal/web/usageweb.go Server.usagePage":                  1,
	"internal/web/views.go Server.buildBreadcrumb":               1,
	"internal/web/views.go Server.changeStamp":                   5,
	"internal/web/views.go Server.lastChanged":                   2,
	"internal/web/views.go Server.outlinks":                      1,
	"internal/web/views.go Server.pageFiles":                     1,
	"internal/web/views.go Server.pasteHint":                     2,
	"internal/web/views.go partials":                             1,
	"internal/web/views.go views":                                1,
	"internal/wiki/forgot.go MailReset":                          1,
	"internal/wiki/gettingstarted.go ExamplePagesOp":             1,
	"internal/wiki/gettingstarted.go examplePages":               1,
	"internal/wiki/imports.go ConvertImport":                     2,
	"internal/wiki/imports.go DropImportsOf":                     1,
	"internal/wiki/imports.go PlanSize":                          1,
	"internal/wiki/imports.go SweepImports":                      3,
	"internal/wiki/imports.go UnpackImport":                      5,
	"internal/wiki/imports.go readWaiting":                       1,
	"internal/wiki/links.go ReadLinks":                           1,
	"internal/wiki/links.go changeLinks":                         2,
	"internal/wiki/naming.go NamingRefused":                      2,
	"internal/wiki/naming.go NameAtStart":                        1,
	"internal/wiki/naming.go nameWiki":                           2,
	"internal/wiki/naming.go noshareTakenBack":                   4,
	"internal/wiki/settingsedit.go changeSettings":               1,
	"internal/wiki/settingsedit.go reloadSettings":               2,
	"internal/wiki/settingsedit.go saveConfig":                   4,
	"internal/wiki/settingsedit.go settingsChangeTakenBack":      2,
	"internal/wiki/signup.go MailSignup":                         2,
	"internal/wiki/signup.go NoteRemoved":                        2,
	"internal/wiki/signup.go authoredBy":                         1,
	"internal/wiki/signup.go namedInTasks":                       2,
	"internal/wiki/signup.go removedUsers":                       1,
	"internal/wiki/signup.go userNameHasHistory":                 3,
	"internal/wiki/spaceask.go askMail":                          1,
	"internal/wiki/spaceentries.go logPeopleMoved":               1,
	"internal/wiki/spaceentries.go rewriteSpaceMembers":          2,
	"internal/wiki/spaceentries.go spaceFileNames":               1,
	"internal/wiki/spacefolders.go moveFolderInto":               1,
	"internal/wiki/spacemoves.go ShareTargets":                   1,
	"internal/wiki/spaceops.go FolderFreeToTake":                 2,
	"internal/wiki/spaceops.go MakeGroupHomeOp":                  2,
	"internal/wiki/spaceops.go MakeSpaceOnHost":                  1,
	"internal/wiki/spaceops.go SpaceNameTaken":                   1,
	"internal/wiki/spaceops.go carriedTasksLocked":               2,
	"internal/wiki/spaceops.go carryList":                        1,
	"internal/wiki/spaceops.go folderInTheWay":                   1,
	"internal/wiki/spaceops.go guidePulledPages":                 1,
	"internal/wiki/spaceops.go keepPlainLists":                   1,
	"internal/wiki/spaceops.go keepPlainListsFind":               1,
	"internal/wiki/spaceops.go listMovesRead":                    2,
	"internal/wiki/spaceops.go lookedAt":                         1,
	"internal/wiki/spaceops.go makePrivateAgain":                 1,
	"internal/wiki/spaceops.go makePrivateRefused":               1,
	"internal/wiki/spaceops.go makePrivateTasks":                 1,
	"internal/wiki/spaceops.go moveIntoPrivate":                  1,
	"internal/wiki/spaceops.go setPrivateTitle":                  1,
	"internal/wiki/spaceops.go shareHome":                        2,
	"internal/wiki/spaceops.go watchesName":                      2,
	"internal/wiki/spaceview.go SpacesChanges":                   1,
	"internal/wiki/startup.go MakeReady":                         6,
	"internal/wiki/startup.go OpenFolder":                        4,
	"internal/wiki/startup.go StartFromSettings":                 1,
	"internal/wiki/startup.go cutOffMove":                        1,
	"internal/wiki/startup.go ensureHomePage":                    3,
	"internal/wiki/startup.go startKind":                         3,
	"internal/wiki/storenames.go ChangeTime":                     1,
	"internal/wiki/storenames.go LockFile":                       1,
	"internal/wiki/storenames.go ReadFormatFile":                 1,
	"internal/wiki/wiki.go NewWikiIn":                            1,
	"main.go licenseFiles":                                       1,
	"main.go licensesMain":                                       1,
	"transfer.go archiveBranch":                                  1,
	"transfer.go countPages":                                     1,
	"transfer.go exportRun.addSettings":                          2,
	"transfer.go exportRun.cloneWiki":                            1,
	"transfer.go exportRun.destination":                          1,
	"transfer.go exportRun.openWiki":                             2,
	"transfer.go exportRun.writeArchive":                         1,
	"transfer.go importRun.makeStage":                            1,
	"transfer.go importRun.moveIntoPlace":                        1,
	"transfer.go importRun.openWiki":                             2,
	"transfer.go importRun.readSettings":                         1,
	"transfer.go importRun.unpack":                               1,
	"transfer.go importRun.writeState":                           3,
	"transfer.go importWiki":                                     1,
	"transfer.go writeArchiveFile":                               1,
	"transferstate.go exportPrivateSpaceFiles":                   3,
	"transferstate.go exportSpaceFiles":                          5,
	"transferstate.go exportUserFiles":                           2,
	"transferstate.go readSpaceFiles":                            3,
	"transferstate.go readUserFiles":                             2,
	"transferstate.go spaceFiles.readPrivate":                    2,
	"transferstate.go spaceFiles.write":                          2,
	"transferstate.go userFiles.write":                           1,
}
