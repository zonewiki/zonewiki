package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"strings"
	"testing"
)

// The wiki's files are read through the store (storage plan, the ratchet):
// above it, in package main and the layers that hold the wiki's code
// (storageReadsAbove), what reads the disk itself is counted, by what it
// is (any import name, a call or a value handed on): whatever of os, io/fs
// and path/filepath reads a file or a folder (storageReadsStd: an open, a
// listing, a stat, a link read or followed, a walk, a Glob, an FS made of a
// folder or read), any method ModTime and ChangeTime (a file's facts read
// for its time), and the disk half of pagefiles (storageReadsPagefiles). storageReadsToday lists today's,
// each function with how many; the list only gets shorter, as the pieces
// of the plan move each read onto the store's interface (storage.Pages),
// down to the readers that stay (the commands, the settings, .zone's
// files). Not seen: the tests.
func TestTheWikisFilesAreReadThroughTheStore(t *testing.T) {
	s, _ := readTypedSource(t)
	reads := storageReadNames(t, s)
	found := map[string][]string{}
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return false
		}
		fn, isFunc := s.info.Uses[id].(*types.Func)
		return isFunc && (reads[fn] || fn.Name() == "ModTime" && fn.Signature().Recv() != nil)
	}) {
		if storageReadAbove(where) {
			found[where] = append(found[where], at...)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, len(found[where])) }))
	}
	holdTo(t, nil, found, storageReadsToday, "the wiki's folder read past the store (an open, a listing, a stat, a link, a walk, a Glob, an FS, a ModTime, pagefiles' disk half)",
		"Ask the store (storage.Pages: Read, Stat, Names, List, Texts, Folders), which keeps \"not there\" apart from \"failed\" and holds the name rules.")
}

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

// storageReadsStd: what of os, io/fs and path/filepath reads a file or a
// folder, by package; a "Type.Method" is a method (of an interface too: a
// call through fs.FS's Open counts, embed.FS's own Open doesn't, it reads
// no disk). Each package's exported functions were gone through; left out:
// what only writes (Create, WriteFile, Mkdir, Remove, Rename, Chmod, …,
// and Root's of these: a write is not a read past the store's name rules,
// and MkdirAll/RemoveAll look only to write); what doesn't read the wiki's
// folder (Getwd, Chdir, Executable, the user's folders, TempDir, Pipe,
// NewFile, StartProcess, filepath.Abs, which asks only Getwd); what reads
// nothing (fs.Sub, SameFile, FileInfoToDirEntry, the Format functions,
// filepath's names); and what reads through a file already opened (File's
// Read, ReadAt, Stat, Seek, WriteTo: the open is counted), but for a
// folder's listing, which is a read of its own each time.
var storageReadsStd = map[string][]string{
	"os": {"ReadFile", "Open", "OpenFile", "OpenInRoot", "OpenRoot", "ReadDir", "Stat", "Lstat", "Readlink", "DirFS", "CopyFS",
		"File.ReadDir", "File.Readdir", "File.Readdirnames",
		"Root.Open", "Root.OpenFile", "Root.OpenRoot", "Root.ReadFile", "Root.Readlink", "Root.Stat", "Root.Lstat", "Root.FS"},
	"path/filepath": {"WalkDir", "Walk", "Glob", "EvalSymlinks"},
	"io/fs": {"WalkDir", "ReadFile", "ReadDir", "Stat", "Lstat", "ReadLink", "Glob",
		"FS.Open", "ReadFileFS.ReadFile", "ReadDirFS.ReadDir", "StatFS.Stat", "GlobFS.Glob", "ReadLinkFS.ReadLink", "ReadLinkFS.Lstat",
		"ReadDirFile.ReadDir"},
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
		add(typedSource.im.pkgs[path], names...)
	}
	add(s.pagefiles, storageReadsPagefiles...)
	add(s.store, "ChangeTime") // a file's facts read for its time, as ModTime
	add(s.wiki, "ChangeTime")
	return reads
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
	"commands.go userCommand.remove":                             1,
	"eval.go loadFloors":                                         1,
	"eval.go loadQuestions":                                      1,
	"eval.go newQueries":                                         2,
	"internal/access/access.go SeenFolders":                      1,
	"internal/access/access.go UnseenAtTop":                      1,
	"internal/access/access.go seenPlacesIn":                     1,
	"internal/access/access.go spaceGuidesReading":               3,
	"internal/access/grants.go ReadGrants":                       3,
	"internal/access/grants.go RegroupGrants":                    1,
	"internal/access/grants.go RevokeGrants":                     1,
	"internal/access/guides.go ForgetGuideReadings":              1,
	"internal/access/guides.go GuideReading.pulledSlugs":         1,
	"internal/access/guides.go MovePullsRefused":                 1,
	"internal/access/guides.go PullTarget":                       1,
	"internal/access/guides.go wikiGuideReading":                 3,
	"internal/access/ownerholds.go OwnerHolds":                   1,
	"internal/access/ownerholds.go StrictRegistry":               2,
	"internal/access/ownerholds.go listFolders":                  2,
	"internal/access/pagepaths.go SafePath":                      2,
	"internal/access/pagepaths.go WikiRoot":                      1,
	"internal/access/pagepaths.go walkPages":                     3,
	"internal/access/place.go TaskFilesFolders":                  1,
	"internal/access/place.go TaskFolderAnywhere":                1,
	"internal/access/place.go foldersOnDisk":                     1,
	"internal/access/place.go madeSpacesOnDisk":                  1,
	"internal/access/place.go readDirThere":                      1,
	"internal/access/place.go spacesFolderStat":                  1,
	"internal/access/placefolders.go FolderHolds":                1,
	"internal/access/placefolders.go Missing":                    1,
	"internal/access/placefolders.go RemovePlaceFolder":          3,
	"internal/access/placefolders.go UploadsKept":                1,
	"internal/access/placefolders.go liesFolded":                 1,
	"internal/access/private.go SharedNewOffer":                  1,
	"internal/access/spacefile.go AppendSpaceLog":                1,
	"internal/access/spacefile.go MainSpaceFileThere":            1,
	"internal/access/spacefile.go SpaceFileCutOff":               1,
	"internal/access/spacefile.go WriteGroupSpaces":              1,
	"internal/access/spacefile.go WriteMainSpaceAtStart":         1,
	"internal/access/spacefile.go WriteMainSpaceUntaken":         1,
	"internal/access/spacefile.go writeHeldSpaceFile":            1,
	"internal/access/spacelists.go spaceListsLook":               2,
	"internal/access/unsaved.go LoadUnsaved":                     1,
	"internal/content/changes.go UncommittedEntries":             1,
	"internal/content/cuttemps.go SweepAtStart":                  3,
	"internal/content/cuttemps.go cutTempsInnerRepo":             1,
	"internal/content/cuttemps.go cutTempsRealFolder":            1,
	"internal/content/files.go DocsRoot":                         4,
	"internal/content/files.go ModTime":                          1,
	"internal/content/files.go PublicFiles":                      1,
	"internal/content/files.go PublicNear":                       1,
	"internal/content/files.go ReadDoc":                          1,
	"internal/content/files.go builtTime":                        2,
	"internal/content/files.go fsExists":                         1,
	"internal/content/folders.go folderPage":                     2,
	"internal/content/folders.go folderSummary":                  3,
	"internal/content/grep.go plainGrep":                         1,
	"internal/content/listrename.go listRenamePlan.scanPages":    1,
	"internal/content/manual.go ManualFind":                      2,
	"internal/content/manual.go ManualPages":                     1,
	"internal/content/manual.go ManualTopics":                    1,
	"internal/content/merge.go CleanLeftDrafts":                  2,
	"internal/content/merge.go DraftLeft":                        1,
	"internal/content/merge.go DropDraft":                        1,
	"internal/content/moveuploads.go DropStagedCopies":           2,
	"internal/content/moveuploads.go PlanUploads":                2,
	"internal/content/moveuploads.go copyUpload":                 1,
	"internal/content/moveuploads.go makeFolders":                2,
	"internal/content/moveuploads.go uploadCopy.stillAsPlanned":  1,
	"internal/content/moveuploads.go uploadCopyOf":               3,
	"internal/content/pagemoves.go MoveFolder":                   2,
	"internal/content/pageops.go EnsurePrivateHome":              1,
	"internal/content/pageops.go KeepPending":                    1,
	"internal/content/pageops.go WritablePage":                   1,
	"internal/content/pageops.go heldBefore":                     1,
	"internal/content/pageops.go writesOver":                     1,
	"internal/content/pageopsedit.go ChangePageOp":               1,
	"internal/content/pageopsedit.go RelinkOp":                   1,
	"internal/content/pageopsedit.go RestoreDeletedOp":           1,
	"internal/content/pageopsedit.go WritePagesOp":               1,
	"internal/content/pageopsedit.go restoreText":                1,
	"internal/content/pageopsimport.go ImportOp":                 3,
	"internal/content/pageopsimport.go checkImportFolder":        1,
	"internal/content/pageopsimport.go copyNewFiles":             1,
	"internal/content/pageopsimport.go freeImportName":           1,
	"internal/content/pageopsimport.go importHome":               2,
	"internal/content/pageopsimport.go isEmptyFolder":            2,
	"internal/content/pageopsrename.go CheckFolderPages":         1,
	"internal/content/pageopsrename.go checkTarget":              1,
	"internal/content/pageopsrename.go tagSeenInPages":           1,
	"internal/content/pageopsundo.go undoPlan.page":              1,
	"internal/content/pageopsundo.go undoPlan.upload":            1,
	"internal/content/pages.go IsNoshare":                        4,
	"internal/content/pages.go ListQuicknote":                    1,
	"internal/content/pages.go PageFromInput":                    1,
	"internal/content/pages.go PageMetaEntryOf":                  4,
	"internal/content/pages.go Req.PageStats":                    2,
	"internal/content/pages.go movedText":                        1,
	"internal/content/quicknotes.go CreateQuicknote":             1,
	"internal/content/quicknotes.go appendAsked":                 3,
	"internal/content/repointlinks.go referenceWrites":           1,
	"internal/content/taskfilesmend.go MayCarryTaskFiles":        3,
	"internal/content/taskfilesmend.go MendTaskFiles":            1,
	"internal/content/taskfilesmend.go TaskFolderElsewhere":      1,
	"internal/content/tasklogic.go closedPrivateOwners":          2,
	"internal/content/tasklogic.go taskFileChangedIDs":           1,
	"internal/content/taskrecords.go TasksMtimes":                2,
	"internal/content/taskrecords.go archiveDocs":                1,
	"internal/content/taskrecords.go taskFileRecords":            2,
	"internal/content/taskseen.go loadSeen":                      2,
	"internal/content/tasksetup.go TasksChecked":                 2,
	"internal/content/tasksetup.go taskDirs":                     1,
	"internal/content/uploads.go FreeUploadName":                 1,
	"internal/content/uploads.go StoreUpload":                    1,
	"internal/content/uploads.go UploadPath":                     2,
	"internal/content/uploads.go carryTaskFiles":                 1,
	"internal/content/watchfile.go loadWatches":                  1,
	"internal/content/watchfile.go readWatched":                  1,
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
	"internal/mcp/mcptools.go Tools.history":                     1,
	"internal/mcp/mcptools.go Tools.listPages":                   2,
	"internal/mcp/mcpwrite.go Tools.fileNote":                    1,
	"internal/mcp/mcpwrite.go Tools.restorePage":                 1,
	"internal/news/digest.go loadDigests":                        1,
	"internal/news/mentions.go MentionsFor":                      1,
	"internal/news/mentions.go pageTextNow":                      1,
	"internal/news/watch.go WatchKey":                            1,
	"internal/search/retrieval.go LogQuery":                      2,
	"internal/search/searchdocs.go PerPage":                      1,
	"internal/search/searchdocs.go TextCache.of":                 3,
	"internal/search/searchindex.go groupIndexDirs":              1,
	"internal/search/searchindex.go throughLink":                 1,
	"internal/search/semantic.go SemanticSource":                 1,
	"internal/search/semantic.go semanticFiles":                  2,
	"internal/web/admin.go Server.usersData":                     1,
	"internal/web/admin.go Server.usersPage":                     1,
	"internal/web/editweb.go Server.newPageOfferOf":              2,
	"internal/web/editweb.go Server.readEditAsked":               2,
	"internal/web/editweb.go Server.readEditorSave":              1,
	"internal/web/email.go Server.countMail":                     1,
	"internal/web/gettingstartedweb.go Server.examplePagesRoute": 1,
	"internal/web/gettingstartedweb.go Server.gettingStarted":    1,
	"internal/web/help.go Server.ManualMain":                     2,
	"internal/web/help.go specDocs":                              1,
	"internal/web/history.go Server.diffUncommitted":             2,
	"internal/web/history.go Server.diffView":                    1,
	"internal/web/history.go Server.historyView":                 2,
	"internal/web/history.go Server.revisionView":                2,
	"internal/web/importsweb.go Server.importApply":              1,
	"internal/web/importsweb.go Server.importUpload":             1,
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
	"internal/web/server.go Listen":                              1,
	"internal/web/signout.go readSignedOut":                      1,
	"internal/web/static.go serveFS":                             1,
	"internal/web/static.go serveGzipped":                        2,
	"internal/web/static.go servePacked":                         2,
	"internal/web/static.go servePath":                           1,
	"internal/web/tellweb.go Server.tellRoute":                   1,
	"internal/web/uploadsweb.go Server.apiUpload":                1,
	"internal/web/views.go Server.buildBreadcrumb":               1,
	"internal/web/views.go Server.changeStamp":                   5,
	"internal/web/views.go Server.lastChanged":                   2,
	"internal/web/views.go Server.outlinks":                      1,
	"internal/web/views.go Server.pageFiles":                     1,
	"internal/web/views.go Server.pasteHint":                     2,
	"internal/wiki/gettingstarted.go ExamplePagesOp":             1,
	"internal/wiki/gettingstarted.go examplePages":               1,
	"internal/wiki/imports.go ConvertImport":                     1,
	"internal/wiki/imports.go DropImportsOf":                     1,
	"internal/wiki/imports.go PlanSize":                          1,
	"internal/wiki/imports.go SweepImports":                      3,
	"internal/wiki/imports.go UnpackImport":                      2,
	"internal/wiki/imports.go readWaiting":                       1,
	"internal/wiki/links.go ReadLinks":                           1,
	"internal/wiki/naming.go cutOffMove":                         1,
	"internal/wiki/naming.go noshareTakenBack":                   2,
	"internal/wiki/settingsedit.go saveConfig":                   2,
	"internal/wiki/settingsedit.go settingsChangeTakenBack":      1,
	"internal/wiki/signup.go removedUsers":                       1,
	"internal/wiki/signup.go userNameHasHistory":                 3,
	"internal/wiki/spaceentries.go rewriteSpaceMembers":          1,
	"internal/wiki/spaceentries.go spaceFileNames":               1,
	"internal/wiki/spacefolders.go moveFolderInto":               1,
	"internal/wiki/spacemoves.go ShareTargets":                   1,
	"internal/wiki/spaceops.go FolderFreeToTake":                 2,
	"internal/wiki/spaceops.go MakeGroupHomeOp":                  1,
	"internal/wiki/spaceops.go MakeSpaceOnHost":                  1,
	"internal/wiki/spaceops.go SpaceNameTaken":                   1,
	"internal/wiki/spaceops.go folderInTheWay":                   1,
	"internal/wiki/spaceops.go guidePulledPages":                 1,
	"internal/wiki/spaceops.go keepPlainListsFind":               1,
	"internal/wiki/spaceops.go lookedAt":                         1,
	"internal/wiki/spaceops.go makePrivateAgain":                 1,
	"internal/wiki/spaceops.go makePrivateRefused":               1,
	"internal/wiki/spaceops.go shareHome":                        1,
	"internal/wiki/spaceops.go watchesName":                      2,
	"internal/wiki/spaceview.go SpacesChanges":                   1,
	"internal/wiki/startup.go ensureHomePage":                    1,
	"internal/wiki/storenames.go ChangeTime":                     1,
	"main.go licenseFiles":                                       1,
	"main.go licensesMain":                                       1,
	"transfer.go archiveBranch":                                  1,
	"transfer.go countPages":                                     1,
	"transfer.go exportRun.addSettings":                          1,
	"transfer.go exportRun.destination":                          1,
	"transfer.go exportRun.openWiki":                             1,
	"transfer.go importRun.makeStage":                            1,
	"transfer.go importRun.moveIntoPlace":                        1,
	"transfer.go importRun.openWiki":                             1,
	"transfer.go importRun.readSettings":                         1,
	"transfer.go importWiki":                                     1,
	"transferstate.go exportPrivateSpaceFiles":                   2,
	"transferstate.go exportSpaceFiles":                          3,
	"transferstate.go exportUserFiles":                           1,
	"transferstate.go readSpaceFiles":                            3,
	"transferstate.go readUserFiles":                             2,
	"transferstate.go spaceFiles.readPrivate":                    2,
}
