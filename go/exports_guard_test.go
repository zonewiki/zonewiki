package main

import (
	"go/ast"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// storedInfoWhy: why storedInfo's methods stay exported.
const storedInfoWhy = "fs.FileInfo's methods, which StatUpload's answer and OpenUpload's file's Stat are to the doors"

// contentNotUsedAbove: the exported names of package content
// (go/internal/content) that no file outside it but a test uses, in
// accessExports' form ("Type.Member" for a method or field, else a name
// at the package's top), each with why it is exported all the same.
// Written out, so that a later rename fails the guard (each name must
// still be there) instead of emptying it.
var contentNotUsedAbove = map[string]string{
	"Content.ApplyUndo":      forWikiTests,
	"Content.ChangesSeen":    forWikiTests,
	"Content.PlanUndo":       forWikiTests,
	"Content.TagOwners":      forWikiTests,
	"Content.UndoneTogether": forWikiTests,
	"NewIn":                  forContentsTests,
}

// sharedNotUsedAbove: the exported names of package shared
// (go/internal/shared) that no file outside it but a test uses, in
// contentNotUsedAbove's form, each with why it is exported all the same.
var sharedNotUsedAbove = map[string]string{
	"AskError.Error":        throughAnInterface,
	"BuiltInPublic":         forWikiExternalTests,
	"FileWrites.Sequence":   forTheMovesAcrossStores,
	"filesLanded.Sequence":  forTheMovesAcrossStores,
	"MsgListsMadeInPart":    forTheOtherLayersTests,
	"PublicNear":            forWikiExternalTests,
	"TicketsPerUser":        forOtherTests,
	"Shared.SignedIn":       forWikiTests,
	"Shared.SignedInCopies": forWikiTests,
	"Shared.UploadDir":      forTheOtherLayersTests,
	"Shared.WatchStore.By":  forWikiTests,
	"Watched.MarshalJSON":   throughAnInterface,
	"Watched.UnmarshalJSON": throughAnInterface,
	"storedFile.Stat":       "fs.File's method, which OpenUpload's file is to the doors (serveOpened, read_file)",
	"storedInfo.IsDir":      storedInfoWhy,
	"storedInfo.ModTime":    storedInfoWhy,
	"storedInfo.Mode":       storedInfoWhy,
	"storedInfo.Name":       storedInfoWhy,
	"storedInfo.Size":       storedInfoWhy,
	"storedInfo.Sys":        storedInfoWhy,
}

// TestEverySharedExportIsUsedAbove: TestEveryContentExportIsUsedAbove's
// check of package shared (go/internal/shared): each name it exports is
// used by a file outside it that go build takes (content and above), or is
// on sharedNotUsedAbove with why.
func TestEverySharedExportIsUsedAbove(t *testing.T) {
	s := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.shared, "Shared", "internal/shared", "sharedNotUsedAbove", sharedNotUsedAbove)
}

// pagesNotUsedAbove: the exported names of package pages
// (go/internal/pages) that no file outside it but a test uses, in
// contentNotUsedAbove's form, each with why it is exported all the same.
var pagesNotUsedAbove = map[string]string{
	"BaseBytes":                    forWikiTests,
	"BaseCount":                    forWikiTests,
	"baseList.Texts":               forWikiTests,
	"DeletedPage":                  forTheTemplates,
	"DeletedPage.Date":             forTheTemplates,
	"DeletedPage.Sha":              forTheTemplates,
	"DeletedPage.Slug":             forTheTemplates,
	"DeletedPage.Title":            forTheTemplates,
	"DeletedPageShown.DeletedPage": forTheTemplates,
	"DeletedPageShown.NoRestore":   forTheTemplates,
	"EditorSave.Path":              forContentsOwnPagesTests,
	"EditingUser":                  sentAsJSON,
	"EditingUser.Name":             sentAsJSON,
	"EditingUser.Section":          sentAsJSON,
	"EditingUser.Line":             sentAsJSON,
	"ImportInto":                   forWikiExternalTests,
	"ImportInto.Up":                forOtherTests,
	"ImportLine":                   forWikiTests,
	"LinksLeft.Error":              throughAnInterface,
	"LinksLeft.Unwrap":             throughAnInterface,
	"MsgUndoMovedPage":             forContentsOwnPagesTests,
	"MsgUndoPageUncommitted":       forContentsOwnPagesTests,
	"MsgUndoTooOld":                forContentsOwnPagesTests,
	"PageListed":                   "the rows Content.ListedFacts hands the doors, which they range over without naming the type",
	"Pages.CheckTarget":            forContentsOwnPagesTests,
	"Pages.CommitOthersDraft":      forWikiTests,
	"Pages.CommitOthersDrafts":     forOtherTests,
	"Pages.GivenBases":             forWikiTests,
	"Pages.KeepPending":            forWikiTests,
	"Pages.LastCommits.Wiki":       forOtherTests,
	"Pages.ListDeletedPages":       forOtherTests,
	"Pages.MetaCache":              forWikiTests,
	"Pages.MetaMu":                 forContentsOwnPagesTests,
	"Pages.MovePage":               forContentsOwnPagesTests,
	"Pages.MoveWithLinks":          forWikiTests,
	"Pages.NoshareCache":           forWikiTests,
	"Pages.NotYoursFolder":         forOtherTests,
	"Pages.PageLogSeen":            forWikiTests,
	"Pages.PageMetaOf":             forContentsOwnPagesTests,
	"Pages.PlanUploads":            forWikiTests,
	"Pages.RebaseLinks":            forOtherTests,
	"Pages.RewritePageLinks":       forOtherTests,
	"Pages.TaskReaders":            forWikiTests,
	"Pages.UndoFileRefusal":        forWikiTests,
	"Pages.WrittenBases":           forWikiTests,
	"SpacesLinksMessage":           forWikiTests,
	"StagingPrefix":                forWikiTests,
	"TakenText":                    forWikiTests,
	"takenNote.At":                 keptInAFile,
	"takenSave.End":                keptInAFile,
	"takenSave.From":               keptInAFile,
	"takenSave.Hash":               keptInAFile,
	"takenSave.Section":            keptInAFile,
	"takenSave.Start":              keptInAFile,
	"Uncommitted":                  forContentsOwnPagesTests,
	"Uncommitted.Has":              forContentsOwnPagesTests,
	"UndoBatch":                    forContentsOwnPagesTests,
	"undoBodyWriter.Write":         throughAnInterface,
	"undoStep.Upload":              forContentsOwnPagesTests,
	"uploadCopy.Rel":               forWikiTests,
	"uploadCopy.Src":               forWikiTests,
	"uploadCopy.There":             forWikiTests,
	"UploadPlan":                   forWikiTests,
	"UploadPlan.Copies":            forWikiTests,
	"UploadRef":                    forTheFormatStep,
	"UploadRef.Addr":               forTheFormatStep,
	"UploadRef.File":               forWikiTests,
	"UploadRef.Folder":             forWikiTests,
	"UploadRef.Keep":               forTheFormatStep,
	"UploadRef.Site":               forTheFormatStep,
	"UploadRefs":                   forWikiTests,
	"ErrUploadLinksOverlap":        forTheFormatStep,
	"RelUploadRef":                 forTheFormatStep,
	"RelUploadRef.Link":            "the format step leaves relative upload links as written and reads Link to check each names the same file under SpaceStores (design-6c, section 3)",
	"UploadRef.HTML":               forTheFormatStep,
	"UploadRef.Srcset":             forTheFormatStep,
	"AttrHref":                     forTheFormatStep,
	"WalkLinks":                    forTheFormatStep,
	"WalkFormatLinks":              forTheFormatStep,
	"PageHref":                     "which markdown links may name a page, as MdLinkMisses checks them: the format step (design-6c, 6c2a) rewrites those alone",
	"WalkUploads":                  forTheFormatStep,
}

// TestEveryPagesExportIsUsedAbove: TestEveryContentExportIsUsedAbove's
// check of package pages (go/internal/pages): each name it exports is used
// by a file outside it that go build takes (content and above), or is on
// pagesNotUsedAbove with why.
func TestEveryPagesExportIsUsedAbove(t *testing.T) {
	s := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.pages, "Pages", "internal/pages", "pagesNotUsedAbove", pagesNotUsedAbove)
}

// tasksNotUsedAbove: the exported names of package tasks
// (go/internal/tasks) that no file outside it but a test uses, in
// contentNotUsedAbove's form, each with why it is exported all the same.
var tasksNotUsedAbove = map[string]string{
	"APITask.MarshalJSON":        throughAnInterface,
	"Comment":                    forWikiExternalTests,
	"HistoryEntry":               forWikiExternalTests,
	"Imported":                   "ImportTasksOp's answer, whose fields the web reads without naming its type",
	"LastActivity":               forWikiExternalTests,
	"listRenamePage.Text":        forOtherTests,
	"listRenamePlan.Done":        forOtherTests,
	"listRenamePlan.Pages":       forOtherTests,
	"listRenamePlan.Tasks":       forOtherTests,
	"listRenameTasks.Tasks":      forOtherTests,
	"Look.Before":                keptInAFile,
	"MsgListGeneralMoveNotOwner": forWikiTests,
	"MsgListGeneralNotOwner":     forWikiTests,
	"MsgListPlaceTaken":          forWikiTests,
	"MsgTaskAssigneeNotInGroup":  forWikiTests,
	"MsgTaskAssigneeReads":       forWikiTests,
	"Recurrence":                 forMCPsTests,
	"savedTaskDoc.Edited":        keptInAFile,
	"savedTaskDoc.Sum":           keptInAFile,
	"savedTaskDoc.Task":          keptInAFile,
	"savedTaskDocs.Docs":         keptInAFile,
	"savedTaskDocs.Path":         keptInAFile,
	"savedTaskDocs.Stamp":        keptInAFile,
	"savedTaskDocs.Sum":          keptInAFile,
	"savedTaskDocs.Version":      keptInAFile,
	"taskKind.ForReaders":        throughKinds,
	"taskKind.Inline":            throughKinds,
	"taskKind.Name":              throughKinds,
	"taskKind.Pattern":           throughKinds,
	"taskKind.Refs":              throughKinds,
	"taskKind.Rewrite":           throughKinds,
	"taskKind.Words":             throughKinds,
	"TaskMarkDelay":              forWikiExternalTests,
	"TaskRecord.Path":            forOtherTests,
	"Tasks.ApplyAssignee":        forWikiTests,
	"Tasks.ApplyListDelete":      forWikiTests,
	"Tasks.ApplyListRename":      forOtherTests,
	"Tasks.ArchiveDocsPath":      forWikiTests,
	"Tasks.Brought":              forWikiTests,
	"Tasks.Brought.By":           forWikiTests,
	"Tasks.CountsKept":           forWikiTests,
	"Tasks.CountsKept.Of":        forWikiTests,
	"Tasks.EnsureGeneralLocked":  forOtherTests,
	"Tasks.GeneralNameRefused":   forWikiTests,
	"Tasks.Hooks":                forWikiTests,
	"Tasks.ListDeleteAsked":      forOtherTests,
	"Tasks.ListRenameAsked":      forOtherTests,
	"Tasks.MarkSeen":             forOtherTests,
	"Tasks.MayDeleteTask":        forWikiTests,
	"Tasks.MineOwner":            forOtherTests,
	"Tasks.MoveStatus":           forOtherTests,
	"Tasks.NewsFor":              forOtherTests,
	"Tasks.ParseDay":             forContentsOwnTasksTests,
	"Tasks.PinnedLists":          forOtherTests,
	"Tasks.PlanListDelete":       forWikiTests,
	"Tasks.PlanListRename":       forOtherTests,
	"Tasks.SaveArchiveDocs":      forOtherTests,
	"Tasks.SeenDir":              forContentsOwnTasksTests,
	"Tasks.TasksEveryReaderSees": forOtherTests,
	"Tasks.TaskFolderElsewhere":  forOtherTests,
	"Tasks.TaskRecs":             forOtherTests,
	"Tasks.TaskRecs.All":         forOtherTests,
	"Tasks.TaskRecs.Done":        forOtherTests,
	"Tasks.TaskRecs.Files":       forOtherTests,
	"Tasks.TaskRecs.Mu":          forOtherTests,
	"Tasks.TasksChecked":         forOtherTests,
	"Tasks.TasksCheckedPath":     forOtherTests,
	"tasksKind.ForReaders":       throughKinds,
	"tasksKind.Inline":           throughKinds,
	"tasksKind.Name":             throughKinds,
	"tasksKind.Pattern":          throughKinds,
	"tasksKind.Refs":             throughKinds,
	"tasksKind.Rewrite":          throughKinds,
	"tasksKind.Words":            throughKinds,

	"Tasks.PlanZonewikisListRename": "Zonewiki's own rename of a list, for the start's step (go/internal/wiki) that renames a list named all or mine",
}

// TestEveryTasksExportIsUsedAbove: TestEveryContentExportIsUsedAbove's
// check of package tasks (go/internal/tasks): each name it exports is used
// by a file outside it that go build takes (content and above), or is on
// tasksNotUsedAbove with why.
func TestEveryTasksExportIsUsedAbove(t *testing.T) {
	s := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.tasks, "Tasks", "internal/tasks", "tasksNotUsedAbove", tasksNotUsedAbove)
}

// Why an export of contentNotUsedAbove stays one.
const (
	forWikiTests             = "the wiki's tests use it (exported for them in 5.3-S2): they test it beside what is above content, and stay in package wiki"
	forWikiExternalTests     = "the wiki's external tests (package wiki_test) name it as content.X"
	throughAnInterface       = "called through an interface (encoding/json's Marshaler, error, errors.Unwrap), never by its name"
	keptInAFile              = "a field encoding/gob or encoding/json keeps in a file, which takes exported fields alone"
	forTheTemplates          = "the web's templates read it by its name (DeletedPageShown, which the web names as pages.DeletedPageShown)"
	forContentsTests         = "content's own tests make theirs with it (testContent), as the wiki's make theirs with NewWikiIn"
	forTheOtherLayersTests   = "the tests of tasks or pages use it (a message a test asserts, a folder a test breaks), which can't reach shared's unexported names"
	forContentsOwnTasksTests = "content's tests use it, which reach pages and tasks together or content's own code, and so stay in content"
	forContentsOwnPagesTests = "content's tests use it, which reach pages and tasks together or content's own code, and so stay in content"
	forOtherTests            = "a test outside content uses it (the wiki's, mcp's, news', spaces'…), by its name or promoted through a layer that embeds it"
	acrossTheLayers          = "used across content's layers (shared, pages, tasks, content), exported in place (X1) for the packages shared, pages and tasks, which V1–V3 move it into"
	forMCPsTests             = "the tools' tests name it as tasks.X (a task's repetition), as the wiki forwarded it as wiki.X before it held its Tasks as a field"
	sentAsJSON               = "a value the web hands encoding/json as an answer (the editor's poll's editing: Pages.EditingAt), which writes exported fields alone; the web never names it"
	forTheFormatStep         = "a text walk (WalkLinks, WalkUploads), what it hands its funcs, or how they escape a raw-HTML link (AttrHref), which the format step (design-6c, 6c2a) calls with place.Convert's sides"
	forTheMovesAcrossStores  = "a landing across stores (store.LandSequence) asked and answered: the operations that move across stores opt in with it (design-4 step 4, piece 4e1), none yet"
	throughKinds             = "a method of a kind of embed (taskkinds.go), which the registry calls through the interface embeds.Kind, never by its name"
)

// TestEveryContentExportIsUsedAbove: each exported name package content
// declares (at its top, a method of one of its types, a field of one,
// of a struct written out inside one too) is used by a file outside
// go/internal/content that go build takes (the wiki, web, mcp, main and
// the packages below), or is on contentNotUsedAbove with why; and each name
// there is still declared and still unused above. A use is matched by the
// object it names (search's sr.CreateTask, promoted through its
// Content's Tasks, counts),
// so an export kept only for content's own files or its tests fails until
// it is unexported or listed. What it doesn't see: a method called
// through an interface (String, Error), which is listed.
func TestEveryContentExportIsUsedAbove(t *testing.T) {
	s := readTypedSource(t)
	checkExportsUsedAbove(t, s, s.content, "Content", "internal/content", "contentNotUsedAbove", contentNotUsedAbove)
}

// checkExportsUsedAbove: TestEveryContentExportIsUsedAbove's check, of
// package pkg (folder in go/, declaring the type main) against its list
// notUsed (named listName).
func checkExportsUsedAbove(t *testing.T, s *source, pkg *types.Package, main, folder, listName string, notUsed map[string]string) {
	t.Helper()
	if pkg == nil || pkg.Scope().Lookup(main) == nil {
		t.Fatalf("package %s or its type %s wasn't read: the guard would pass whatever the source says", folder, main)
	}
	exported := contentExportObjects(pkg)
	if len(exported) == 0 {
		t.Fatalf("package %s exports nothing the guard found: it would pass whatever the source says", folder)
	}
	used, uses := map[string]bool{}, 0
	for id, obj := range s.info.Uses {
		switch o := obj.(type) {
		case *types.Func:
			obj = o.Origin()
		case *types.Var:
			obj = o.Origin()
		}
		name, ok := exported[obj]
		if !ok {
			continue
		}
		if path := filepath.ToSlash(s.fset.Position(id.Pos()).Filename); !strings.HasPrefix(path, folder+"/") {
			used[name], uses = true, uses+1
		}
	}
	if uses == 0 {
		t.Fatalf("no name of package %s was found used outside it: the guard would pass whatever the source says", folder)
	}
	declared := map[string]bool{}
	for _, name := range exported {
		declared[name] = true
	}
	var unused []string
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if !used[name] && notUsed[name] == "" {
			unused = append(unused, name)
			t.Errorf("package %s exports %s, which no file outside it uses: unexport it, or put it on %s "+
				"with why it stays exported.", folder, name, listName)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Logf("unused: %q", unused)
	}
	for _, name := range slices.Sorted(maps.Keys(notUsed)) {
		switch {
		case !declared[name]:
			t.Errorf("%s lists %s, which package %s doesn't declare (exported): take it out, or name what it is now.", listName, name, folder)
		case used[name]:
			t.Errorf("%s lists %s, which a file outside package %s uses: take it out.", listName, name, folder)
		}
	}
}

// contentExportObjects: each exported name package content declares, to
// its name in contentNotUsedAbove's form: those at its top, the methods its
// named types declare, and their exported fields, a struct's written out
// inside one (Content.Brought's By) as of the named type that holds it.
// What content's types embed of another package (the store's, access's) is
// that package's, and left out.
func contentExportObjects(content *types.Package) map[types.Object]string {
	out := map[types.Object]string{}
	for _, name := range content.Scope().Names() {
		obj := content.Scope().Lookup(name)
		if obj.Exported() {
			out[obj] = name
		}
		named, ok := obj.(*types.TypeName)
		if !ok || named.IsAlias() {
			continue
		}
		if n, ok := named.Type().(*types.Named); ok {
			for m := range n.Methods() {
				if m.Exported() {
					out[m] = name + "." + m.Name()
				}
			}
		}
		contentFields(named.Type().Underlying(), name, out)
	}
	return out
}

// contentFields: the exported fields of typ's struct (none if it is no
// struct) as "owner.Field", and those of a struct written out as one's type
// (a pointer to one too) as "owner.Field.Inner". A type of another package
// embedded (sync.Mutex) is that package's name, and left out.
func contentFields(typ types.Type, owner string, out map[types.Object]string) {
	if p, ok := typ.(*types.Pointer); ok {
		typ = p.Elem()
	}
	st, ok := typ.(*types.Struct)
	if !ok {
		return
	}
	for f := range st.Fields() {
		if f.Embedded() && f.Pkg() != nil {
			if n, ok := types.Unalias(f.Type()).(*types.Named); ok && n.Obj().Pkg() != f.Pkg() {
				continue
			}
			if p, ok := f.Type().(*types.Pointer); ok {
				if n, ok := types.Unalias(p.Elem()).(*types.Named); ok && n.Obj().Pkg() != f.Pkg() {
					continue
				}
			}
		}
		if ast.IsExported(f.Name()) {
			out[f] = owner + "." + f.Name()
		}
		contentFields(f.Type(), owner+"."+f.Name(), out)
	}
}
