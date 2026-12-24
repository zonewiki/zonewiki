package main

import (
	"go/ast"
	"go/types"
	"maps"
	"slices"
	"strings"
	"testing"
)

// The wiki's files are read through the store (storage plan, the ratchet):
// above it, in package main and the layers that hold the wiki's code
// (storageReadsAbove), a file that reads the disk itself is on
// storageReadsIn with why, whatever it reads by: whatever of the std
// packages reads a file or a folder (storageReadsStd: an open, a listing,
// a stat, a link read or followed, a walk, a Glob, an FS made of a folder
// or read, a file served or a template parsed from the disk, any use of
// http.Dir), a call of an fs.FS's methods through any type that holds one
// (storageReadsThroughFS), any method ModTime and ChangeTime (a file's
// facts read for its time), the disk half of pagefiles
// (storageReadsPagefiles), and every function of a package below that
// reads, itself or through others of the packages below (storageReadsBelow,
// found in their source), so a read moved one package down is still one.
// The files only the build with the tag sqlitestore takes are held too.
// Not seen: the tests; a second read in a file or function already listed; a read
// below reached through an interface of its own or a function held in a
// variable (the call names no function that reads); x/sys/unix (the
// store's SameMount alone imports it, for statx, which reads no file).
func TestTheWikisFilesAreReadThroughTheStore(t *testing.T) {
	own, tagged := readTypedSource(t), readTaggedSource(t)
	used := map[string]bool{}
	storageReadsHeld(t, own, nil, used)
	storageReadsHeld(t, tagged, slices.Collect(maps.Keys(own.files)), used)
	for where, why := range storageReadsIn {
		if !used[where] {
			t.Errorf("%s: on storageReadsIn, and reads nothing past the store now: take it out", where)
		}
		if strings.TrimSpace(why) == "" {
			t.Errorf("%s: on storageReadsIn without a reason", where)
		}
	}
}

// storageReadsHeld fails for each read above the store in s's files (but
// those of but) that storageReadsIn doesn't list, and marks in used where
// it found one.
func storageReadsHeld(t *testing.T, s *source, but []string, used map[string]bool) {
	t.Helper()
	reads := storageReadNames(t, s)
	storageReadsBelow(s, reads)
	for where, at := range s.outside(but, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if fn, isFunc := s.info.Uses[id].(*types.Func); isFunc && fn.Name() == "ModTime" && fn.Signature().Recv() != nil {
				return true
			}
		}
		return storageReads(s, reads, n)
	}) {
		file, _, _ := strings.Cut(where, " ")
		_, whole := storageReadsIn[file]
		_, function := storageReadsIn[where]
		used[file], used[where] = true, true
		if storageReadAbove(where) && !whole && !function {
			t.Errorf("%s: the wiki's folder read past the store (an open, a listing, a stat, a link, a walk, a Glob, an FS, a file served, a template parsed, a ModTime, pagefiles' disk half, a function below that reads), with neither the file nor the function on storageReadsIn (%s).\n"+
				"Ask the store (storage.Pages: Read, Stat, Names, List, Texts, Folders), which keeps \"not there\" apart from \"failed\" and holds the name rules.", where, strings.Join(at, ", "))
		}
	}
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
		return storageIsFS(s, sel.Recv())
	}
	return false
}

// storageReadsThroughFS: the methods of fs.FS and its extensions, which a
// call through any type holding an fs.FS reads the disk by.
var storageReadsThroughFS = []string{"Open", "ReadFile", "ReadDir", "Stat", "Lstat", "ReadLink", "Glob"}

// storageIsFS: a value of typ is an fs.FS (typ or its pointer has Open of
// fs.FS's signature), and not embed.FS.
func storageIsFS(s *source, typ types.Type) bool {
	fsys, _ := s.im.pkgs["io/fs"].Scope().Lookup("FS").Type().Underlying().(*types.Interface)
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
// the ratchet holds; package main's files have no folder. taskfiles reads
// through the store (Store.Storage) and its own writes are held until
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
	"io/ioutil":     {"ReadFile", "ReadDir"},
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

// storageReadNames: the functions the ratchet holds but ModTime, found by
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
		pkg, err := s.im.std.Import(path) // the one the source's own files are checked against, whether or not one imports it today
		if err != nil {
			t.Fatalf("no package %s: the guard would pass whatever the source says: %v", path, err)
		}
		add(pkg, names...)
	}
	add(s.pagefiles, storageReadsPagefiles...)
	add(s.store, "ChangeTime") // a file's facts read for its time, as ModTime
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

// storageReadsIn: where the disk is read above the store, each with why no
// store is to answer it: a file ("file.go") whose reads are all of one
// kind and that handles no page, task or list, or else the function that
// reads ("file.go function"), so that a page read beside it still fails.
var storageReadsIn = map[string]string{
	// Package main's commands, by file: none is a door of the wiki served.
	"format.go": readByFormat, "formatreaders.go": readByFormat, "formatstage.go": readByFormat,
	"formatstill.go": readByFormat, "formatswitch.go": readByFormat, "renamepairs.go": readByFormat,
	"adopt.go": readByAdopt, "adoptreport.go": readByAdopt, "adoptstage.go": readByAdopt, "adoptswitch.go": readByAdopt,
	"transfer.go": zoneTransfer, "transfercut.go": zoneTransfer, "transfermove.go": zoneTransfer, "transferstate.go": zoneTransfer,
	"commands.go":                 "the user, space and config commands: the settings file, the folder taken and refused as the start does",
	"eval.go":                     "the eval command: its questions, floors and query log, and the sample wiki it copies for itself",
	"main.go":                     "the licenses built into the binary",
	"sqlitestore.go sqliteOpener": storeOpened,

	"internal/access/access.go storeOrSpace":             spacesNoStoreLists,
	"internal/access/accessstruct.go commitTasks":        landsThroughStore,
	"internal/access/clone.go":                           "a clone's advertisement and pack: git reads the space's repository, once the judge said Clones",
	"internal/access/closedspaces.go madeTaskSpacesLeft": spacesNoStoreLists,
	"internal/access/grants.go":                          zoneOwnFile,
	"internal/access/guides.go PullTarget":               "the links of a guide's line followed, so that it can't lead out of the wiki; the text is the store's",
	"internal/access/opensequences.go":                   zoneSequences,
	"internal/access/pagepaths.go WikiRoot":              "the wiki's folder, its links followed: a path, no file's text",
	"internal/access/pagepaths.go walkPages":             "the git store's walk of the start (StartWalk), for the marks and temp files a listing leaves out",
	"internal/access/pagepaths.go wikiPages":             "the store's pages opened (Store.OpenPages)",
	"internal/access/place.go strayFolders":              spacesNoStoreLists,
	"internal/access/placefolders.go":                    spacesNoStoreLists,
	"internal/access/spacefile.go":                       zoneOwnFile,
	"internal/access/spacefileread.go":                   zoneOwnFile,
	"internal/access/spacelists.go listNameOwners":       spacesNoStoreLists,
	"internal/access/spacelists.go spaceMoving":          zoneSequences,
	"internal/access/spacelists.go unlistedFiles":        spacesNoStoreLists,
	"internal/access/unsaved.go LoadUnsaved":             zoneOwnFile,
	"internal/access/unsaved.go WriteUnsaved":            zoneOwnFile,

	"internal/content/contentstruct.go NewIn": storeOpened,
	"internal/content/namehistory.go":         zoneOwnFile,

	"internal/mcp/mcp.go Tools.HandleMCP": usageCounted,

	"internal/news/digest.go WriteWake":         zoneOwnFile,
	"internal/news/digest.go loadDigests":       zoneOwnFile,
	"internal/news/digest.go sendDigests":       "the digests told, in .zone, and " + mailSent,
	"internal/news/mentions.go pageMentionMail": mailSent,
	"internal/news/notify.go TellAssigned":      mailSent,
	"internal/news/notify.go taskMail":          mailSent,
	"internal/news/tell.go tellMail":            mailSent,

	"internal/pages/cuttemps.go":                     "an age sweep at start: what a stopped write left, by its age",
	"internal/pages/lastchange.go lastChangeRows":    zoneOwnFile,
	"internal/pages/merge.go CleanLeftDrafts":        zoneOwnFile,
	"internal/pages/merge.go DraftLeft":              zoneOwnFile,
	"internal/pages/merge.go DropDraft":              zoneOwnFile,
	"internal/pages/merge.go LeaveDraft":             zoneOwnFile,
	"internal/pages/moveuploads.go DropStagedCopies": "a sweep at start: the staged copies a stopped move left",
	"internal/pages/moveuploads.go untrackedIn":      "whether a folder has a repository, before git is asked what it holds",
	"internal/pages/pagelog.go movePartOf":           "a move's pairing (.zone/moves, the store's)",
	"internal/pages/pageopsimport.go ImportOp":       importWaiting,
	"internal/pages/pageopsimport.go importBody":     importWaiting,
	"internal/pages/spacedrop.go":                    zoneOwnFile,
	"internal/pages/takennote.go":                    zoneOwnFile,

	"internal/search/retrieval.go LogQuery":                zoneLocal,
	"internal/search/searchindex.go DocSet.Load":           zoneLocal,
	"internal/search/searchindex.go DocSet.build":          zoneLocal,
	"internal/search/searchindex.go IndexCache.startFiles": zoneLocal,
	"internal/search/searchindex.go groupIndexDirs":        zoneLocal,
	"internal/search/searchindex.go throughLink":           zoneLocal,
	"internal/search/semantic.go SemanticForTest":          zoneLocal,
	"internal/search/semantic.go SemanticFromEnv":          zoneLocal,
	"internal/search/spacedrop.go":                         zoneOwnFile,

	"internal/shared/files.go":                       builtIntoZonewiki,
	"internal/shared/manual.go":                      builtIntoZonewiki,
	"internal/shared/placelanding.go CommitThere":    landsThroughStore,
	"internal/shared/placelanding.go landFileWrites": landsThroughStore,
	"internal/shared/unversioned.go UncommittedSeen": "each uncommitted file's time (Store.UncommittedFileOf)",
	"internal/shared/watchdrop.go":                   zoneOwnFile,
	"internal/shared/watchfile.go":                   zoneOwnFile,

	"internal/spaces/forgot.go":                        mailSent,
	"internal/spaces/links.go":                         zoneOwnFile,
	"internal/spaces/naming.go":                        "the format file's word whether the wiki is named, and the settings file under its lock",
	"internal/spaces/settingsedit.go":                  "the settings file: store's, through its lock handle",
	"internal/spaces/signup.go MailSignup":             mailSent,
	"internal/spaces/signup.go NoteRemoved":            "the removed users' names in .zone, under their lock",
	"internal/spaces/signup.go removedUsers":           "the removed users' names in .zone",
	"internal/spaces/spaceadopt.go":                    "adopt's journal, .zone's lists, and a .git in a folder --existing-folder is to take, no store's yet",
	"internal/spaces/spaceask.go":                      mailSent,
	"internal/spaces/spaceclosing.go":                  zoneOwnFile,
	"internal/spaces/spacedrop.go":                     zoneOwnFile,
	"internal/spaces/spaceend.go RestoreSpaceOp":       zoneSequences,
	"internal/spaces/spaceend.go unfinishedRefused":    zoneSequences,
	"internal/spaces/spaceentries.go":                  zoneOwnFile,
	"internal/spaces/spaceerase.go":                    "a space's deletion for good: its intent in .zone/sequences, the settings lock, the store's own steps of it",
	"internal/spaces/spacemove.go FinishSpaceMove":     zoneSequences,
	"internal/spaces/spacemove.go moveIntentsRead":     zoneSequences,
	"internal/spaces/spaceprivate.go":                  zoneOwnFile,
	"internal/taskfiles/fileio.go writeTasksFile":      "a task file's write, whether it is new: until it lands through the store (the storage plan's B6.3b2a)",
	"internal/tasks/spacedrop.go":                      zoneOwnFile,
	"internal/tasks/taskfilesmend.go openSequenceRels": zoneSequences,
	"internal/tasks/taskrecords.go SaveArchiveDocs":    zoneOwnFile,
	"internal/tasks/taskrecords.go archiveDocs":        zoneOwnFile,
	"internal/tasks/taskseen.go":                       zoneOwnFile,
	"internal/tasks/tasksetup.go hasHistory":           "whether a store has its repository (Store.NoRepository)",
	"internal/tasks/tasksetup.go taskDirs":             "which task folders the git store has; not asked where one store keeps the wiki whole (KeptWhole)",
	"internal/tasks/tasksetup.go tasksUnchecked":       zoneOwnFile,

	"internal/web/email.go":                            "the addresses waiting to be confirmed in .zone, and " + mailSent,
	"internal/web/help.go":                             builtIntoZonewiki,
	"internal/web/importsweb.go Server.importApply":    importWaiting,
	"internal/web/importsweb.go Server.importUpload":   importWaiting,
	"internal/web/importsweb.go Server.readImportForm": importWaiting,
	"internal/web/security.go Server.setSessionHash":   usageCounted,
	"internal/web/server.go Listen":                    "the socket's file, whether one is left there",
	"internal/web/server.go Server.checks":             usageCounted,
	"internal/web/server.go Server.countRequests":      usageCounted,
	"internal/web/server.go Server.exitWhenIdle":       usageCounted,
	"internal/web/signout.go":                          zoneOwnFile,
	"internal/web/static.go":                           builtIntoZonewiki,
	"internal/web/usageweb.go":                         usageCounted,
	"internal/web/views.go partials":                   builtIntoZonewiki,
	"internal/web/views.go views":                      builtIntoZonewiki,

	"internal/wiki/gettingstarted.go examplePages": builtIntoZonewiki,
	"internal/wiki/imports.go":                     importWaiting,
	"internal/wiki/startup.go MakeReady":           startOfStore,
	"internal/wiki/startup.go OpenFolder":          startOfStore,
	"internal/wiki/startup.go StartFromSettings":   startOfStore,
	"internal/wiki/startup.go adoptCutOffLine":     "what a stopped adopt left (Store.AdoptSwitchKey)",
	"internal/wiki/startup.go cutOffMove":          "whether a stopped move of the spaces left its journal in .zone",
	"internal/wiki/startup.go finishSequences":     zoneSequences,
	"internal/wiki/startup.go folderError":         startOfStore,
	"internal/wiki/startup.go lockFolder":          startOfStore,
	"internal/wiki/startup.go startKind":           startOfStore,
	"internal/wiki/wiki.go NewWikiIn":              storeOpened,
}

// Why a file is on storageReadsIn, beside zonefiles_guard_test.go's.
const (
	readByFormat       = "zonewiki format, on a stopped wiki: no Store is open"
	readByAdopt        = "zonewiki space adopt: a folder that is no store's yet, its stage and journal in .zone"
	spacesNoStoreLists = "the spaces' folders and lists no store lists, which the stores' \"nothing there\" would call free or show"
	zoneSequences      = "the open changes across spaces (.zone/sequences, the store's)"
	landsThroughStore  = "a landing: the store writes it"
	startOfStore       = "the start: the settings file, the folder taken and locked, its format and kind, all the store's to say"
	storeOpened        = "the store of a folder opened (store.NewIn)"
	usageCounted       = "the use counted in .zone/usage by the store"
	mailSent           = "a mail spooled in .zone/outbox by the store"
	importWaiting      = "an import waiting in .zone/imports: local under every store, and none of the wiki's yet"
	builtIntoZonewiki  = "Zonewiki's own files (static, the manual, templates, examples), not the wiki's data"
)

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
