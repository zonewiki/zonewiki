package main

import (
	"fmt"
	"go/ast"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/tasksyntax"
)

// The layers inside go/internal/content, as wikilayers_guard_test.go's are
// inside the wiki: pages and tasks side by side on what both share, and
// above them what works on both. Each file of the package is in one
// (contentLayerOf), and a declaration should use only what is declared in
// its own layer or in shared; both may use all. Today pages and tasks use
// each other, and those uses are listed (contentAcross): the list only gets
// shorter, so that the package can be taken apart into a package of pages
// and one of tasks, and the tangle doesn't grow meanwhile.

// contentLayers: the layers of go/internal/content, and what each may use
// besides itself (contentMayUse).
//
//   - shared: the type Content and its fields (contentstruct.go), the
//     texts more than one area says, Zonewiki's own files and docs, the
//     uploads (a page's and a task's) and the watch file (pages watched,
//     lists followed, the tasks' news), the wiki's newest versions (the
//     undo's and the task undo's, latestversions.go).
//   - pages: pages, notes, folders, links, moves, merges, deleted pages,
//     who changed a page last, a version's text (versions.go), grep.
//   - tasks: tasks, lists, their syntax in page text, records, what a user
//     has seen, a start's pass over the task files.
//   - both: what works on pages and tasks alike: Changes and a page's
//     versions, a move's question, the drafts committed at the exit.
var contentLayers = []string{"shared", "pages", "tasks", "both"}

// contentMayUse: whether a declaration of layer from may use one of layer to.
func contentMayUse(from, to string) bool {
	return from == to || to == "shared" || from == "both"
}

// contentLayerOf: every file of go/internal/content but its tests, with its
// layer.
var contentLayerOf = map[string]string{
	// shared
	"contentstruct.go":  "shared",
	"files.go":          "shared",
	"latestversions.go": "shared",
	"manual.go":         "shared",
	"pagereads.go":      "shared",
	"messages.go":       "shared",
	"uploads.go":        "shared",
	"unversioned.go":    "shared",
	"uploadstore.go":    "pages",
	"uploadtickets.go":  "shared",
	"watchfile.go":      "shared",
	// pages
	"deletedpages.go":   "pages",
	"folders.go":        "pages",
	"grep.go":           "pages",
	"lastchange.go":     "pages",
	"merge.go":          "pages",
	"messages_notes.go": "pages",
	"messages_pages.go": "pages",
	"moveuploads.go":    "pages",
	"movelanding.go":    "both", // a move's landing holds its pages and its task files (TaskFiles.PlanLocked)
	"appendlanding.go":  "both", // a note's append lands as a move does (movelanding.go)
	"cuttemps.go":       "pages",
	"pagemoves.go":      "pages",
	"pageops.go":        "pages",
	"pageopsedit.go":    "pages",
	"versions.go":       "pages",
	"pageopsimport.go":  "pages",
	"pageopsrename.go":  "pages",
	"pageopsundo.go":    "pages",
	"pages.go":          "pages",
	"pageslisted.go":    "pages",
	"quicknotes.go":     "pages",
	"repointlinks.go":   "pages",
	// tasks
	"listfollow.go":     "tasks",
	"listrename.go":     "tasks",
	"messages_lists.go": "tasks",
	"messages_tasks.go": "tasks",
	"taskaddress.go":    "tasks",
	"taskalias.go":      "tasks",
	"taskby.go":         "tasks",
	"taskfilesmend.go":  "tasks",
	"tasklists.go":      "tasks",
	"tasklogic.go":      "tasks",
	"taskrecords.go":    "tasks",
	"tasks.go":          "tasks",
	"taskseen.go":       "tasks",
	"tasksetup.go":      "tasks",
	"tasksyntax.go":     "tasks",
	// both
	"changes.go":       "both",
	"commitdrafts.go":  "both",
	"pagelog.go":       "both",
	"changeslog.go":    "both",
	"movequestions.go": "both",
	"namehistory.go":   "both",
}

// contentAcross: today's uses across, each "from -> to: name": a
// declaration in a file of layer from uses name, declared in a file of
// layer to, which contentMayUse doesn't allow. A method is named with its
// type (Req.OpenTasks), a method of Content as a function (declared says
// why), a field as its struct. The list only gets shorter.
var contentAcross = []string{
	"pages -> both: GitLog",              // merge.go OtherAuthor
	"pages -> both: PageLog",             // pageopsedit.go RestorePageOp
	"pages -> both: checkReaders",        // pageopsrename.go checkTarget, pageopsrename.go CheckFolderPages
	"pages -> tasks: Content.CountsKept", // pages.go Req.KeptCounts
	"pages -> tasks: InboxOwner",         // pages.go Req.HasInbox
	"pages -> tasks: ListOnPage",         // pages.go Req.ListPages
	"pages -> tasks: ListsHome",          // pages.go listsKept
	"pages -> tasks: PinnedLists",        // pages.go Req.PinnedLists
	"pages -> tasks: RecentUpdates",      // pages.go Req.RecentClosed
	"pages -> both: MoveWithLinks",       // pagemoves.go movePage, MoveFolder: the move's one landing of pages and tasks (B6.1d1)
	"pages -> tasks: ResolveTaskRefs",    // pages.go PageTaskRefs
	"pages -> tasks: TaskLists",          // pages.go Req.TaskLists, pages.go Req.PinnedLists
	"pages -> tasks: Today",              // pages.go Req.KeptCounts
	"pages -> tasks: hasUpdates",         // pages.go Req.HasUpdates
	"pages -> tasks: seenVersion",        // pages.go Req.KeptCounts
	"pages -> tasks: taskUndoLocked",     // pageopsundo.go CheckUndo, pageopsundo.go ApplyUndo
	"pages -> tasks: taskUndoPlan",       // pageopsundo.go PlanUndo
	"pages -> tasks: unlistedTaskFiles",  // pageopsrename.go readTagFiles, pageopsrename.go RenameTagOp
	"shared -> pages: DeletedPage",       // contentstruct.go Content
	"shared -> pages: baseList",          // contentstruct.go Content, contentstruct.go New
	"shared -> tasks: Hooks",             // contentstruct.go Content, contentstruct.go New, contentstruct.go NewIn
	"shared -> tasks: Look",              // contentstruct.go Content
	"shared -> tasks: SignedIn",          // watchfile.go watcherMoveTo
	"shared -> tasks: TaskRecord",        // contentstruct.go Content
	"shared -> tasks: catchUpTasks",      // contentstruct.go New
	"shared -> tasks: listFollowIndex",   // contentstruct.go Content
	"shared -> tasks: taskDocFile",       // contentstruct.go Content
	"tasks -> both: ConfirmValue",        // tasklists.go AskError.Confirm
	"tasks -> both: leavesAsked",         // tasklists.go listDeleteTarget, tasklists.go listShareAsked, tasklists.go listPlaceAsked
	"tasks -> both: listMoveQuestion",    // tasklists.go listShareAsked, tasklists.go listPlaceAsked
	"tasks -> both: listTasksQuestion",   // tasklists.go listDeleteTarget
	"tasks -> both: landApart",           // tasklists.go CreateListOp, tasklists.go ApplyListDelete, listrename.go ApplyListRename: Zonewiki's landing of each other place (B6.1d2b1)
	"tasks -> both: landListPlace",       // listrename.go ApplyListRename: the list's own landing, pages and tasks (B6.1d2b1)
	"tasks -> both: pinsApart",           // tasklists.go CreateListOp, tasklists.go ApplyListDelete
	"tasks -> both: renameApart",         // listrename.go ApplyListRename
	"tasks -> both: questionDigest",      // tasklists.go AskError.Digest
	"tasks -> both: taskMoveAsked",       // tasks.go applyList
	"tasks -> pages: FileWrites",         // listrename.go writeListRefs
	"tasks -> pages: KeepPendingPages",   // listrename.go writeListRefs
	"tasks -> pages: WriteFiles",         // listrename.go writeListRefs
	"tasks -> pages: commitApart",        // tasklists.go MoveListTo, tasklists.go moveStopped (the move's, B6.1d2b2)
	"tasks -> pages: followsInto",        // listrename.go newListPlan
	"tasks -> pages: placeFiles",         // tasklists.go listFilesApart, tasklists.go moveStopped
	"tasks -> pages: repointedApart",     // tasklists.go listFilesApart
}

// TestTheContentsLayersStayApart: every file of go/internal/content is in
// contentLayerOf, and what its declarations use of the package is declared
// in a layer contentMayUse allows, or listed in contentAcross; no more and
// no fewer than listed.
func TestTheContentsLayersStayApart(t *testing.T) {
	s, _ := readTypedSource(t)
	contentLayersCoverTheFiles(t, s)
	fields := contentLayerFields(t, s)
	found := map[string][]string{} // "from -> to: name": the declarations that use it, "file.go name"
	for path, f := range s.files {
		file, ok := contentLayerKey(path)
		if !ok {
			continue
		}
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && len(g.Specs) > 0 {
				if _, isImport := g.Specs[0].(*ast.ImportSpec); isImport {
					continue
				}
			}
			for _, decl := range declared(d) {
				ast.Inspect(decl.node, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					name, layer := contentObjectLayer(s, fields, s.info.Uses[id])
					if file == "contentstruct.go" && strings.HasPrefix(name, "Content.") {
						return true // Content declared and made (New): each field's own, whatever its layer
					}
					if from := contentLayerOf[file]; name != "" && !contentMayUse(from, layer) {
						key := from + " -> " + layer + ": " + name
						if where := file + " " + decl.name; !slices.Contains(found[key], where) {
							found[key] = append(found[key], where)
						}
					}
					return true
				})
			}
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(key string) string { return fmt.Sprintf("%q, // %s", key, strings.Join(found[key], ", ")) }))
	}
	today := map[string]bool{}
	for _, key := range contentAcross {
		if today[key] {
			t.Errorf("%s is listed twice in contentAcross", key)
		}
		today[key] = true
	}
	for _, key := range tasksyntax.SortedKeys(found) {
		if !today[key] {
			slices.Sort(found[key])
			t.Errorf("%s: used by %s, a use across content's layers, and not among today's.\n"+
				"Pages and tasks use only their own layer and shared; both uses all (contentLayers). "+
				"Cut the use rather than list it: move what is used into shared, or what uses it into both, "+
				"or hand it in (a parameter, a hook). contentAcross only gets shorter.",
				key, strings.Join(found[key], ", "))
		}
	}
	for _, key := range contentAcross {
		if found[key] == nil {
			t.Errorf("%s: listed in contentAcross, and no declaration uses it any more. The list only gets shorter: take the entry out.", key)
		}
	}
}

// contentLayersCoverTheFiles: contentLayerOf names every file of
// go/internal/content but its tests, each with a layer of contentLayers,
// and no file that is gone; and that the source s read each of them.
func contentLayersCoverTheFiles(t *testing.T, s *source) {
	t.Helper()
	names, _ := filepath.Glob("internal/content/*.go")
	if len(names) == 0 {
		t.Fatal("no Go files in internal/content: the guard would read nothing there")
	}
	there := map[string]bool{}
	for _, name := range names {
		if file := filepath.Base(name); !strings.HasSuffix(file, "_test.go") {
			there[file] = true
			if s.files["internal/content/"+file] == nil {
				t.Errorf("%s: not read by the guard (go build leaves it out here?): its uses would pass unseen.", name)
			}
			if _, ok := contentLayerOf[file]; !ok {
				t.Errorf("%s: a file without a layer. Add it to contentLayerOf, in the layer of what it holds (contentLayers says what each holds).", name)
			}
		}
	}
	for _, file := range tasksyntax.SortedKeys(contentLayerOf) {
		if !slices.Contains(contentLayers, contentLayerOf[file]) {
			t.Errorf("%s: its layer %q isn't one of contentLayers.", file, contentLayerOf[file])
		}
		if !there[file] {
			t.Errorf("%s: listed in contentLayerOf, and the file is gone: take the entry out.", file)
		}
	}
}

// contentLayerKey: the key of contentLayerOf of the file at path: its name
// for a file of go/internal/content; false for any other.
func contentLayerKey(path string) (string, bool) {
	dir, file := filepath.Split(filepath.ToSlash(path))
	return file, dir == "internal/content/"
}

// contentObjectLayer: a package-level object of go/internal/content, a
// method of a type declared there or a field of one, by its name (a method
// with its type's, a method of Content as a function; a field by its
// struct's, as fields says, a field of Content as its own, in its layer in
// contentFieldLayer), and the layer of the file it is declared in.
// Anything else (a local, another package's object) is "".
func contentObjectLayer(s *source, fields map[types.Object]string, obj types.Object) (name, layer string) {
	if obj == nil || obj.Pkg() != s.content {
		return "", ""
	}
	name = obj.Name()
	if v, ok := obj.(*types.Var); ok && v.IsField() {
		if name = fields[v.Origin()]; name == "" {
			return "", ""
		}
		if field, ok := strings.CutPrefix(name, "Content."); ok {
			return name, contentFieldLayer[field]
		}
	} else if fn, ok := obj.(*types.Func); ok && fn.Signature().Recv() != nil {
		recv := fn.Signature().Recv().Type()
		if p, ok := recv.(*types.Pointer); ok {
			recv = p.Elem()
		}
		named, ok := recv.(*types.Named)
		if !ok {
			return "", ""
		}
		if named.Obj().Name() != "Content" {
			name = named.Obj().Name() + "." + name
		}
	} else if obj.Parent() != obj.Pkg().Scope() {
		return "", ""
	}
	file, ok := contentLayerKey(s.fset.Position(obj.Pos()).Filename)
	if !ok {
		return "", ""
	}
	return name, contentLayerOf[file]
}

// contentFieldLayer: every field of Content (contentstruct.go), with the
// layer of what it holds. Content is shared's, but a pages declaration
// reading the tasks' caches, or a tasks one the pages', uses across all the
// same. A field of a field (TaskRecs.All) counts as the field of Content it
// is in.
var contentFieldLayer = map[string]string{
	"Store":           "shared",
	"Access":          "shared",
	"Hooks":           "shared",
	"UploadTickets":   "shared",
	"WatchStore":      "shared",
	"SignedInCopies":  "shared",
	"PagesMu":         "pages",
	"deletions":       "pages",
	"GivenBases":      "pages",
	"WrittenBases":    "pages",
	"noshareMu":       "pages",
	"NoshareCache":    "pages",
	"metaMu":          "pages",
	"MetaCache":       "pages",
	"metaPruned":      "pages",
	"LastCommits":     "pages",
	"lastCommitGits":  "pages",
	"scannedCommits":  "pages",
	"TaskRecs":        "tasks",
	"WriteIndexFiles": "tasks",
	"seenBy":          "tasks",
	"seenStore":       "tasks",
	"seenWrite":       "tasks",
	"Brought":         "tasks",
	"CountsKept":      "tasks",
	"tasksSetUp":      "tasks",
	"skipsLogged":     "shared",
}

// contentLayerFields: every field declared in a top-level declaration of a
// file of go/internal/content, with the name of that declaration, so that a
// use of a field counts as one of its struct, in the struct's layer; a field
// of Content (and any field inside one) as "Content.<field>", in its layer
// in contentFieldLayer, which names every field of Content and no other.
func contentLayerFields(t *testing.T, s *source) map[types.Object]string {
	t.Helper()
	fields := map[types.Object]string{}
	seen := map[string]bool{}
	for path, f := range s.files {
		if _, ok := contentLayerKey(path); !ok {
			continue
		}
		for _, d := range f.Decls {
			for _, decl := range declared(d) {
				var top []*ast.Field // Content's own fields
				if spec, ok := decl.node.(*ast.TypeSpec); ok && spec.Name.Name == "Content" {
					if st, ok := spec.Type.(*ast.StructType); ok {
						top = st.Fields.List
					}
				}
				ast.Inspect(decl.node, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					v, ok := s.info.Defs[id].(*types.Var)
					if !ok || !v.IsField() {
						return true
					}
					fields[v] = decl.name
					for _, field := range top {
						if field.Pos() <= id.Pos() && id.Pos() < field.End() {
							name := v.Name()
							if len(field.Names) > 0 && !slices.Contains(field.Names, id) {
								name = field.Names[0].Name // a field of a field
							}
							fields[v] = "Content." + name
							seen[name] = true
						}
					}
					return true
				})
			}
		}
	}
	if len(seen) == 0 {
		t.Fatal("no field of Content found in internal/content: the guard would count every use of one as shared's")
	}
	for _, name := range tasksyntax.SortedKeys(seen) {
		if layer, ok := contentFieldLayer[name]; !ok || !slices.Contains(contentLayers, layer) {
			t.Errorf("Content.%s: a field without a layer of contentLayers. Add it to contentFieldLayer, in the layer of what it holds.", name)
		}
	}
	for _, name := range tasksyntax.SortedKeys(contentFieldLayer) {
		if !seen[name] {
			t.Errorf("Content.%s: listed in contentFieldLayer, and Content has no such field: take the entry out.", name)
		}
	}
	return fields
}
