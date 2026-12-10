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

// contentNotUsedAbove: the exported names of package content
// (go/internal/content) that no file outside it but a test uses, in
// accessExports' form ("Type.Member" for a method or field, else a name
// at the package's top), each with why it is exported all the same.
// Written out, so that a later rename fails the guard (each name must
// still be there) instead of emptying it.
var contentNotUsedAbove = map[string]string{
	"BaseBytes": forWikiTests, "BaseCount": forWikiTests, "baseList.Texts": forWikiTests,
	"Content.ApplyAssignee": forWikiTests, "Content.ApplyListDelete": forWikiTests, "Content.ApplyUndo": forWikiTests,
	"Content.Brought": forWikiTests, "Content.Brought.By": forWikiTests, "Content.ChangesSeen": forWikiTests,
	"Content.CommitOthersDraft": forWikiTests, "Content.CountsKept": forWikiTests,
	"Content.CountsKept.Of": forWikiTests, "Content.GeneralNameRefused": forWikiTests,
	"Content.GivenBases": forWikiTests, "Content.Hooks": forWikiTests, "Content.KeepPending": forWikiTests,
	"Content.MayDeleteTask": forWikiTests, "Content.MetaCache": forWikiTests, "Content.MoveWithLinks": forWikiTests,
	"Content.NoshareCache": forWikiTests, "Content.PageLogSeen": forWikiTests, "Content.PastNoshare": forWikiTests,
	"Content.PlanListDelete": forWikiTests, "Content.PlanUndo": forWikiTests, "Content.PlanUploads": forWikiTests,
	"Content.SignedIn": forWikiTests, "Content.SignedInCopies": forWikiTests,
	"Content.TagOwners": forWikiTests, "Content.UndoAsked": forWikiTests, "Content.UndoFileRefusal": forWikiTests,
	"Content.UndoneTogether": forWikiTests, "Content.UploadMu": forWikiTests, "Content.WatchStore": forWikiTests,
	"Content.WatchStore.By": forWikiTests, "Content.WrittenBases": forWikiTests, "ErrNoMerge": forWikiTests,
	"ImportLine": forWikiTests, "MsgListGeneralMoveNotOwner": forWikiTests, "MsgListGeneralNotOwner": forWikiTests,
	"MsgListPlaceTaken": forWikiTests, "MsgTaskAssigneeNotInGroup": forWikiTests, "MsgTaskAssigneeReads": forWikiTests,
	"MsgUndoMovedAtUpgrade": forWikiTests, "ShareUploads": forWikiTests, "StagingPrefix": forWikiTests,
	"TakenText": forWikiTests, "UploadPlan": forWikiTests, "UploadPlan.Copies": forWikiTests,
	"UploadRefs": forWikiTests, "stagedCopies.Place": forWikiTests, "undoAsk.Commits": forWikiTests,
	"undoAsk.Files": forWikiTests, "undoAsk.How": forWikiTests, "undoAsk.Tasks": forWikiTests,
	"undoPlan.Done": forWikiTests, "undoPlan.Grows": forWikiTests, "undoPlan.Message": forWikiTests,
	"undoPlan.Steps": forWikiTests, "undoPlan.Tasks": forWikiTests, "undoStep.Path": forWikiTests,
	"undoStep.Slug": forWikiTests, "undoStep.Text": forWikiTests, "uploadCopy.Rel": forWikiTests,
	"uploadCopy.Src": forWikiTests, "uploadCopy.There": forWikiTests, "uploadRef.File": forWikiTests,
	"uploadRef.Folder":        forWikiTests,
	"Content.ArchiveDocsPath": forWikiTests, "Content.RenamePageRefs": forWikiTests, "Content.TaskReaders": forWikiTests,
	"SpacesLinksMessage": forWikiTests, "Content.RebaseLinks": forOtherTests,
	"BuiltInPublic": forWikiExternalTests, "Comment": forWikiExternalTests, "HistoryEntry": forWikiExternalTests,
	"ImportInto": forWikiExternalTests, "LastActivity": forWikiExternalTests, "PublicNear": forWikiExternalTests,
	"TaskMarkDelay":       forWikiExternalTests,
	"APITask.MarshalJSON": throughAnInterface, "AskError.Error": throughAnInterface,
	"LinksLeft.Error": throughAnInterface, "LinksLeft.Unwrap": throughAnInterface,
	"Watched.MarshalJSON": throughAnInterface, "Watched.UnmarshalJSON": throughAnInterface,
	"Look.Before": keptInAFile, "savedTaskDoc.Edited": keptInAFile, "savedTaskDoc.Sum": keptInAFile,
	"savedTaskDoc.Task": keptInAFile, "savedTaskDocs.Docs": keptInAFile, "savedTaskDocs.Path": keptInAFile,
	"savedTaskDocs.Stamp": keptInAFile, "savedTaskDocs.Sum": keptInAFile, "savedTaskDocs.Version": keptInAFile,
	"DeletedPage": forTheTemplates, "DeletedPage.Date": forTheTemplates, "DeletedPage.Sha": forTheTemplates,
	"DeletedPage.Slug": forTheTemplates, "DeletedPage.Title": forTheTemplates,
	"DeletedPageShown.DeletedPage": forTheTemplates, "DeletedPageShown.NoRestore": forTheTemplates,
	"DeletedPageShown.Past": forTheTemplates,
	"NewIn":                 forContentsTests, "Content.ApplyListRename": forOtherTests,
	"Content.CommitOthersDrafts": forOtherTests,
	"Content.LastCommits.Wiki":   forOtherTests, "Content.ListDeleteAsked": forOtherTests,
	"Content.ListDeletedPages": forOtherTests, "Content.ListRenameAsked": forOtherTests,
	"Content.MarkSeen": forOtherTests, "Content.MoveStatus": forOtherTests, "Content.NewsFor": forOtherTests,
	"Content.NotYoursFolder": forOtherTests, "Content.PinnedLists": forOtherTests,
	"Content.PlanListRename":   forOtherTests,
	"Content.RewritePageLinks": forOtherTests, "Content.SaveArchiveDocs": forOtherTests,
	"Content.TaskRecs": forOtherTests, "Content.TaskRecs.All": forOtherTests,
	"Content.TaskRecs.Done": forOtherTests, "Content.TaskRecs.Files": forOtherTests,
	"Content.TaskRecs.Mu": forOtherTests, "Content.TasksChecked": forOtherTests,
	"Content.TasksCheckedPath": forOtherTests,
	"Content.UploadOf":         forOtherTests, "ImportInto.Up": forOtherTests, "TaskRecord.Path": forOtherTests, "listRenamePage.Text": forOtherTests,
	"listRenamePlan.Done": forOtherTests, "listRenamePlan.Pages": forOtherTests,
	"listRenamePlan.Tasks": forOtherTests, "listRenameTasks.Tasks": forOtherTests,
}

// Why an export of contentNotUsedAbove stays one.
const (
	forWikiTests         = "the wiki's tests use it (exported for them in 5.3-S2): they test it beside what is above content, and stay in package wiki"
	forWikiExternalTests = "the wiki's external tests (package wiki_test) name it as content.X"
	throughAnInterface   = "called through an interface (encoding/json's Marshaler, error, errors.Unwrap), never by its name"
	keptInAFile          = "a field encoding/gob or encoding/json keeps in a file, which takes exported fields alone"
	forTheTemplates      = "the web's templates read it by its name (DeletedPageShown, which the wiki forwards)"
	forContentsTests     = "content's own tests make theirs with it (testContent), as the wiki's make theirs with NewWikiIn"
	forOtherTests        = "a test outside content uses it (the wiki's, mcp's), by its name or promoted through Wiki"
)

// TestEveryContentExportIsUsedAbove: each exported name package content
// declares (at its top, a method of one of its types, a field of one,
// of a struct written out inside one too) is used by a file outside
// go/internal/content that go build takes (the wiki, web, mcp, main and
// the packages below), or is on contentNotUsedAbove with why; and each name
// there is still declared and still unused above. A use is matched by the
// object it names (wk.CreateTask, promoted from Wiki's *Content, counts),
// so an export kept only for content's own files or its tests fails until
// it is unexported or listed. What it doesn't see: a method called
// through an interface (String, Error), which is listed.
func TestEveryContentExportIsUsedAbove(t *testing.T) {
	s, _ := readTypedSource(t)
	content := s.content
	if content == nil || content.Scope().Lookup("Content") == nil {
		t.Fatal("package content or its type Content wasn't read: the guard would pass whatever the source says")
	}
	exported := contentExportObjects(content)
	if len(exported) == 0 {
		t.Fatal("package content exports nothing the guard found: it would pass whatever the source says")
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
		if path := filepath.ToSlash(s.fset.Position(id.Pos()).Filename); !strings.HasPrefix(path, "internal/content/") {
			used[name], uses = true, uses+1
		}
	}
	if uses == 0 {
		t.Fatal("no name of package content was found used outside it: the guard would pass whatever the source says")
	}
	declared := map[string]bool{}
	for _, name := range exported {
		declared[name] = true
	}
	var unused []string
	for _, name := range slices.Sorted(maps.Keys(declared)) {
		if !used[name] && contentNotUsedAbove[name] == "" {
			unused = append(unused, name)
			t.Errorf("package content exports %s, which no file outside it uses: unexport it, or put it on contentNotUsedAbove "+
				"(contentexports_guard_test.go) with why it stays exported.", name)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Logf("unused: %q", unused)
	}
	for _, name := range slices.Sorted(maps.Keys(contentNotUsedAbove)) {
		switch {
		case !declared[name]:
			t.Errorf("contentNotUsedAbove lists %s, which package content doesn't declare (exported): take it out, or name what it is now.", name)
		case used[name]:
			t.Errorf("contentNotUsedAbove lists %s, which a file outside package content uses: take it out.", name)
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
