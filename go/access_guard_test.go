package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"go/types"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskfiles"
)

// The access code (AGENTS.md, Key Constraints: One permission model) is
// four files, each with what it alone says: go/internal/access/place.go what a place is and
// where it is kept, go/internal/access/membership.go who is in one, go/internal/access/access.go who may
// see and change what, and go/internal/access/placewords.go how a place is said and shown.
// The guards here hold the rest of the package, and each of the four for
// what is another's, to it: what only one file should say (may this user
// write at all: access.go; where the kept folders are: place.go; who is in
// a group: membership.go) and what only the files that tell the kinds of
// place apart should say (which kind a place is, and whose: place.go,
// membership.go, placewords.go) is counted wherever else it is said,
// function by function, and compared with a list of where it is said
// today. Each guard names the files it leaves out (accessFile, placeFile,
// membershipFile, accessFiles, kindFiles). One guard leaves out none: what
// a connection was given less decides in one function of membership.go, so
// it is counted there too.
//
// A list is today's exceptions, not a permission: a use in a function that
// isn't listed fails, one more in a function that is fails, and so does an
// entry whose uses are gone or fewer, so a list only gets shorter. Each
// test's message says what to ask instead.
//
// Not watched: a function that asks the access code is itself a door. New
// code that decides who sees or changes something by calling one
// (IsQuicknote, IsPrivateHome, IsGroupHome, MayUndoUpload, UploadOf,
// mayDiscuss …), or from a value such a function worked out, names nothing
// that is counted here and passes. So a list, and such a function, is also
// where a review looks: it answers for what it was written for, and not for
// a new question.
//
// Not seen either, so each of these passes:
//
//   - the packages in go/internal/ (the task store is told where an owner's
//     files are, OwnerFolder, and asks an owner itself: Owner.Shared),
//     the templates and the browser's code;
//   - a place's folder, or a path, taken apart as text
//     (strings.HasPrefix(l.LinkedFolder(p), …)), or asked which folder of them all
//     it is in to tell a group's from a user's (NotYours and NotYoursFolder
//     choose their words by InSpaceFolder);
//   - an owner read as a place's kind (Owner.Group, Owner.Personal,
//     Task.Private, ListInfo.Group), which taskmodel.Owner's unexported
//     text holds to asking the owner;
//   - a place asked through an interface;
//   - a place made by a literal of a type parameter whose constraint has
//     its fields, from a variable of an unnamed struct of its fields that
//     is filled field by field and handed on as a place, or written
//     through package unsafe;
//   - the settings read past the functions named here (IsViewer,
//     Asker.ReadOnly, User.Groups), and the task store's hook called by its
//     field (TaskFiles.MayWrite).
//
// And of a kept folder's name:
//
//   - the bare word in a constant or variable of the code's own;
//   - a join called through a function value (j := filepath.Join;
//     j("groups", u));
//   - the bare word put into a path another way (strings.Join, a
//     strings.Builder, a []string);
//   - the folder in the middle of a string, which doesn't start with it
//     (root + "/private/" + u, "in private/%s", a regular expression), and
//     so a route's pattern or URL ("GET /groups/{group}", "/groups/" + g):
//     the routes are spelled where they are registered, not asked of
//     place.go;
//   - a listed use of SpacesFolder() changed, at the same
//     count, from naming the folder to joining a name to it.
//
// The bare word isn't counted wherever it stands, since it is also a form's
// field, a key of the settings file and of JSON, a module's name, a tool's
// argument and an index's folder (searchindex.go groupIndexes). A review
// still has to look.
//
// What the lists cost: the kept-folder guard counts a message's text too,
// when it names a folder, and a listed function that is split or renamed
// moves its entry. So a number changes with the code now and then, after a
// look at whether an access decision moved with it.

// A write asks about what it writes: CanWrite with the page, CanWriteList
// with the list, and where a door knows only where it writes (a place's
// uploads, a user's own pins, a registry) Writes or MayWriteTasksAt
// with that place. ChangesNothing and MayWriteTasks say only that the user
// may write at all: they are left for where there is no place to ask with,
// and the list says for each why there is none.
func TestAWriteIsAskedWithWhatItWrites(t *testing.T) {
	today := map[string]int{
		"internal/content/changes.go UndoOffers":              1, // no Undo at all, before a commit is looked at: the commits are of many places
		"internal/access/membership.go mayReopen":             1, // who reopens a closed space, asked beside it (MayRestore, ClosedTo): no write at the place, which Writes refuses to all
		"internal/web/importsweb.go Server.importForm":        1, // Import pages' form, on which the place is chosen
		"internal/web/importsweb.go Server.importUpload":      1, // before the upload is read, which says the place
		"internal/mcp/mcpguides.go Tools.toolList":            1, // which tools a connection is given: a tool is of no place
		"internal/mcp/mcp.go Tools.HandleMCP":                 1, // whether a wrong argument is named: no write, and who changes nothing is refused the tool by runMCPTool
		"internal/web/mcpweb.go Server.runMCPTool":            1, // a writing tool, refused before it reads what it is to write
		"internal/content/tagrename.go RenameTagOp":           1, // a tag is in no one list: its rename writes every place's tasks
		"internal/web/pagemenuweb.go Server.apiPagesList":     1, // is Import pages listed: its place is chosen on the form
		"internal/web/taskspageweb.go Server.tasksPageViewOf": 2, // the Tasks page's menu: pins, New list…, Rename tag…, of no one place
		"internal/tasks/tasklists.go newListAsked":            1, // before the name is checked and the list's owner chosen
		"internal/tasks/tasklists.go listForWrite":            1, // its message, also for a list that isn't there
		"internal/tasks/tasks.go ReorderTasks":                1, // before the tasks are read
		"internal/tasks/tasks.go TaskUndoLocked":              1, // before the tasks are read
		"internal/tasks/taskrestore.go ImportTasksOp":         1, // before the file's lists are known
		"internal/web/tasksembed.go Server.buildTasksEmbed":   2, // Import… in a view of no one list; Updates' Mark all read, kept in no place
		"internal/web/views.go Server.mayDiscuss":             1, // is Discuss… offered: the task's list is chosen in its dialog
	}
	s := readSource(t)
	found := s.outside(accessFile, func(n ast.Node) bool { return s.named(n, "ChangesNothing", "MayWriteTasks") })
	holdTo(t, accessFile, found, today, "ChangesNothing or MayWriteTasks, which ask only whether the user may write at all",
		"Ask CanWrite(user, slug) for a page or CanWriteList(user, l) for a list, which ask who sees its place too, "+
			"or Writes(place, user) / MayWriteTasksAt(user, place) with the place the write goes to; "+
			"what is offered on a page is asked the same way, of the page, list or place it is offered for.")
}

// Why a write is refused is said in one function, WriteRefused: the
// place's reason (a closed space, the wiki's guide, a space read alone),
// the account's (a visitor, a viewer) or the connection's (it only reads).
// A door words none of them itself, so a refusal can't say one thing at
// one door and another at the next. The list holds the doors that word a
// refusal on their own today, each saying why.
func TestAWriteSaysWhyItIsRefusedInOneFunction(t *testing.T) {
	today := map[string]int{
		"internal/spaces/spaceend.go closedForGoodRefused":  1, // a restore or a change of a space closed for good, which is no write to a place
		"internal/spaces/spaceprivate.go ownPrivateRefused": 1, // a closed private space, to its user, whom WriteRefused doesn't tell of it
		"internal/spaces/spaceops.go spaceToManage":         1, // an ended space, also to an admin who isn't in it, whom WriteRefused doesn't count among its members
		"internal/web/server.go Server.viewerGate":          1, // a viewer's write, before the route runs and knows where it writes
	}
	s := readSource(t)
	found := s.outside([]string{"internal/wiki/messages.go", "internal/spaces/messages_spaces.go", "internal/access/messages.go"}, func(n ast.Node) bool {
		return s.named(n, "MsgVisitor", "MsgReadOnly", "msgAccountGone", "MsgReadOnlyConnection", "MsgSpaceEndedClosed", "MsgSpaceEndedPrivate", "MsgSpaceReadsOnly", "MsgGuide",
			"msgSpaceEndedClosed", "msgSpaceEndedPrivate") // the wiki's names for access's two (messages_spaces.go)
	})
	delete(found, "internal/access/access.go WriteRefused")
	holdTo(t, []string{"Access.WriteRefused"}, found, today, "a write's refusal worded on the spot",
		"Say why with WriteRefused(user, place), or WriteRefused(user, Place{}) where no place is known yet.")
}

// Whether an asker writes in a place is decided in one question,
// Writes: who is in it to write (membership.writes), capped by the
// account's role and the connection. That way of being in a place is read
// there alone, and by writesGuide, which says who writes a guide; the ways
// of being in a place but NotIn are named, a membership ordered (m >
// AsEndedOwner, m >= 3) and a list's role read (RoleIn) only where
// a role becomes one and by the membership's own questions, so no one
// compares them instead.
func TestAWriteIsDecidedInOneQuestion(t *testing.T) {
	today := map[string]int{
		"internal/access/membership.go writesGuide":             1, // the wiki's guide is written by its list's admins (GuideRefused asks it beside Writes)
		"internal/people/membership.go Membership.Writes":       2, // the question itself
		"internal/people/membership.go Membership.In":           1, // a closed space's owner, in it as no one is
		"internal/people/membership.go Membership.Owns":         2, // who owns, asked beside Writes, an archived space's owner too
		"internal/people/membership.go MembershipAs":            3, // a role's way of being in a place, one for each of the three roles
		"internal/people/membership.go MemberList.MembershipIn": 4, // the list's answer: the role, read once, as the way it gives, an ended or archived space's lowered
		"internal/access/membership.go Member":                  1, // who is no user reads the wiki's guide
		"internal/access/membership.go RestoredBy":              1, // an ended space's owner
		"internal/people/membership.go PeopleMoved":             2, // whom a change of a list takes in and leaves
		"internal/people/membership.go settingsPeople.Listed":   2, // who writes, as people: whom a place's tasks are given to (WritesIn), whom a change of a list lowers or raises
	}
	s := readSource(t)
	obj := s.lookup("Membership")
	if obj == nil {
		t.Fatal("no type Membership in package people: say here what a way of being in a place is now")
	}
	way := obj.Type()
	ordered := func(n ast.Node) bool {
		b, ok := n.(*ast.BinaryExpr)
		if !ok || !slices.Contains([]token.Token{token.LSS, token.LEQ, token.GTR, token.GEQ}, b.Op) {
			return false
		}
		return types.Identical(s.info.TypeOf(b.X), way) || types.Identical(s.info.TypeOf(b.Y), way)
	}
	found := s.outside(nil, func(n ast.Node) bool {
		return s.of(n, "Membership", "Writes") || s.of(n, "MemberList", "RoleIn") || ordered(n) ||
			s.named(n, "AsMember", "AsOwner", "AsReader", "AsEndedOwner", "asArchivedOwner")
	})
	delete(found, "internal/access/access.go Writes")
	holdTo(t, []string{"Access.Writes"}, found, today, "who writes in a place read from the way they are in it",
		"Ask Writes(place, user), or CanWrite / CanWriteList / MayWriteTasksAt, which ask it.")
}

// An archived space is written by no one because its list takes everyone
// in to read alone (ListOf, MembershipIn), not because a write asks: its
// file's archived is read where the file is read and written (spacefile.go,
// spacetransfer.go), where its list is made (ListOf) and by the Spaces
// page and menu, and the list's archived in membership.go alone, asked
// through archivedTo and MenuSpaces only by a refusal's words and the menu. A write
// that asked it would be a second rule beside Writes, missed by the
// next door.
func TestAnArchivedSpaceIsLoweredInOnePlace(t *testing.T) {
	today := map[string]int{
		"internal/people/spacefile.go ParseSpace":               1, // read from the file
		"internal/spaces/spacetransfer.go ImportedSpaceFile":    1, // an imported file, written again
		"internal/people/membership.go ListOf":                  1, // the list, every entry read alone
		"internal/web/spacesweb.go Server.showSpaces":           2, // the Spaces page: under Archived, not among the others
		"internal/access/membership.go archivedTo":              1, // a refusal's words
		"internal/access/membership.go MenuSpaces":              1, // out of the Spaces menu
		"internal/people/membership.go MemberList.MembershipIn": 2, // the roles lowered
		"internal/people/membership.go MemberList.Archived":     1, // the flag, read by archivedTo and MenuSpaces
		"internal/access/access.go WriteRefused":                1, // archivedTo: the refusal says it is archived
		"internal/web/views.go Server.moduleLinks":              1, // MenuSpaces: the Spaces menu
		"internal/spaces/spaceend.go restoreAsk":                1, // Reopen's question: it comes back archived
		"internal/spaces/spaceend.go endAsk":                    1, // Close's question: offers no Archive of one archived already
		"internal/spaces/spaceask.go listedTo":                  1, // a read: not listed (Listed spaces, Ask to join) while archived
	}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		return s.of(n, "Space", "Archived") || s.of(n, "MemberList", "archived", "Archived") ||
			s.of(n, "Access", "archivedTo", "MenuSpaces") // the flag read under another name
	})
	holdTo(t, nil, found, today, "whether a space is archived read",
		"Ask Writes(place, user), CanWrite or MayWriteTasksAt: an archived space's list already lets no one write.")
}

// A write is asked under the settings its request was let in under and those
// in effect (UnderBoth): each question a write asks
// of the settings asks through it, and a function that reads the settings
// its asker is put under (SettingsUnder) reads no other set beside them
// (Wiki.Settings), which a question asked of the other set would
// answer halfway.
func TestAWriteIsAskedUnderBothSettings(t *testing.T) {
	s := readSource(t)
	both := s.outside(nil, func(n ast.Node) bool { return s.of(n, "Access", "UnderBoth") })
	for _, q := range []string{"Writes", "ChangesNothing", "CapRefused", "GuideRefused", "MayRestore", "AdminWrites", "OwnsTasksAt"} {
		if both["internal/access/access.go "+q] == nil {
			t.Errorf("%s doesn't ask UnderBoth: a write judged by the settings in effect alone, whatever its request was let in under", q)
		}
	}
	for _, q := range []string{"internal/spaces/spaceops.go ManagesSpace", "internal/spaces/groupops.go mayMakeGroup", "internal/spaces/groupops.go managesGroup",
		"internal/spaces/groupops.go mayLeave", "internal/tasks/taskby.go MayChangeComment", "internal/tasks/tasks.go MayDeleteTask"} {
		if both[q] == nil {
			t.Errorf("%s doesn't ask UnderBoth", q)
		}
	}
	now := s.outside(nil, func(n ast.Node) bool { return s.of(n, "Store", "Settings") })
	mixed := map[string][]string{}
	for where := range s.outside(nil, func(n ast.Node) bool { return s.of(n, "Access", "SettingsUnder") }) {
		if now[where] != nil {
			mixed[where] = now[where]
		}
	}
	holdTo(t, nil, mixed, readsBothSets, "reads the settings through SettingsUnder and Settings both",
		"Read them through SettingsUnder alone.")
}

// An admin route changes something only while its asker is still an admin
// (Server.adminChange, Spaces.WhileAdmin): adminOnly asks before the body
// is read. So what writes the settings, the links and the removed users
// without that question is called in web where it is listed, each with why
// it needs none, and a new admin route goes the asked way. An operation of
// another package that writes for the route isn't seen by name, so every
// route registered with adminOnly but a GET has a row in the test that runs
// them with the admin lost meanwhile (adminStillRoutes in
// internal/web/adminstill_test.go), and every "POST /admin/…" is registered
// with adminOnly. A GET that writes isn't seen here: a GET writes nothing.
func TestAnAdminRouteAsksAgainAsItWrites(t *testing.T) {
	today := map[string]int{
		"internal/web/admin.go Server.userRemoveRoute":              3, // NoteRemoved in adminChange's edit; RevokeLink and RevokeGrantsOf follow a removal made
		"internal/web/assistant.go Server.assistantDisconnectRoute": 1, // a user's own connection
		"internal/web/oauth.go Server.endCopied":                    1, // Zonewiki's own: a connection whose code was used twice
		"internal/web/assistant.go Server.setToken":                 1, // a user's own MCP token
		"internal/web/email.go Server.emailConfirmRoute":            1, // a user's own address, by its mailed link
		"internal/web/email.go Server.emailRoute":                   1, // a user's own address
		"internal/web/linksweb.go Server.linkRoute":                 1, // in WhileAdmin
		"internal/web/linksweb.go Server.revokeRoute":               1, // in WhileAdmin
		"internal/web/password.go Server.passwordRoute":             1, // a user's own password
		"internal/web/setup.go Server.setLogin":                     2, // the first user: there is no admin yet
	}
	s, found := readSource(t), map[string][]string{}
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		return s.of(n, "Spaces", "ChangeSettings", "SaveConfig", "MakeLink", "RevokeLink", "NoteRemoved") || s.of(n, "Access", "RevokeGrants", "RevokeGrantsOf")
	}) {
		if strings.HasPrefix(where, "internal/web/") {
			found[where] = at
		}
	}
	holdTo(t, nil, found, today, "writes what an admin changes without asking whether they still are one",
		"In an admin route change the settings with adminChange, and anything else in Spaces.WhileAdmin.")

	mux, unrun, uses := http.NewServeMux(), map[string]bool{}, 0
	for name, f := range s.files {
		if !strings.HasPrefix(name, "internal/web/") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if s.of(n, "Server", "adminOnly") {
				uses++
			}
			reg, ok := n.(*ast.CallExpr)
			if !ok || len(reg.Args) != 2 {
				return true
			}
			pattern := ""
			if lit, ok := reg.Args[0].(*ast.BasicLit); ok {
				pattern, _ = strconv.Unquote(lit.Value)
			}
			by, ok := reg.Args[1].(*ast.CallExpr)
			if !ok || !s.of(by.Fun, "Server", "adminOnly") {
				if strings.HasPrefix(pattern, "POST /admin/") {
					t.Errorf("%s (%s) isn't registered with adminOnly: register it as mux.HandleFunc(%q, sv.adminOnly(…))", pattern, name, pattern)
				}
				return true
			}
			if pattern == "" {
				return true // counted in uses, and not taken off
			}
			uses--
			if !strings.HasPrefix(pattern, "GET ") {
				unrun[pattern] = true
				mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
			}
			return true
		})
	}
	if uses != 0 {
		t.Errorf("adminOnly is used %d times other than as mux.HandleFunc(\"METHOD /path\", sv.adminOnly(…)): this guard doesn't see which route that is", uses)
	}
	if len(unrun) == 0 {
		t.Error("no route registered with adminOnly was found: the guard sees nothing")
	}
	for _, path := range adminStillPaths(t) {
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodPost, path, nil))
		if pattern == "" {
			t.Errorf("adminStillRoutes has a row for %s, which no route registered with adminOnly takes", path)
		}
		delete(unrun, pattern)
	}
	for _, pattern := range slices.Sorted(maps.Keys(unrun)) {
		t.Errorf("%s is registered with adminOnly and has no row in adminStillRoutes (internal/web/adminstill_test.go): add one, which runs it with its admin demoted, disabled and removed meanwhile", pattern)
	}
}

// adminStillPaths: the paths of the rows of web's adminStillRoutes, read
// from its test's source.
func adminStillPaths(t *testing.T) (paths []string) {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "internal/web/adminstill_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		v, ok := n.(*ast.ValueSpec)
		if !ok || v.Names[0].Name != "adminStillRoutes" {
			return true
		}
		for _, row := range v.Values[0].(*ast.CompositeLit).Elts {
			path, err := strconv.Unquote(row.(*ast.CompositeLit).Elts[0].(*ast.BasicLit).Value)
			if err != nil {
				t.Fatal(err)
			}
			paths = append(paths, path)
		}
		return false
	})
	return paths
}

// readsBothSets: the functions that read the settings in effect (Settings)
// beside the set their asker is put under (SettingsUnder), each for its
// reason, with the number of its reads of Settings. clonesStore: the setting
// clone is the host's switch to stop clones, so it must be on in both sets
// (fail closed); members and roles it still reads from the asker's set alone.
var readsBothSets = map[string]int{
	"internal/access/clone.go clonesStore": 1,
}

// The files a guard doesn't count, each for its own rule. accessFile:
// access.go, where who may see and change what is decided, and so whether a
// user may write at all. placeFile: place.go and package place
// (placePackage), where each place keeps what is its. membershipFile: membership.go, where the settings are asked who
// is in a group. accessFiles: the three together, for what all of them may
// name (the folder of all the users' or all the groups' folders, an asker's
// groups by their names). kindFiles: the files that tell the kinds of place
// apart, place.go, package place, membership.go and placewords.go (how a
// place is said and shown), and the format's plan (reformat/plan.go: each
// old place's key under the new layout, by its kind; reformat/oldlayout.go:
// whose each path of the old layout was, and its folder; reformat/watch.go:
// a watch file's keys re-keyed by it, a user's home with their private
// spaces), which the kind guard leaves out: access.go is
// held by it as any other file. Wherever place.go is left out, so is
// package place, which holds what place.go held of a place alone; and
// wherever place.go or membership.go is, so is package people's file of
// that name, which holds what they held of the settings' people (the space
// book's private spaces, member lists, who is in a group).
var (
	placePackage  = []string{"internal/place/doc.go", "internal/place/folders.go", "internal/place/links.go", "internal/place/names.go", "internal/place/place.go", "internal/place/redirects.go", "internal/place/stores.go", "internal/place/uploadaddress.go"}
	peoplePackage = []string{"internal/people/configfile.go", "internal/people/doc.go", "internal/people/membership.go", "internal/people/messages.go",
		"internal/people/place.go", "internal/people/rules.go", "internal/people/spacefile.go", "internal/people/users.go"}
	accessFile     = []string{"internal/access/access.go"}
	placeFile      = append([]string{"internal/access/place.go", "internal/people/place.go"}, placePackage...)
	membershipFile = []string{"internal/access/membership.go", "internal/people/membership.go"}
	accessFiles    = append([]string{"internal/access/place.go", "internal/people/place.go", "internal/access/membership.go", "internal/people/membership.go", "internal/access/access.go"}, placePackage...)
	kindFiles      = append([]string{"internal/access/place.go", "internal/people/place.go", "internal/access/membership.go", "internal/people/membership.go", "internal/access/placewords.go", "internal/reformat/plan.go", "internal/reformat/oldlayout.go", "internal/reformat/watch.go"}, placePackage...)
)

// placePackageFiles: package place's files but its tests, as they are on
// disk. A file added there is held as any other until it is listed in
// placePackage, which readSource holds to this list, so that leaving one more
// file out of the guards is a choice written down, not a file's arrival.
// peoplePackage, package people's files, is held to its own the same way
// (packageFilesOnDisk), so that what the wiki alone may ask of people
// (TestOnlyTheWikiAsksWhoIsInWhat) is asked in a file the list knows.
func placePackageFiles() []string { return packageFilesOnDisk("internal/place") }

// packageFilesOnDisk: the files of the package in dir but its tests, as they
// are on disk, by their paths from go/.
func packageFilesOnDisk(dir string) []string {
	all, _ := filepath.Glob(dir + "/*.go")
	files := slices.DeleteFunc(all, func(p string) bool { return strings.HasSuffix(p, "_test.go") })
	for i, p := range files {
		files[i] = filepath.ToSlash(p)
	}
	return files
}

// The place a write is asked with is the one it writes: PlaceOf(slug),
// OwnerPlace(owner), an upload's. One made up on the spot to have something
// to ask with (Everyone(), Place{…}) answers for no write, so it is counted
// where it is handed to Writes or MayWriteTasksAt, and listed where
// what is written really is everyone's. Not seen: a made-up place handed on
// in a variable.
func TestAWriteIsAskedWithItsOwnPlace(t *testing.T) {
	today := map[string]int{}
	s := readSource(t)
	madeUp := func(e ast.Expr) bool {
		switch x := ast.Unparen(e).(type) {
		case *ast.CallExpr:
			return s.named(s.bare(x.Fun), "Everyone")
		case *ast.CompositeLit:
			return s.named(s.bare(x.Type), "Place")
		}
		return false
	}
	found := s.outside(accessFile, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && s.of(sel, "Access", "Writes") {
			return len(call.Args) > 0 && madeUp(call.Args[0]) // wk.Writes(place, user)
		}
		fun := call.Fun
		if sel, ok := fun.(*ast.SelectorExpr); ok {
			fun = sel.Sel // wk.MayWriteTasksAt(…)
		}
		return s.named(fun, "MayWriteTasksAt") && slices.ContainsFunc(call.Args, madeUp)
	})
	holdTo(t, accessFile, found, today, "Writes or MayWriteTasksAt asked with a place made up on the spot (Everyone(), Place{…})",
		"Ask with the place that is written: PlaceOf(slug) for a page or a file, OwnerPlace(owner) for a task, a list or a registry. "+
			"Where there is none, the write is asked of the user (MayWriteTasks, ChangesNothing) and listed in TestAWriteIsAskedWithWhatItWrites.")
}

// taskfiles.Everyone is Zonewiki itself as an asker: it reads every
// owner's tasks, whatever the Owners hook would let a user read. It is used
// where an answer is about all tasks and never shown to a reader as theirs
// (a cache key, Zonewiki's own spaces), in the functions of today, and
// nowhere else. taskfiles isn't a package held (held()), so it is matched
// by its package and name (taskfilesEveryone). The list only gets shorter.
//
// The Store's reads that ask no one (everyoneReads: Every, Find, OpenOf …)
// read as Everyone does, so each use of them is listed too, with why what
// it reads reaches no reader unasked; matched as a method of the Store (or
// of an interface, which the Store may stand behind), whatever the
// receiver is written as: a field path, an embedded Store, a method value.
// And Everyone's name, "\x00everyone", is written only where taskfiles
// declares it, in any file of go/: an asker of that name elsewhere would
// be Everyone made again (asker.User, Asker{Name: …}), and so is a sum of
// literals that spells it ("\x00" + "everyone"). A name put together at
// run time, or of named constants, is out of the guard's reach.
func TestOnlyTheseReadEveryonesTasks(t *testing.T) {
	today := map[string]int{
		"internal/access/membership.go TaskSpaces":     1, // Zonewiki's own: every space
		"internal/access/spacelists.go spaceListsLook": 1, // a cache key of every list's mtime
		"internal/tasks/taskrecords.go walkTasks":      1, // a cache key of every list's mtime
	}
	reads := map[string]int{
		"internal/access/membership.go SeesTaskFiles":    1, // the task found is asked of user (CanSeeTask)
		"internal/access/ownerholds.go OwnerHolds":       1, // counts only, for a space's end the wiki asked of user first (spaces: spaceend.go, spaceprivate.go)
		"internal/access/place.go taskFilesOwner":        1, // whose folder a task's files are in; who sees them is asked of that place (SeesTaskFiles, KeptFolder's callers)
		"internal/access/place.go taskStoreOnLayout":     1, // the owners only (EveryOwner), each folder compared with the layout's; no task is read
		"internal/access/unsaved.go ClaimUnsaved":        2, // whether any task has the id, before the claim is kept and after, to refuse it; nothing of the task is handed on
		"internal/access/unsaved.go KeepUnsaved":         1, // which claimed ids a task has, at the start, to end those claims; nothing of a task is handed on
		"internal/tasks/listfollow.go FollowListOp":      1, // only ids already in user's own watches, dropped; nothing is shown
		"internal/tasks/taskfilesmend.go taskFilesHomes": 1, // a start's mend of where a task's files lie; no reader
		"internal/tasks/tasks.go AssignedOpen":           1, // counts of the main space's open tasks per assignee, for the admins' Users tab and the commands
		"internal/tasks/tasksetup.go SetUpTasks":         1, // a start's filing; no reader
		"internal/spaces/signup.go namedInTasks":         2, // whether a name is on any task or any list's owner, to keep it from a stranger signing up; a yes or no
		// EveryOwner, Files, IDsLocked: every owner's names, task files and task ids.
		"internal/access/access.go OwnersWritten":               1, // kept only where user sees and writes the owner's tasks (SeesTasksAt, MayWriteTasksAt)
		"internal/tasks/listrename.go newListPlan":              1, // kept only for the list's own owner and the places that see it where it goes (FollowsInto)
		"internal/tasks/listrename.go listRenamePlan.scanTasks": 2, // the plan's owners (newListPlan's), their files read
		"internal/content/tagrename.go readTagFiles":            3, // a tag's rename: what user sees of it is asked by each file's owner (tagSeenInTasks: SeesTasksAt)
		"internal/content/tagrename.go RenameTagOp":             2, // the plan's owners (TagOwners(user, …)), their files read and planned (PlanFilesLocked)
		"internal/shared/placelanding.go TaskFilesRewritten":    1, // the task files a move's or an append's links change, for othersFirst; returns only their paths, nothing written
		"internal/shared/placelanding.go EveryTaskFile":         2, // a move's or an append's links in every task (TaskFilesRewritten, landTheirs): each file read and landed by its place, told to no reader
		"internal/shared/placelanding.go LandPlace":             1, // PlanFilesLocked of EveryTaskFile's files of one place, in Zonewiki's landing; told only where the mover (landTheirs) or the list's op (LandApart: a list's rename, a new list's pin, a deleted list's unpins) sees the place
		"internal/tasks/listrename.go ApplyListRename":          1, // PlanFiledLocked of the renamed list's owner alone (l.Owner, after listForManage asked that user manages it), in the user's landing of the list's place (landListPlace)
		"internal/tasks/taskrecords.go walkTasks":               2, // a cache key of every file's path and mtime
		"internal/tasks/taskrecords.go taskFileRecords":         1, // the records of a file TaskRecords reads, for it
		"internal/tasks/taskrecords.go TaskRecord.FullTask":     1, // a record's own task from its own file; a record reaches a reader only where its user sees it (CanSeeTask)
		"internal/tasks/tasks.go dialogIDLocked":                1, // whether the id is taken anywhere, to refuse it; nothing of the task is handed on
		"internal/tasks/tasks.go taskUndoBackIDs":               1, // whether an id is back where user doesn't see it, to refuse the undo; nothing is handed on
		"internal/tasks/tasksetup.go FileInGeneral":             2, // the main space's files, at a start or the naming; no reader
		"internal/tasks/tasksetup.go filedOwners":               1, // the owners a start files; no reader
		"internal/tasks/tasksetup.go taskDirs":                  1, // the task files' folders, for git; no reader
		"internal/search/searchindex.go IndexCache.startFiles":  1, // where each place's index file is (PlacePath); which an asker reads is SeenBy's
		"internal/tasks/taskrestore.go readWithIDsLocked":       1, // a restore's or an import's: ids stay unique across the files; nothing of a task is handed on
	}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool { return s.taskfilesEveryone(n) })
	holdTo(t, nil, found, today, "taskfiles.Everyone, which reads every owner's tasks",
		"Ask for the reader (their Asker): what Everyone reads is no one user's to see.")
	found = s.outside(nil, func(n ast.Node) bool { return s.taskfilesReadsEveryone(n) })
	holdTo(t, nil, found, reads, "a read of the task store that asks no one ("+strings.Join(everyoneReads, ", ")+"; by path: "+strings.Join(everyoneReadsByPath, ", ")+"), which reads every owner's tasks",
		"Read with the reader's Asker (Open, All, ReadForWriteLocked …); a use whose answer reaches no reader unasked goes on the list with why.")
	// A record's FullTask reads its Path (TaskIn, held above): a record is
	// made only where TaskRecords makes it, of a file Files names, so that
	// no other path is read through it (a record or a search doc built by
	// hand around OpenPath(bob)).
	records := []string{"internal/tasks/taskrecords.go"}
	found = s.outside(records, s.buildsTaskRecord())
	holdTo(t, records, found, nil, "a tasks.TaskRecord built, or its Path set, whose FullTask reads the task file at that path asking no one",
		"Take the records TaskRecords makes (a reader keeps those its user sees: CanSeeTask); read a task by its user's Asker.")
	// Those records, and search's docs of them, are every owner's: each
	// use outside the package that makes them is listed, with how its
	// answer is kept to what its user sees before it reaches them.
	everyRecord := map[string]int{
		"internal/search/searchdocs.go taskDocs":     1, // every record as a doc; search's own readers of them (its indexes, semantic.go) keep a task its user sees (DocHider: CanSeeTask), the rest are held here
		"internal/search/searchdocs.go tasksKeyFor":  4, // the key, and whose tasks can't be read, kept with the request for PagesListed (SeesTasksOfOne) alone
		"internal/search/searchdocs.go taskDocsFor":  2, // the same names, of the walk the index's tasks are of
		"internal/mcp/mcptasks.go Tools.searchTasks": 1, // each doc kept only where CanSeeTask(user, d.Task), before anything of it is read
		"internal/mcp/mcptasks.go Tools.newTagsHint": 1, // only the tags of docs that pass other (CanSeeTask(user, d.Task)), as words used
	}
	found = s.outside(nil, s.readsEveryRecord())
	holdTo(t, nil, found, everyRecord, "every owner's task records or search docs ("+strings.Join(everyRecordNames(), ", ")+")",
		"Read the tasks user sees (the reads that take an Asker, taskRecords(user)), or keep each record or doc only where CanSeeTask(user, d.Task) before anything of it goes on, and list the use here with how.")
	for _, dir := range goFolders(t) {
		for _, file := range packageFilesOnDisk(dir) {
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			ast.Inspect(f, func(x ast.Node) bool {
				if v, ok := everyoneLiteral(x); ok {
					if v == taskfiles.Everyone.Name {
						n++
					}
					return false // a sum's parts aren't counted again
				}
				return true
			})
			if want := map[bool]int{true: 1}[file == "internal/taskfiles/paths.go"]; n != want {
				t.Errorf("%s: Everyone's name (%q) %d times, where %d are allowed: an asker of that name is Everyone made again. Use taskfiles.Everyone where it is listed here; a user is asked as their Asker.",
					file, taskfiles.Everyone.Name, n, want)
			}
		}
	}
}

// everyoneLiteral: the string x spells out, a literal or a sum of
// literals ("\x00" + "everyone"), in parentheses too; not ok for anything
// else.
func everyoneLiteral(x ast.Node) (string, bool) {
	switch e := x.(type) {
	case *ast.BasicLit:
		v, err := strconv.Unquote(e.Value)
		return v, e.Kind == token.STRING && err == nil
	case *ast.ParenExpr:
		return everyoneLiteral(e.X)
	case *ast.BinaryExpr:
		if e.Op == token.ADD {
			a, okA := everyoneLiteral(e.X)
			b, okB := everyoneLiteral(e.Y)
			return a + b, okA && okB
		}
	}
	return "", false
}

// everyoneReads: the Store's exported reads that ask no one: they read as
// Everyone, every owner's tasks (or owner's, whoever asks), or every
// owner's names, files or task ids (EveryOwner, Files, IDsLocked).
var everyoneReads = []string{"Archives", "Every", "EveryLocked", "EveryOwner", "EveryStrict", "Files", "Find", "FilesApart", "FindEachStrict", "FindStrict", "IDTaken", "IDsLocked", "OpenOf", "OwnerHolds", "OwnerTasksStrict", "PlanFiledLocked", "TakenLocked", "Unfiled"}

// everyoneReadsByPath: taskfiles.Store's methods that read the tasks
// of a file by its path, asking no one. Any owner's path is to be had
// (Files, and the Store's OpenPath, ClosedPath, ArchivePath, PathIn, Dir),
// so each use is held as a read of everyoneReads is, wherever its path
// comes from (PlanFilesLocked reads and rewrites the files it is handed).
// A path read without taskfiles (os.ReadFile) is out of reach.
var everyoneReadsByPath = []string{"Look", "PlanFilesLocked", "ReadLenient", "ReadStrict", "TaskIn"}

// taskfilesEveryone: n is taskfiles.Everyone, by its package and name:
// the name used, so a dot import (Everyone alone) is seen too.
func (s *source) taskfilesEveryone(n ast.Node) bool {
	id, ok := n.(*ast.Ident)
	if !ok || id.Name != "Everyone" {
		return false
	}
	v, ok := s.info.Uses[id].(*types.Var)
	return ok && v.Pkg() != nil && v.Pkg().Path() == "zonewiki/internal/taskfiles"
}

// taskfilesReadsEveryone: n names one of everyoneReads, a method of
// taskfiles.Store or of an interface, however reached (x.TaskFiles.Find,
// an embedded Store's, a method value or expression), or one of
// everyoneReadsByPath, a method of taskfiles.Store; a method of an
// interface of any of those names counts too (the Store may be behind it).
func (s *source) taskfilesReadsEveryone(n ast.Node) bool {
	id, ok := n.(*ast.Ident)
	if !ok {
		return false
	}
	fn, ok := s.info.Uses[id].(*types.Func)
	if !ok {
		return false
	}
	inTaskfiles := fn.Pkg() != nil && fn.Pkg().Path() == "zonewiki/internal/taskfiles"
	byPath := slices.Contains(everyoneReadsByPath, id.Name)
	if fn.Type().(*types.Signature).Recv() == nil || !byPath && !slices.Contains(everyoneReads, id.Name) {
		return false
	}
	recv := fn.Type().(*types.Signature).Recv().Type()
	if p, ok := recv.(*types.Pointer); ok {
		recv = p.Elem()
	}
	if types.IsInterface(recv) {
		return !wikiStoreFiles(fn)
	}
	named, ok := recv.(*types.Named)
	return ok && named.Obj().Name() == "Store" && inTaskfiles
}

// wikiStoreFiles: fn is the wiki's store's Files (storage.Store's, and
// store.Pages' beside it: the uploads and other files, read through the
// file rule), which reads no task: a method of that name returning
// storage.Files, the task store's Files never does.
func wikiStoreFiles(fn *types.Func) bool {
	res := fn.Type().(*types.Signature).Results()
	return fn.Name() == "Files" && res.Len() == 1 && res.At(0).Type().String() == "zonewiki/internal/storage.Files"
}

// buildsTaskRecord: n makes a tasks.TaskRecord (a literal of it, also
// by an alias, or a conversion to it or to its pointer, from a struct of
// its shape or through unsafe.Pointer), sets or takes the address of a
// record's Path (also promoted, through a struct embedding a record), or
// hands a record, or what holds one, where its type is lost (an argument
// of interface type: a decoder, reflect, which set its Path unseen; a
// pointer argument by what it points at, a pointer within by a record's
// own alone, so a server's or a wiki's isn't one). A
// record put in an interface otherwise (assigned, returned) is out of
// reach, and so is unsafe arithmetic on one.
func (s *source) buildsTaskRecord() func(ast.Node) bool {
	named := s.tasks.Scope().Lookup("TaskRecord").Type().(*types.Named)
	pathField, _, _ := types.LookupFieldOrMethod(named, false, s.tasks, "Path")
	isRecord := func(typ types.Type) bool {
		if p, ok := types.Unalias(typ).(*types.Pointer); ok {
			typ = p.Elem()
		}
		return types.Identical(types.Unalias(typ), named)
	}
	var holds func(typ types.Type, seen map[types.Type]bool) bool
	holds = func(typ types.Type, seen map[types.Type]bool) bool {
		typ = types.Unalias(typ)
		if seen[typ] {
			return false
		}
		seen[typ] = true
		if types.Identical(typ, named) {
			return true
		}
		switch u := typ.Underlying().(type) {
		case *types.Pointer: // a record's own; another value's is its own, not the argument's
			return isRecord(u.Elem())
		case *types.Slice:
			return holds(u.Elem(), seen)
		case *types.Array:
			return holds(u.Elem(), seen)
		case *types.Map:
			return holds(u.Key(), seen) || holds(u.Elem(), seen)
		case *types.Struct:
			for f := range u.Fields() {
				if holds(f.Type(), seen) {
					return true
				}
			}
		}
		return false
	}
	isPath := func(e ast.Expr) bool {
		sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
		return ok && s.info.Selections[sel] != nil && s.info.Selections[sel].Obj() == pathField
	}
	return func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			return isRecord(s.info.TypeOf(x))
		case *ast.AssignStmt:
			return slices.ContainsFunc(x.Lhs, isPath)
		case *ast.UnaryExpr:
			return x.Op == token.AND && isPath(x.X)
		case *ast.CallExpr:
			if tv, ok := s.info.Types[x.Fun]; ok && tv.IsType() {
				return isRecord(tv.Type)
			}
			sig, ok := types.Unalias(s.info.TypeOf(x.Fun)).Underlying().(*types.Signature)
			if !ok {
				return false
			}
			for i, arg := range x.Args {
				pt := paramType(sig, x, i)
				at := types.Unalias(s.info.TypeOf(arg))
				if p, ok := at.(*types.Pointer); ok {
					at = p.Elem() // &r: what it points at is filled
				}
				if types.IsInterface(pt) && holds(at, map[types.Type]bool{}) {
					return true
				}
			}
		}
		return false
	}
}

// paramType: the type of the parameter call's i-th argument goes to
// (sig is its function's), a variadic one's element where the argument is
// one of the many.
func paramType(sig *types.Signature, call *ast.CallExpr, i int) types.Type {
	last := sig.Params().Len() - 1
	pt := sig.Params().At(min(i, last)).Type()
	if sig.Variadic() && i >= last && call.Ellipsis == token.NoPos {
		pt = pt.(*types.Slice).Elem()
	}
	return pt
}

// everyRecordReads: what hands every owner's tasks as records or search
// docs, by the package and type that declare it: content's TaskRecords
// and their cache (TaskRecs), search's TaskSearchDocs, the wrappers that
// add them to the pages' (SearchDocs, ChunkDocs) and their cache
// (TaskDocs); and what names the owners whose tasks can't be read, which
// tells no one but who sees them (SeesTasksOfOne): TasksMtimes, and what a
// request keeps of it (TasksUnread).
var everyRecordReads = []struct{ pkg, typ, name string }{
	{"tasks", "Tasks", "TaskRecords"}, {"tasks", "Tasks", "TaskRecs"},
	{"tasks", "Tasks", "TasksMtimes"}, {"shared", "Req", "TasksUnread"},
	{"search", "Search", "TaskSearchDocs"}, {"search", "Search", "TaskDocsFor"}, {"search", "Search", "SearchDocs"},
	{"search", "Search", "ChunkDocs"}, {"search", "Search", "TaskDocs"},
}

// everyRecordNames: everyRecordReads' names, for a guard's message.
func everyRecordNames() []string {
	var names []string
	for _, r := range everyRecordReads {
		names = append(names, r.name)
	}
	return names
}

// readsEveryRecord: n reaches one of everyRecordReads outside the package
// that declares it, however (a call through an embedding, a method
// value or expression, the field), or a method of an interface of one of
// their names outside content and search, which Wiki may stand behind.
func (s *source) readsEveryRecord() func(ast.Node) bool {
	objs := map[types.Object]string{}
	var names []string
	for _, r := range everyRecordReads {
		pkg := map[string]*types.Package{"tasks": s.tasks, "shared": s.shared, "search": s.search}[r.pkg]
		obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(pkg.Scope().Lookup(r.typ).Type()), true, pkg, r.name)
		if obj == nil {
			s.t.Fatalf("everyRecordReads names %s.%s.%s, which isn't there: the guard would find none of its uses. Name what it is now.", r.pkg, r.typ, r.name)
		}
		objs[obj], names = "internal/"+r.pkg, append(names, r.name)
	}
	return func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok || s.info.Selections[sel] == nil {
			return false
		}
		obj := s.info.Selections[sel].Obj()
		dir := path.Dir(s.fset.Position(n.Pos()).Filename)
		if home, ok := objs[obj]; ok {
			return dir != home
		}
		fn, ok := obj.(*types.Func)
		return ok && slices.Contains(names, fn.Name()) && types.IsInterface(fn.Type().(*types.Signature).Recv().Type()) &&
			dir != "internal/content" && dir != "internal/shared" && dir != "internal/pages" && dir != "internal/tasks" && dir != "internal/search"
	}
}

// Where the users' and the groups' folders are is place.go's to say: a
// place's folder (StoreLayout.Folder, UserFolder, SpaceFolder,
// OwnerFolder; PrivateFolder, an asker's own, is made of UserFolder),
// whether a path is in a user's or a group's (InUserFolder, InSpaceFolder),
// whose a path is (PlaceOf), and every pattern that spells such a path. A
// path put together elsewhere from SpacesDir, in access.go and membership.go
// too, is a second copy of the rule. Counted: SpacesDir, a field of that
// name or the ones the task store once had (PrivateDir, GroupsDir), a
// string that starts with "spaces/", and the bare word "spaces" where a
// path is put together from it (handed to path.Join, filepath.Join or
// fmt.Sprint, Sprintf or Sprintln, or added with +).
//
// The name of the folder of them all (SpacesFolder) is for what takes that
// folder whole: lists it, compares with it, names it in a message. Every
// use of it outside the access files is listed, however it is written
// (called, handed on as a function value), so a new one is looked at when
// it is added: whatever joins a name to it (+ "/" + g, a Sprintf,
// strings.Join, a variable, a nested Join) fails as a use the list doesn't
// have, with no guess at how a path is spelled. What the list can't tell is
// a listed use changed, at the same count, from naming the folder to
// joining a name.
func TestTheKeptFoldersAreBuiltInOnePlace(t *testing.T) {
	s := readSource(t)
	inside := append([]string{"internal/reformat/oldlayout.go"}, placeFile...) // the old layout's folders, the format's alone
	dirs := []string{place.SpacesDir}
	parts := map[ast.Expr]bool{} // what a path is put together from: seen before its literals are
	found := s.outside(inside, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if s.imported(x.Fun, "path", "Join") || s.imported(x.Fun, "path/filepath", "Join") || s.imported(x.Fun, "fmt", "Sprint", "Sprintf", "Sprintln") {
				for _, arg := range x.Args {
					parts[ast.Unparen(arg)] = true
				}
			}
		case *ast.BinaryExpr:
			if x.Op == token.ADD {
				parts[ast.Unparen(x.X)], parts[ast.Unparen(x.Y)] = true, true
			}
		case *ast.AssignStmt:
			if x.Tok == token.ADD_ASSIGN {
				parts[ast.Unparen(x.Rhs[0])] = true
			}
		case *ast.BasicLit:
			v, err := strconv.Unquote(x.Value)
			if x.Kind != token.STRING || err != nil {
				return false
			}
			return slices.ContainsFunc(dirs, func(d string) bool { return strings.HasPrefix(v, d+"/") || parts[x] && v == d })
		case *ast.Ident:
			// The task store's fields, by their names: they are another package's.
			return x.Name == "SpacesDir" || x.Name == "PrivateDir" || x.Name == "GroupsDir" || s.named(n, "SpacesDir")
		}
		return false
	})
	holdTo(t, inside, found, map[string]int{}, "SpacesDir (or a path spelled out), from which a kept folder is put together",
		"Ask place.go: PlaceOf(path) for whose a path is, Layout().Folder(p), PrivateFolder(user), UserFolder(name), "+
			"SpaceFolder(name) or OwnerFolder(owner) for where a place keeps its pages, InUserFolder or InSpaceFolder for whether a path is in one; "+
			"a pattern that spells such a path goes in place.go, beside privateNameRE. What is missing is a function in place.go, beside them.")

	// The parts the folders are put together from that only place.go used
	// before package place had them are the wiki's (with spaces', which
	// names a private space's file by its user: privateSpaceFile,
	// privateSpacesUser), place's and people's (the space book, which
	// reads the private spaces' files) alone; UserMark in package
	// pagefiles's NameRefusedIn, the wiki's own check that a page's name has
	// no "~" outside the users' folder, and in reformat's renameKey (a
	// private space's name in a --rename, ~alice/journal), neither of which
	// builds a folder (UserMark there only, the other parts not); and in
	// reformat's oldlayout.go, which alone puts the old layout's together.
	named := s.outside(nil, func(n ast.Node) bool {
		return s.named(n, "UsersDir", "NoOwnersFolder")
	})
	for where, at := range s.outside(nil, func(n ast.Node) bool { return s.named(n, "UserMark") }) {
		if where != "internal/pagefiles/pages.go NameRefusedIn" && where != "internal/reformat/plan.go renameKey" && !strings.HasPrefix(where, "internal/reformat/oldlayout.go ") {
			named[where] = append(named[where], at...)
		}
	}
	for where, at := range named {
		if !strings.HasPrefix(where, "internal/wiki/") && !strings.HasPrefix(where, "internal/spaces/") && !strings.HasPrefix(where, "internal/content/") && !strings.HasPrefix(where, "internal/shared/") && !strings.HasPrefix(where, "internal/pages/") && !strings.HasPrefix(where, "internal/tasks/") && !strings.HasPrefix(where, "internal/access/") && !strings.HasPrefix(where, "internal/place/") &&
			!strings.HasPrefix(where, "internal/people/") {
			t.Errorf("%s names a part of the kept folders (%s): ask the wiki for a folder (UserFolder, SpaceFolder, PlaceOf …), "+
				"which alone puts one together", where, strings.Join(at, ", "))
		}
	}

	today := map[string]int{
		"commands.go userCommand.remove":                 1, // its message: the last user keeps spaces/
		"internal/mcp/mcpargs.go notYoursWordsOf":        1, // a refusal, naming the folder
		"internal/pages/merge.go placesScope":            1, // what lies uncommitted in the folder (OneStore)
		"internal/store/initfolder.go olderWikisFolders": 1, // --init and a plain start refuse an older wiki's spaces/ at the top, never moved into main/
	}
	found = s.outside(accessFiles, func(n ast.Node) bool { return s.named(n, "SpacesFolder") })
	holdTo(t, accessFiles, found, today, "SpacesFolder(), the name of the folder of them all",
		"Name or list that folder whole only: a place's folder is UserFolder(name) or SpaceFolder(name), "+
			"whether a path is in one InUserFolder or InSpaceFolder, never this with a name joined to it or compared with a part of a path.")
}

// The users' folder, spaces/~ (a user's spaces/~/<name>), is spelled in
// place.go alone, in all of the Go code but its tests, the packages below
// the wiki and wikitest too: anywhere else a string that holds "spaces/~"
// is a path or a pattern put together outside the one rule (UserFolder,
// InUserFolder, AddressedFolder …), which a change of the layout would
// miss, as the users' folders once moved from spaces/~<name>/ to
// spaces/~/<name>/. A comment says it as it likes; a log line, an error or
// a tool's answer is put together with UserFolder("<name>").
func TestTheUsersFolderIsSpelledInOnePlace(t *testing.T) {
	fset := token.NewFileSet()
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") || p == filepath.FromSlash(placeFile[0]) {
			return err
		}
		f, err := parser.ParseFile(fset, p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && strings.Contains(lit.Value, place.SpacesDir+"/~") {
				t.Errorf("%s: %s spells the users' folder. Ask place.go: UserFolder(name) for a user's folder, InUserFolder(path) "+
					"for whether a path is in one, AddressedFolder(name) for the folder an address names (~alice); a pattern goes in place.go.",
					fset.Position(lit.Pos()), lit.Value)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Which kind a place is (a user's, a group's, everyone's, no one's, a
// task's) and whose, is asked in place.go, membership.go and placewords.go
// (kindFiles): elsewhere, in access.go too, the place answers (Shared,
// Personal, ForMembers, Own, Sees, Theirs, Within, Folder, Home, Uploads …)
// or a function of placewords.go says it in words or marks, so in the Go
// code a place's kind is read in those three files alone
// (what tells kinds apart without a place, a path's first folder, a task's
// owner or a link's ?from=, isn't seen here, nor are the templates and the
// browser's code, which draw the marks themselves). Nor is a place made
// elsewhere with its fields:
// one comes from PlaceOf, PlaceAt, OwnerPlace, PlaceOfTask or Everyone(), and
// place{} is no one's. A place made is told by its type, however that is
// written: a literal with elements of place (place{OfSpace, g},
// Place{Kind: 2}, &Place{…}, the {…} of a []Place, a [n]Place or a
// map[k]place, a literal of another name of the type), or of a type made
// of the same fields (type loc place, struct{kind PlaceKind; name string}),
// and any conversion to place or *place. Not seen: a literal of a type
// parameter whose constraint is such a struct, a variable of an unnamed
// struct of those fields that is filled field by field and handed on as a
// place (no literal, no conversion), and memory written through package
// unsafe.
//
// What a place says of whose it is, under names of its own (Author,
// ListsOwner, IndexName; MarkedAs, PlaceName and NewFrom of placewords.go,
// the last read back by its "group:" where a new page is offered), is for
// what each was written for, not a way back to the kind: every use outside
// those files is listed, function by function, so a new one is looked at
// when it is added.
func TestAPlacesKindIsNamedInOnePlace(t *testing.T) {
	s := readSource(t)
	placeType := s.lookup("Place").Type()
	isPlace := func(t types.Type) bool { // a place, a pointer to one, or a type of its fields
		if t == nil {
			return false
		}
		if p, ok := types.Unalias(t).(*types.Pointer); ok {
			t = p.Elem()
		}
		return types.Identical(types.Unalias(t).Underlying(), placeType.Underlying())
	}
	found := s.outside(kindFiles, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			return len(x.Elts) > 0 && isPlace(s.info.Types[x].Type)
		case *ast.CallExpr:
			fun := s.info.Types[x.Fun]
			return fun.IsType() && isPlace(fun.Type)
		}
		return s.named(n, "OfUser", "OfSpace", "OfEveryone", "OfNoOne", "OfTask") || s.of(n, "Place", "Kind", "Name", "User", "Group")
	})
	holdTo(t, kindFiles, found, map[string]int{}, "a place's kind (OfUser, OfSpace …, p.Kind), whose it is (p.Name, p.User(), p.Group()), or a place made with its fields (Place{…}, Place(…))",
		"Ask the place what the code wants to know (Shared, Personal, ForMembers, Own, Sees, Theirs, Within, Folder, Home, Uploads); "+
			"what no method answers yet becomes a method of place in package place (or, where it takes who asks, in membership.go), and what says a place in words or marks a function in placewords.go, "+
			"never a switch on its kind elsewhere. A place comes from PlaceOf, PlaceAt, OwnerPlace, PlaceOfTask or Everyone().")

	whose := map[string]int{
		"internal/pages/merge.go commitUnknown":               1, // Author: whose a draft found uncommitted is, for its commit
		"internal/pages/pageopsedit.go LinkNewTarget":         1, // NewFrom: the place a link's new page is offered from
		"internal/web/render.go Server.missingLink":           1, // NewFrom: the same, in the link to a page that isn't there
		"internal/search/retrieval.go AcceptsWhere":           1, // PlaceName: the place search's in: names
		"internal/search/searchindex.go IndexCache.PlacePath": 1, // IndexName: where a group's index files are kept
		"internal/web/pagemenuweb.go Server.apiPagesList":     1, // MarkedAs: the page list's marks
		"internal/web/editweb.go Server.newPageOfferOf":       1, // MarkedAs: the group whose page the new one will be
		"internal/web/editweb.go Server.sharedNewHref":        1, // NewFrom: the place the shared page is made instead of, in its editor's address
		"internal/web/routes.go Server.frameOf":               1, // MarkedAs: the page frame's marks
		"internal/web/views.go Server.pageMenu":               1, // MarkedAs: the page menu's group, for Discuss…
	}
	found = s.outside(kindFiles, func(n ast.Node) bool {
		return s.named(n, "MarkedAs", "PlaceName", "NewFrom") || s.of(n, "Place", "Author", "ListsOwner", "IndexName")
	})
	holdTo(t, kindFiles, found, whose, "whose a place is, under a name of its own (Place.Author, ListsOwner, IndexName, MarkedAs, PlaceName, NewFrom)",
		"Each answers for what it was written for: ask the place what the code wants to know (Personal, ForMembers, Sees, Own …), "+
			"or give place a method in package place that answers it; never read whose a place is from one of these to tell its kind.")
}

// Who is in a place is one question, member in membership.go, which
// answers for an asker and is where a connection's limits are applied;
// sees, own, theirs, CanSee, CanSeeTask and CanSeeList ask it, and so do
// the places an asker is in (SpacePlaces) and a place's people (PlaceSeers,
// Losers, ListMembers). Who is in a group is another: the settings' fact
// about people, asked by a name (MemberOf, GroupsOf, groupIn,
// GroupMembers, DirectMembers, and OwnerOf for who owns it), which knows no connection: counted wherever it is asked
// outside membership.go (in place.go, access.go and placewords.go too). An
// asker's groups by their names are counted outside the access files. Each
// has its own list.
//
// The settings' fact, people: left for what is about the people of a group
// as the settings have them (the Groups page and the zonewiki group
// commands, which read the settings handed to them, not the ones in effect
// that a place asks; a group's people in words), never for whether an
// asker sees a page, a task or a list. The Groups page shows its own parts
// by it (a group's people and its link to the pages, to who is in the
// group), to the person signed in, by a session: no connection's token
// reaches it.
// TestWhatIsTheirsIsAskedInOnePlace (asker_test.go) holds the narrower rule
// with fewer exceptions: the settings are asked with an asker's name only
// in the lines it lists.
//
// The groups of an asker by their names (SpacesFor, and SpacesWritten and
// NewListSpaces, which narrow it to where they write; inSpace, which nothing
// outside the access files asks any more): the access code's own answer,
// with the connection's limits, so no way round them; listed because a name is all
// that a form's choices, a menu or a connection's grant can show, and
// outside the access code a place isn't asked whose it is. What turns such
// a name back into a place (a folder, a task owner) asks for the places
// instead (SpacePlaces, PlaceAt, Store.Owners).
func TestMembershipIsAskedInOnePlace(t *testing.T) {
	people := map[string]int{
		"internal/spaces/settingsedit.go GroupLine":    1, // a group in a line, of the settings handed in: zonewiki group list, the Groups page's message after a change
		"internal/spaces/settingsedit.go LeftGroup":    2, // who a change to a group takes out: between the settings before and after
		"internal/web/groupsweb.go Server.groupLinks":  4, // the Groups page: each group's people (those its line names too), and whether the person in the browser is one, as the settings in effect have it
		"internal/web/groupsweb.go Server.groupsDone":  3, // the Groups page's messages: to who is in the group or owns it by the settings in effect, and who of those named left it
		"internal/web/groupsweb.go Server.groupsRoute": 1, // the same, after leaving: no longer in it by the settings in effect
		"internal/web/groupsweb.go Server.showGroups":  2, // the Groups page: the groups of the person in the browser first, and those they own, by the settings in effect
		"internal/people/users.go Settings.MemberOf":   1, // the same
		"internal/access/users.go ManagesGroup":        1, // who may say who is in a group: its owners and the admins
	}
	names := map[string]int{
		"internal/web/importsweb.go Server.showImport":        1, // Import pages' form: the spaces it offers, those written in
		"internal/web/oauth.go Server.reachableSpaces":        1, // the spaces a connection can be given: a grant keeps their names
		"internal/web/listsweb.go Server.newListPlaces":       1, // New list…'s For: the spaces a list may be made in
		"internal/web/routes.go Server.pageRoutes":            1, // New page's form: the spaces it offers, those written in
		"internal/web/taskspageweb.go Server.tasksPageViewOf": 1, // a list's Who sees it… and Make shared…: the spaces written in
		"internal/news/tell.go Tellables":                     1, // Tell…'s menu names the groups
		"internal/web/views.go Server.page":                   1, // every page's layout: search's Where menu
	}
	s := readSource(t)
	found := s.outside(membershipFile, func(n ast.Node) bool {
		return s.of(n, "Settings", "MemberOf", "GroupsOf", "groupIn", "GroupMembers", "DirectMembers", "OwnerOf")
	})
	holdTo(t, membershipFile, found, people, "who is in a group or owns it, asked of the settings (MemberOf, GroupsOf, groupIn, GroupMembers, DirectMembers, OwnerOf)",
		"Ask the place: Sees(PlaceOf(slug), user), CanSee, CanSeeTask or CanSeeList for what an asker sees, PlaceSeers(place) or ListMembers "+
			"for a place's people; what is missing is a function in membership.go, which takes the asker (never the settings with an asker's name).")
	found = s.outside(accessFiles, func(n ast.Node) bool { return s.named(n, "inSpace", "SpacesFor", "SpacesWritten", "NewListSpaces") })
	holdTo(t, accessFiles, found, names, "an asker's groups by their names (SpacesFor, inSpace, and SpacesWritten and NewListSpaces built on it)",
		"Ask the place whether the asker sees it (PlaceAt(folder), OwnerPlace(owner), PlaceOf(slug), then Sees), "+
			"and SpacePlaces(user) for the places to list or whose folders are wanted; SpacesFor is for a name that is shown.")
}

// Whether a page is not for sharing is asked with who sees it, as one
// question of one set of settings: in Pages.ShownTo alone, which every door
// goes through. Asked beside CanSee, CanFind or the past's, each of the
// settings of its moment, a page that the settings before and after a swap
// both hide could be shown in between.
func TestNoshareIsAskedWithWhoSees(t *testing.T) {
	today := map[string]int{
		"internal/pages/pages.go IsNoshare":                 1, // noshareIn of the settings in effect, for tests: no door asks it
		"internal/pages/pages.go ShownTo":                   1, // the one question
		"internal/pages/pages.go noshareIn":                 3, // its folders and its tags
		"internal/pages/pages.go inNoshareFolder":           1, // its folders
		"internal/people/configfile.go parseNoshareSetting": 2, // the setting read
		"internal/people/configfile.go SettingsChange":      4, // the log's line of what changed
	}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		x, ok := n.(*ast.SelectorExpr)
		return ok && slices.Contains([]string{"IsNoshare", "noshareIn", "inNoshareFolder", "NoshareFolder", "NoshareTags"}, x.Sel.Name)
	})
	holdTo(t, []string{"ShownTo (pages.go)"}, found, today, "whether a page is not for sharing (IsNoshare, noshareIn, inNoshareFolder, and the settings' NoshareFolder and NoshareTags)",
		"Ask HiddenPage, or Pages.ShownTo with the door's own question of who sees the page.")
}

// Settings are never changed once they are in effect: who is in what is
// worked out once for each set (Settings.people, membership.go), and it
// checks only that the settings, their users map, groups of groups and
// spaces' files are the ones it was made of. A user's role, a disabled
// flag or a group flipped in place on the settings in effect would be
// answered from before, so who left a space would still be among its
// people. Counted wherever a write (=, ++, delete, clear) reaches a field
// of a User that decides who is in what (Disabled, Pending, Role, Groups,
// In) or a field of the settings that holds them (Users, Includes, Owners,
// partOf, spaces, memo), straight or through an index; listed are the
// functions that write settings not yet in effect: those being read, and
// a copy made with its own memo (WithSpaceBook, WithUsers; signedIn writes
// into its copy's own users map). Each use of WithSpaceBook or WithUsers is
// counted too, on a list of its own so that a write can't be traded for
// one: a call, a method value or a method expression (f := s.WithUsers), so
// that the copies with other spaces or users are made where they are today
// alone; an interface that declares either method, which would reach
// Settings' without naming it; and settings written out (Settings{…}), a
// copy with other users made without either. Not seen: a write
// through a variable that was handed the map or slice itself
// (m := s.Users; m[n] = u), or through package unsafe or reflect.
func TestSettingsAreNotChangedOnceMade(t *testing.T) {
	today := map[string]int{
		"internal/people/configfile.go LoadSettings":           2, // settings being read: their users, groups and owners
		"internal/people/configfile.go Settings.WithSpaceBook": 1, // a copy with other spaces' files and its own memo
		"internal/people/configfile.go Settings.WithUsers":     1, // a copy with other users and its own memo
		"internal/people/membership.go Settings.People":        1, // the memo itself: what is worked out, kept
		"internal/people/users.go Settings.JoinGroups":         3, // each user's groups and the groups of groups, worked out as the settings are read (LoadSettings)
		"internal/shared/watchfile.go SignedIn":                2, // a copy (WithUsers) with a user who may sign in, in its own users map
	}
	copiesToday := map[string]int{
		"internal/store/config.go SettingsAt":             1, // WithSpaceBook: the spaces' files read with the settings, before Zonewiki starts on them (LoadConfig) or the format reads them
		"internal/store/configfile.go Store.WithSpacesOf": 1, // WithSpaceBook: the spaces' files, and which spaces are going, read again with the settings of a start, a reload or a deletion for good, before they are in effect
		"internal/store/configfile.go Store.PutInEffect":  1, // WithSpaceBook: a copy of the settings with their own spaces' files, so that no set is in effect twice
		"internal/shared/watchfile.go SignedIn":           1, // WithUsers: a copy with a user who may sign in
		"internal/people/configfile.go LoadSettings":      1, // Settings{…}: the settings a file makes, with their own memo
		"internal/spaces/settingsedit.go SettingsOf":      1, // Settings{}: empty settings, where the text has an error
	}
	s := readSource(t)
	settings := s.people.Scope().Lookup("Settings").Type()
	writes := func(target ast.Expr) bool {
		for e := target; e != nil; {
			switch x := e.(type) {
			case *ast.SelectorExpr:
				if s.of(x, "User", "Disabled", "Pending", "Role", "Groups", "In") ||
					s.of(x, "Settings", "Users", "Includes", "Owners", "partOf", "spaces", "memo") {
					return s.info.Selections[x] != nil
				}
				e = x.X
			case *ast.IndexExpr:
				e = x.X
			case *ast.ParenExpr:
				e = x.X
			case *ast.StarExpr:
				e = x.X
			default:
				e = nil
			}
		}
		return false
	}
	found := s.outside(nil, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.AssignStmt:
			return slices.ContainsFunc(x.Lhs, writes)
		case *ast.IncDecStmt:
			return writes(x.X)
		case *ast.CallExpr:
			id, ok := x.Fun.(*ast.Ident)
			_, builtin := s.info.Uses[id].(*types.Builtin)
			return ok && builtin && (id.Name == "delete" || id.Name == "clear") && len(x.Args) > 0 && writes(x.Args[0])
		}
		return false
	})
	instead := "Make new settings (LoadSettings, or a copy with its own memo where one is made today: WithSpaceBook, WithUsers) and put them in effect " +
		"(PutInEffect); never change the users, groups or spaces of settings in effect, which Settings.people would answer from before."
	holdTo(t, []string{"no file"}, found, today, "a write to what decides who is in what, on settings that may be in effect", instead)
	copies := s.outside(nil, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			return s.of(x, "Settings", "WithSpaceBook", "WithUsers")
		case *ast.CompositeLit:
			// &Settings{…} left out inside a list or map ([]*Settings{{…}}) has the pointer's type
			return types.Identical(s.info.TypeOf(x), settings) || types.Identical(s.info.TypeOf(x), types.NewPointer(settings))
		case *ast.InterfaceType:
			return slices.ContainsFunc(x.Methods.List, func(f *ast.Field) bool {
				return slices.ContainsFunc(f.Names, func(id *ast.Ident) bool { return id.Name == "WithSpaceBook" || id.Name == "WithUsers" })
			})
		}
		return false
	})
	holdTo(t, []string{"no file"}, copies, copiesToday, "a copy of the settings with other spaces or users (WithSpaceBook, WithUsers: a call, a method value or expression, or an interface declaring one; or settings written out, Settings{…})", instead)
}

// What a connection was given less than its user sees (Asker.NoPrivate,
// Asker.OnlySpaces: HasPrivate, HasSpace, Narrowed) decides in one function,
// limitReaches, which Member, the question every door asks about who is in
// a place, and AdminAt, an admin's at a space, ask: read
// anywhere else, a limit holds at that door and not at the next. Counted in
// every file, membership.go too: a call of HasPrivate, HasSpace, Narrowed or
// WithSpaces and a read of NoPrivate or OnlySpaces on anything that isn't
// one of this package's own types (a grant's less has fields of those names:
// what a connection was given, kept as data in grants.go and shown and
// chosen in oauth.go and on the Assistants page, none of which decides who
// sees what), and those fields set in an asker written out. Not seen:
// Asker.Spaces, which says nothing without OnlySpaces, a limit read in
// go/internal/ (the asker's own package), and code that decides by a
// function that asks here (LacksPrivate, HasPrivate). One read asks only
// whether there is a limit, not what it reaches: UnwatchKey, where a person
// takes away any watch already in their own watch file and a connection
// given less only one it may name (NameFor, so member decides which).
func TestAConnectionsLimitsDecideInOnePlace(t *testing.T) {
	today := map[string]int{
		"internal/access/membership.go limitReaches":   2, // the one place they decide (for Member and AdminAt): HasPrivate for a user's place, HasSpace for the main space's and a made one's
		"internal/access/membership.go EveryReaderAsk": 1, // WithSpaces(nil): makes an asker of no space but the personal one to ask as, for what every reader sees
		"internal/news/watch.go UnwatchKey":            1, // Narrowed: that there is a limit at all, then WatchKey (NameFor) for what it reaches; for ending a watch alone
		"internal/access/grants.go Less.Asker":         2, // makes a connection's asker from its grant: NoPrivate set, WithSpaces
	}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if !slices.Contains([]string{"HasPrivate", "HasSpace", "Narrowed", "WithSpaces", "NoPrivate", "OnlySpaces"}, x.Sel.Name) {
				return false
			}
			if sel := s.info.Selections[x]; sel != nil && s.own(sel.Obj().Pkg()) {
				return false // a field of one of the package's own types: a grant's
			}
			id, _ := x.X.(*ast.Ident)
			_, imported := s.info.Uses[id].(*types.PkgName)
			return !imported
		case *ast.CompositeLit:
			if !s.named(s.bare(x.Type), "Asker") && !s.imported(x.Type, "zonewiki/internal/asker", "Asker") {
				return false
			}
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok && (key.Name == "NoPrivate" || key.Name == "OnlySpaces") {
						return true
					}
				}
			}
		}
		return false
	})
	holdTo(t, []string{"limitReaches (membership.go)"}, found, today, "what a connection was given less (HasPrivate, HasSpace, Narrowed, NoPrivate, OnlySpaces, WithSpaces)",
		"Ask of the place: Own or Sees for one thing, HasPrivate or LacksPrivate for the asker's own private place, "+
			"SpacePlaces or SpacesFor for their spaces; a limit is applied in limitReaches (for Member and AdminAt) and nowhere else.")
}

// A typed name is judged for its asker (design 6e-probe): outside the
// access layer, the store is asked of a page's or folder's name
// (Access.PageNamed, SafePath, PagePathKey, FolderUse; Pages.PageThere,
// PageLog; Shared.PageVersion, PageInStore; storage.Exists) only where no asker is at hand and nothing is
// shown by the answer alone (a listing, Changes, an idle draft, a hidden
// page), or after the name gate (NameFor) or CanSee/CanWrite of the name
// said the asker sees it, in the same function. Today's other callers are
// listed, each with its count and why; doors go through NameFor (parts B
// and C shorten the list). A new caller asks NameFor first, or is listed
// here with why it may skip it.
func TestANameIsJudgedForItsAsker(t *testing.T) {
	today := map[string]int{
		"internal/content/changes.go ChangeItems":                 1, // no asker: a file of a commit Changes lists, shown only to who sees it
		"internal/content/idledrafts.go commitIfIdle":             1, // no asker: an idle draft's own rel, committed for its writer
		"internal/news/watch.go changesSince":                     1, // a watched page's row: the caller lists only what the user sees (WatchedItems, CanSee)
		"internal/pages/merge.go MayCommit":                       1, // an uncommitted file's rel from the store's own list, not a typed name
		"internal/pages/merge.go EditorRead":                      1, // the editor's page, which its door judged (part B)
		"internal/pages/merge.go savesItsPage":                    1, // compares the path EditorRead took: nothing newly asked
		"internal/pages/pageops.go EnsurePrivateHome":             1, // the user's own home, its name made from theirs
		"internal/pages/pageops.go RefuseNotWritable":             1, // after ReadOnly (CanSee) of the same name
		"internal/pages/pageops.go WritablePage":                  2, // after CanWrite of the same name
		"internal/pages/pageops.go makeHomeIn":                    2, // after SafeSlug; whose home and whether user may make it its callers ask (the start's is Zonewiki's own)
		"internal/pages/pageopsedit.go RestoreDeletedOp":          1, // after CanWrite of the same name
		"internal/pages/pageopsedit.go RestorePageOp":             2, // after CanWrite of the same name
		"internal/pages/pageopsedit.go pageToWrite":               1, // after nameRefusal and CanWrite of the same name
		"internal/pages/pageopsedit.go pointIntoSpaceIn":          2, // a link on a moved page, after PlaceOf(link).Shared(): the main space, which every reader sees
		"internal/pages/pageopsimport.go importHome":              1, // the home of a folder checkImportFolder judged (nameRefusal)
		"internal/pages/pageopsrename.go CheckRename":             1, // asked only once CheckTarget's nameRefusal let the name pass (err == nil)
		"internal/pages/emptiedspace.go EmptiedSpace":             1, // the home of the asker's own private space (OwnPrivateTop), its name the layout's
		"internal/pages/pageopsrename.go folderMoveTarget":        3, // after ReadOnly or CanWrite of the same name, the target folder gated by checkFolderPages
		"internal/pages/pages.go noshareIn":                       1, // no asker: whether a name carries a noshare tag, shown by nothing alone
		"internal/pages/quicknotes.go MoveQuicknote":              1, // after CheckQuicknoteMove's CheckTarget (nameRefusal) let the new name pass
		"internal/pages/quicknotes.go appendAsked":                2, // after CanWrite of the same name
		"internal/pages/quicknotes.go freeNoteName":               2, // after CanWrite of the same name
		"internal/spaces/spaceops.go MakeGroupHomeOp":             1, // after CanWrite of the same name
		"internal/mcp/mcpargs.go Tools.hostFile":                  2, // a page's file shown, of a slug its caller took through the gate (mcpPageSlug or pageName: NameFor)
		"internal/mcp/mcpargs.go Tools.mcpPageSlug":               1, // part C: PageNamed before CanSee
		"internal/mcp/mcpguides.go Tools.checkGuides":             1, // after ReadOnly (CanSee) of the same name
		"internal/mcp/mcptools.go Tools.history":                  1, // after pageLog of the same name
		"internal/mcp/mcpwrite.go Tools.restorePage":              2, // part C: the MCP doors
		"internal/web/editweb.go Server.apiPageHash":              1, // its editor read (OtherAuthor), after refuseNamed and refusePage of the same name
		"internal/web/editweb.go Server.frameEditor":              1, // the editor readEditAsked opened, after its refuseNamed
		"internal/web/history.go Server.diffUncommitted":          1, // after refuseFound (CanSee) of the same name
		"internal/web/history.go Server.historyView":              1, // after refusePast (CanSee) of the same name
		"internal/web/history.go Server.versionArg":               3, // after refusePast (CanSee) of the same name
		"internal/web/routes.go Server.viewPage":                  1, // after refuseNamed (NameFor) of the same name
		"internal/web/linkcards.go Server.pageCard":               1, // the page apiPagePreview read, after its NameFor and HiddenPage of the same name
		"internal/web/views.go Server.outlinks":                   2, // the view's Links to: targets of a page the user reads, each shown only where they see it
		"internal/mcp/mcpfiles.go Tools.uploadTaskRef":            1, // part C: the MCP doors
		"internal/mcp/mcptools.go Tools.pageLog":                  2, // after pageOrSeenSlug (NameFor) of the same name
		"internal/mcp/mcptools.go Tools.versionOf":                1, // part C: the MCP doors
		"internal/news/mentions.go MentionsFor":                   1, // after CanSee of the same name
		"internal/news/watch.go WatchKey":                         1, // after NameFor of the same name
		"internal/news/watch.go newsIn":                           1, // a page newsKnown gave, after CanSee of it (hasNews)
		"internal/pages/deletedpages.go DeletedVersion":           1, // its callers judged the name first (RestoreDeletedOp: CanWrite; the web's revision: versionArg's refusePast)
		"internal/pages/pageops.go KeepPending":                   1, // a path a write's step took after its own gate, not a typed name
		"internal/pages/pageopsedit.go linkingPlace":              1, // the page linked from, after CanSee of the same name
		"internal/pages/pageopsedit.go LinkSharedTarget":          2, // after CanWrite of the same name
		"internal/pages/pageopsedit.go RelinkOp":                  1, // after NameFor of the same name
		"internal/pages/pageopsedit.go pageTaken":                 1, // a write's target its callers judged first (CheckRename's nameRefusal, RestoreDeletedOp's CanWrite, the import's and move's checks)
		"internal/pages/pageopsimport.go checkImportFolder":       1, // after nameRefusal and CanWrite of the same folder
		"internal/pages/pages.go PageFromInput":                   1, // after NameFor of the same name
		"internal/shared/pagereads.go PageInStore":                1, // the store's own ask, which this guard counts at its callers
		"internal/spaces/spacemoves.go pageThere":                 1, // ShareTargets' targets, after NameFor and CanWrite
		"internal/spaces/spaceops.go guidePulledPages":            1, // no asker: the guide's own pages, shown by nothing alone
		"internal/spaces/spaceops.go spaceFolderHolds":            1, // a new space's name: names are the wiki's, unique whoever asks (making one named as another is refused)
		"internal/web/gettingstartedweb.go Server.gettingStarted": 1, // the examples' index, a page of the main space every reader sees
		"internal/web/history.go Server.diffView":                 1, // after versionArg (refusePast) of the same page
		"internal/web/history.go Server.historyOf":                1, // its callers' page, after their refusePast
		"internal/web/history.go Server.pageThere":                1, // its callers' page, after their gate (refuseNamed, refusePage, CanWrite)
		"internal/web/history.go Server.restoreArg":               1, // after refuseNamed of the same name
		"internal/web/pagemenuweb.go Server.appendAsk":            1, // after CanWrite of the same name
		"internal/web/pagemenuweb.go Server.linkFrom":             1, // after CanWrite of the same name
		"internal/web/privateweb.go Server.groupRoute":            1, // a group's home, after Sees of its place
		"internal/web/privateweb.go Server.privateRoute":          1, // the asker's own home, after Writes of its place
		"internal/web/views.go Server.buildBreadcrumb":            1, // the page shown, after its door's gate
		"internal/mcp/mcptools.go Tools.mcpPageLinks":             1, // the page read_page shows, after namedPage (NameFor) of the same name
		"internal/mcp/mcpwrite.go Tools.writePage":                1, // after mcpPageSlug or newSlug (NameFor, then CanWrite) of the same name
	}
	s := readSource(t)
	var inAccess []string
	for name := range s.files {
		if strings.HasPrefix(name, "internal/access/") {
			inAccess = append(inAccess, name)
		}
	}
	asks := map[string][]string{ // every store ask of a name the probe sees, by the package that has it
		"zonewiki/internal/access":  {"PageNamed", "SafePath", "PagePathKey", "FolderUse"},
		"zonewiki/internal/pages":   {"PageThere", "PageLog"},
		"zonewiki/internal/shared":  {"PageVersion", "PageInStore"},
		"zonewiki/internal/storage": {"Exists"},
	}
	found := s.outside(inAccess, func(n ast.Node) bool {
		x, ok := n.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		fn, _ := s.info.Uses[x.Sel].(*types.Func)
		if sel := s.info.Selections[x]; sel != nil && sel.Kind() != types.MethodVal {
			return false
		}
		return fn != nil && fn.Pkg() != nil && slices.Contains(asks[fn.Pkg().Path()], x.Sel.Name)
	})
	holdTo(t, inAccess[:0], found, today, "the store asked of a typed name (PageNamed, SafePath, PagePathKey, FolderUse, PageThere, PageLog, PageVersion, PageInStore, storage.Exists)",
		"Ask access.NameFor(user, slug) first and go on only on NameKept (pages: nameRefusal turns its answer into a write's refusal); "+
			"a caller with no asker that shows nothing by the answer alone is listed in today with why.")
}

// What a place is, and where it is kept, doesn't depend on who asks: place.go
// answers for a path, an owner or a place alone, and who is in a place
// (membership.go) and who may see or change what is kept there (access.go)
// are asked with an asker, in those files. So nothing in place.go names an
// asker: not the type, not AsUser, not a question of place that takes one
// (member, sees, own, theirs, writes), nor package asker's own names for
// the type and a user's asker (asker.Asker, asker.User), which package
// people's place.go would write where the wiki's names aren't at hand. Not seen: an asker that comes from a
// function's result and is handed on without its type being written.
func TestAPlaceIsWhatItIsWhoeverAsks(t *testing.T) {
	s := readSource(t)
	for _, name := range placeFile {
		ast.Inspect(s.files[name], func(n ast.Node) bool {
			e, _ := n.(ast.Expr)
			if n != nil && (s.named(n, "Asker", "AsUser") || s.of(n, "Access", "Member", "Sees", "Own", "Theirs", "Writes") ||
				e != nil && s.imported(e, "zonewiki/internal/asker", "Asker", "User")) {
				t.Errorf("%s: %s names who asks. What a place is doesn't depend on that: "+
					"who is in a place goes in membership.go, who may see or change what is kept there in access.go.", s.fset.Position(n.Pos()), name)
			}
			return true
		})
	}
}

// What decides who is in what is package people's, and the wiki alone asks
// it: the wiki narrows an asker first (SettingsUnder, UnderBoth, member), and
// a door above it that asked people directly (s.MembersIn(p),
// list.UserIn(s, name), the space book's lookups) would answer past what a
// connection was given less and past the set its request was let in under.
// So the names peopleWikiOnly lists, by their type ("" for a name at the
// package's top: a function, constant or variable), are used in the wiki
// and in package people alone: a use anywhere else in the source read (the
// web, the tools, package main, any other package of go/internal/, its
// tests aside) fails, a call, a method value or a method expression alike,
// and so does an interface declared outside the wiki that declares a method
// of the list's name, which would reach it without naming the type (in
// package people, unless that interface's method is listed itself). Every
// exported name of package people, at its top or a method of any of its
// types, is on peopleWikiOnly or on peopleForAnyone with the reason anyone
// may use it: a new one on neither fails, until someone has decided which.
// Every name either lists is looked up in package people: one that isn't
// there (renamed, moved) fails rather than pass whatever the source says.
// Not seen: a use through package reflect, and the wiki's own exported
// names that hand one of these on (a wrapper the wiki exports is the
// wiki's to answer for).
var peopleWikiOnly = map[string][]string{
	"": {"MembershipAs", "AsMember", "AsOwner", "AsReader", "AsEndedOwner", "ListOf", "LoadSpaceBook",
		"PeopleMoved", "NewPeopleChange", "UsersWhere", "PeopleWhere", "ReadSpace", "ParseSpace", "ReadPrivateSpace", "ParsePrivateSpace", "KeepLists", "EndedSaid", "NotIn"},
	"Settings": {"MembersIn", "WithinIn", "ClosedIn", "TasksClosed", "ReadByNoOne", "SpaceGoneIn",
		"People", "Spaces", "WithSpaceBook", "WithUsers", "SameFile", "ReadFrom", "JoinGroups"},
	"MemberList":     {"MembershipIn", "RoleIn", "UserIn", "Entries", "Archived", "Closed"},
	"MemberEntry":    {"Role", "Anyone", "Fact", "Word"},
	"Membership":     {"In", "Owns", "Writes"},
	"PeopleOf":       {"In", "Writers", "Owners"},
	"settingsPeople": {"Kept", "Listed", "Place"},
	"spaceBook": {"Space", "Names", "Key", "PrivateKept", "PrivateSpace", "SpacesNaming", "PrivateNames", "PrivateKeptNames", "PrivateOwners", "PrivateFiles",
		"PrivateIn", "PrivateUnread", "Unreadable", "MadeUnread", "KeptLists", "OfGroup", "MainKept", "ByName", "WithGoing", "Going"},
}

// peopleForAnyone: the exported names of package people that any package
// may use, "Type.Method" or a name at the top, each with why it doesn't
// decide who is in what past the wiki.
var peopleForAnyone = map[string]string{
	// The types: naming one decides nothing; what answers is a method or function listed.
	"Settings":     "the settings' type, which the wiki aliases; who is in what is asked of it through the methods listed",
	"User":         "one user's account as the file sets it",
	"Space":        "a space's file as read; reading one is wiki-only (ReadSpace, ParseSpace, ReadPrivateSpace)",
	"SpaceEntry":   "one written entry of a space's file: a word, not an answer to who is in it",
	"SpaceRole":    "what an entry's word says (reads, writes, owns), not who has it",
	"MemberList":   "the type of a place's list; its methods and ListOf are wiki-only",
	"MemberEntry":  "the type of a list's entry; its methods are wiki-only",
	"Membership":   "the type of how one is in a place; its values and methods are wiki-only",
	"PeopleOf":     "the type of a place's people; its methods and PeopleWhere are wiki-only",
	"SpaceEdit":    "a change of a space's file as written, with its log line",
	"SpaceLogLine": "a line of the spaces' log as written",
	// What a word or a file says, with no settings asked.
	"SpaceEntry.String":   "an entry written back as its word",
	"SpaceRole.String":    "a role's word",
	"SpaceLogLine.Diff":   "the entries added and removed between two written lists",
	"SpaceReads":          "the role word reads",
	"SpaceWrites":         "the role word writes",
	"SpaceOwns":           "the role word owns",
	"ParseSpaceEntry":     "a word read as an entry, no settings asked",
	"MainFirstList":       "the main space's first list as written, a fresh copy each call",
	"SpaceKeys":           "the keys a space's file may set",
	"SpaceFileName":       "a space's file as a message names it",
	"SpaceFilesDir":       "the folder of the spaces' files",
	"SpacesLogName":       "the spaces' log's file name",
	"ListSpaceFiles":      "the names in the folder of the spaces' files, none read",
	"SpaceFileEmpty":      "whether a file on disk is empty",
	"SpaceTitleBad":       "whether a title is a title",
	"DefaultTitle":        "the title a space has where its file sets none",
	"MainSpaceTitle":      "the main space's title where its file sets none",
	"EndedPrivate":        "a word of a space's file",
	"EndedErased":         "a word of a space's file",
	"SpaceRepoKey":        "a key of a space's file",
	"SpacesChange":        "which spaces' files changed between two books, for the log; who is in them is not asked",
	"MsgSpaceEntryBad":    "a message's catalog entry",
	"MsgSpaceEntryTwice":  "a message's catalog entry",
	"MsgSpaceFileBroken":  "a message's catalog entry",
	"MsgSpaceFileEmpty":   "a message's catalog entry",
	"MsgSpaceNoFile":      "a message's catalog entry",
	"MsgGroupNameInvalid": "a message's catalog entry",
	"MsgGroupNameRule":    "a message's catalog entry",
	// Groups: who is in a group (not a place) is held by TestMembershipIsAskedInOnePlace where it says so.
	"Settings.MemberOf":      "who is in a group; its uses are counted by TestMembershipIsAskedInOnePlace",
	"Settings.GroupsOf":      "a user's groups; its uses are counted by TestMembershipIsAskedInOnePlace",
	"Settings.GroupMembers":  "a group's members; its uses are counted by TestMembershipIsAskedInOnePlace",
	"Settings.DirectMembers": "the names a group's line writes; its uses are counted by TestMembershipIsAskedInOnePlace",
	"Settings.OwnerOf":       "who owns a group (says who is in it); its uses are counted by TestMembershipIsAskedInOnePlace",
	"Settings.Groups":        "the groups' names, as zonewiki group list prints them",
	"Settings.IsAdmin":       "the user's role is admin: the settings' own word, which the web asks for its admin pages",
	"Settings.HasAdmin":      "the settings have an admin at all",
	"KeepsAdmin":             "a change of the settings leaves an admin",
	"ParseGroups":            "the groups a value names, no settings asked",
	"ParseNames":             "the users a value names, no settings asked",
	"GroupNameKept":          "a name no group may have",
	"GroupNameWhy":           "why a word is no group's name",
	"NoGroupsName":           "a word means no groups",
	"NoGroupsWord":           "the word for no groups",
	// Accounts, sign-in and tasks' assignees: about one user, not who is in a place.
	"Settings.AuthOn":          "sign-in is on",
	"Settings.Names":           "a key is a place the settings have (a space, a user's private space or folder): that it exists, not who is in it; what a commit message's word is judged by on both sides",
	"Settings.Authenticate":    "a login checked against its user's password",
	"Settings.UserByEmail":     "the account a confirmed mail address names, at the login and sign-up",
	"Settings.SharedAccount":   "an account is shared (no password change)",
	"Settings.Assignable":      "a task may be given to the name",
	"Settings.NotAssignable":   "why a task may not be given to the name",
	"Settings.AssignableUsers": "the names a task may be given to, the task form's list",
	"Settings.CanBeTold":       "an account can be told (not disabled or pending)",
	"Settings.MailChoices":     "the mails a user may choose",
	"Settings.MayViewerDigest": "a viewer may get the digest",
	"Settings.UploadLimit":     "the largest upload",
	"Settings.LoadsFrom":       "a host pages may load from",
	"RoleAdmin":                "a role's word",
	"RoleEditor":               "a role's word",
	"RoleViewer":               "a role's word",
	"Roles":                    "the roles in the users' page's order",
	"WithArticle":              "a role with its article",
	"ReservedNameMsg":          "why a name can't be a user's",
	"NewUserNameRefused":       "whether a new user may be called so",
	"UserNameKept":             "a name no new user may have",
	"VisitorAuthor":            "who a visitor's commits are by",
	"ValidEmail":               "an address is one",
	"SameEmail":                "two addresses are one, as every comparison of them has it",
	"FileEmailOwner":           "the user of a settings file whose confirmed address one is, for the doors that write one",
	"NonASCIIEmailLines":       "the start's warnings of addresses from before the ASCII rule, by user name",
	"MailKinds":                "the kinds of mail",
	"EditorVisual":             "an editor's name",
	"EditorMarkdown":           "an editor's name",
	"EditorChoice":             "a value that names an editor, or none",
	// Passwords and tokens: hashing and comparing, no settings asked.
	"PasswordStamp": "what a session or a link keeps of a password's hash",
	"AskPassword":   "a password asked on the terminal",
	"EchoOff":       "the terminal's echo off",
	"CheckPassword": "a password against its hash",
	"HashPassword":  "a password's hash",
	"PasswordMin":   "the shortest password",
	"KeysDerived":   "a count of key derivations, for the tests",
	"SameSecret":    "two secrets compared in constant time",
	"HashToken":     "a token's hash",
	"TokenMatches":  "a token against the one kept",
	"TokenKey":      "an MCP token's settings key",
	// The settings file itself.
	"LoadSettings":          "the settings a file makes, not yet in effect; the wiki puts them in effect",
	"ParseConfig":           "the settings file's text read",
	"ReadConfigFile":        "the settings file read",
	"ConfigName":            "the settings file's name",
	"StateDirName":          "Zonewiki's own folder's name",
	"ConfigKeys":            "the keys the settings file may set",
	"KnownKey":              "a key is one of them",
	"SettingsKeys":          "the settings file's keys for its parser",
	"HostKeys":              "the keys that say where a wiki runs",
	"HostName":              "a Host header's name",
	"UsersOnlyKeys":         "the keys an import with --users-only takes",
	"WikisOwnKeys":          "the wiki's own login and tokens",
	"Truthy":                "a value says yes",
	"ParseSize":             "a size as written",
	"LoadZone":              "a timezone by its name",
	"ReloadEvery":           "how often the settings are read again",
	"WarnReadable":          "a file is readable by others",
	"SettingsChange":        "what a change of the settings changed, for the log",
	"peopleChange.MovesAny": "whether a change moves anyone; its value comes from NewPeopleChange alone, which is wiki-only",
}

// TestOnlyTheWikiAsksWhoIsInWhat: the names of peopleWikiOnly are used in
// go/internal/wiki, its store (go/internal/store) and go/internal/people
// alone, and every exported name of package people is on that list or on
// peopleForAnyone.
func TestOnlyTheWikiAsksWhoIsInWhat(t *testing.T) {
	s := readTypedSource(t)
	if s.people == nil {
		t.Fatal("package people wasn't read: the guard would pass whatever the source says")
	}
	lookup := func(key string) types.Object { // an unexported name is no one else's to use: listed, it would guard nothing
		if obj := peopleObject(s.people, key); obj != nil && obj.Exported() {
			return obj
		}
		return nil
	}
	only, listed := map[types.Object]string{}, map[string]bool{}
	for typ, names := range peopleWikiOnly {
		for _, name := range names {
			key := strings.TrimPrefix(typ+"."+name, ".")
			obj := lookup(key)
			if obj == nil {
				t.Fatalf("peopleWikiOnly names %s, which package people doesn't have or doesn't export: the guard would pass whatever the source says. "+
					"Name what it is now (its type, its new name).", key)
			}
			only[obj], listed[key] = key, true
		}
	}
	for key := range peopleForAnyone {
		if obj := lookup(key); obj == nil {
			t.Errorf("peopleForAnyone names %s, which package people doesn't have or doesn't export: take it out, or name what it is now.", key)
		} else if listed[key] {
			t.Errorf("%s is on peopleWikiOnly and on peopleForAnyone: it is one or the other.", key)
		}
	}
	for _, key := range peopleExported(s.people) {
		if _, anyone := peopleForAnyone[key]; !anyone && !listed[key] {
			t.Errorf("package people exports %s, which is on neither peopleWikiOnly nor peopleForAnyone: decide whether it answers who is in what "+
				"(then only the wiki may use it) or not (then say why on peopleForAnyone).", key)
		}
	}
	searchAsked := map[string]bool{}
	for id, obj := range s.info.Uses {
		switch o := obj.(type) { // a method or field of a generic type, as used, is its instance's: the one listed is its origin
		case *types.Func:
			obj = o.Origin()
		case *types.Var:
			obj = o.Origin()
		}
		what, ok := only[obj]
		if !ok {
			continue
		}
		at := s.fset.Position(id.Pos())
		file := filepath.ToSlash(at.Filename)
		if layersAskWhoIsInWhat[file+" "+what] != "" {
			searchAsked[file+" "+what] = true
			continue
		}
		// internal/spaces: the layer of the wiki's own that writes the
		// member lists (spaces made, ended, shared; groups; the settings'
		// edits), as it did in package wiki.
		if dir := path.Dir(file); dir != "internal/wiki" && dir != "internal/spaces" && dir != "internal/content" && dir != "internal/shared" && dir != "internal/pages" && dir != "internal/tasks" && dir != "internal/store" && dir != "internal/access" && dir != "internal/people" {
			t.Errorf("%s: %s, which only the wiki asks: it decides who is in what before the wiki has narrowed the asker "+
				"(what a connection was given less) or put it under the settings in effect. Ask the wiki: Sees, Writes, Own, PlaceSeers, "+
				"ListMembers, Space, SpaceNames …; what is missing is a method of Wiki that asks here.", at, what)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(layersAskWhoIsInWhat)) {
		if !searchAsked[k] {
			t.Errorf("layersAskWhoIsInWhat lists %s, which isn't used there: take it out.", k)
		}
	}
	peopleWikiOnlyInterfaces(t, s, only)
	peopleWikiOnlyInterfacesTagged(t, s, only)
}

// peopleObject: the name key ("Name", or "Type.Method" or "Type.Field")
// of package people; nil where it has none.
func peopleObject(people *types.Package, key string) types.Object {
	typ, name, method := strings.Cut(key, ".")
	if !method {
		return people.Scope().Lookup(key)
	}
	tn, ok := people.Scope().Lookup(typ).(*types.TypeName)
	if !ok {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(tn.Type(), true, people, name)
	return obj
}

// peopleWikiOnlyInterfacesTagged: peopleWikiOnlyInterfaces over the files
// only the build with the tag sqlitestore takes (the SQLite store,
// go/sqlitestore.go), read and type-checked as that build
// (readTaggedSource), so that the store, which Zonewiki's own build leaves
// out, declares no interface a value of package people's could answer
// either. only's names are found again by their keys in that build's
// package people. A tagged build without the store's files fails: the
// guard would read nothing there.
func peopleWikiOnlyInterfacesTagged(t *testing.T, s *source, only map[types.Object]string) {
	t.Helper()
	tagged := readTaggedSource(t)
	files := map[string]*ast.File{}
	for name, f := range tagged.files {
		if s.files[name] == nil {
			files[name] = f
		}
	}
	if files[sqliteMainFile] == nil || files[sqliteStoreFolder+"/open.go"] == nil || tagged.people == nil {
		t.Fatalf("the build with the tag sqlitestore has no %s, %s/open.go or package people of its own (%d files only it takes): the guard would read nothing there", sqliteMainFile, sqliteStoreFolder, len(files))
	}
	taggedOnly := map[types.Object]string{}
	for _, key := range only {
		obj := peopleObject(tagged.people, key)
		if obj == nil {
			t.Fatalf("%s isn't in the tagged build's package people: the guard would hold the store to less there", key)
		}
		taggedOnly[obj] = key
	}
	tagged.files = files
	peopleWikiOnlyInterfaces(t, tagged, taggedOnly)
}

// layersAskWhoIsInWhat: the names of peopleWikiOnly search and the
// format use, as "file name", each with why. Search is a layer of the wiki's own (Wiki
// embeds it), as content is, but it is handed askers the wiki narrowed:
// it asks who is in what of the wiki (Sees, PlaceOf …), not of people.
// The format reads a stopped wiki in a layout no wiki serves: there is none
// to ask, and no asker.
var layersAskWhoIsInWhat = map[string]string{
	"internal/search/searchindex.go Settings.Spaces":     "placesKey keys an index by the spaces' member lists (Settings.Spaces().Key), not to answer who is in what",
	"internal/search/searchindex.go spaceBook.Key":       "the same key (placesKey)",
	"internal/reformat/oldlayout.go Settings.Spaces":     "whose private space an old path is in (oldPlaceOf), for where the format lays it out",
	"internal/reformat/oldlayout.go spaceBook.PrivateIn": "the same (oldPlaceOf)",
}

// tasklogicWikiOnly: the names of package tasklogic that the wiki alone
// calls, as TestOnlyTheWikiAsksWhoIsInWhat holds peopleWikiOnly's: they
// tell a task's news to whoever the caller says the reader is to the task.
// NewsAllAs takes who the reader is (has, made) from its caller, past the
// wiki's Private check and toldRoles (Wiki.NewsAll asks them); a door that
// called it with has or made of its own would tell a reader what only the
// task's assignee or followers are told. NewsIn and NewsAllIn take who
// the reader is from the task's names and the asker as given, with no
// Private check and no toldRoles: a door that handed them another asker
// (its name set to the assignee's) would be told the same.
var tasklogicWikiOnly = []string{"NewsAllAs", "NewsIn", "NewsAllIn"}

// TestOnlyTheWikiTellsTaskNews: the names of tasklogicWikiOnly are used in
// go/internal/wiki and go/internal/tasklogic alone; the tests of package
// main, the tools and the web don't name them either (read by name, as
// written: a test that names one fails whatever it is).
func TestOnlyTheWikiTellsTaskNews(t *testing.T) {
	s := readTypedSource(t)
	var logic *types.Package
	for _, p := range s.wiki.Imports() {
		if p.Path() == "zonewiki/internal/tasklogic" {
			logic = p
		}
	}
	if logic == nil {
		t.Fatal("the wiki imports no package tasklogic: the guard would pass whatever the source says")
	}
	only := map[types.Object]string{}
	for _, name := range tasklogicWikiOnly {
		obj := logic.Scope().Lookup(name)
		if obj == nil || !obj.Exported() {
			t.Fatalf("tasklogicWikiOnly names %s, which package tasklogic doesn't have or doesn't export: name what it is now.", name)
		}
		only[obj] = name
	}
	for id, obj := range s.info.Uses {
		what, ok := only[obj]
		if !ok {
			continue
		}
		at := s.fset.Position(id.Pos())
		if dir := path.Dir(filepath.ToSlash(at.Filename)); dir != "internal/wiki" && dir != "internal/content" && dir != "internal/shared" && dir != "internal/pages" && dir != "internal/tasks" && dir != "internal/tasklogic" {
			t.Errorf("%s: tasklogic.%s, which only the wiki calls: it tells a task's news to whoever its caller says the reader is. "+
				"Ask the wiki (NewsFor, NewsAll), which asks who they are to the task.", at, what)
		}
	}
	fset := token.NewFileSet()
	for _, dir := range []string{".", "internal/web", "internal/mcp"} {
		tests, _ := filepath.Glob(filepath.Join(dir, "*_test.go"))
		if len(tests) == 0 {
			t.Fatalf("no tests in %s: the guard would pass whatever they say", dir)
		}
		for _, name := range tests {
			f, err := parser.ParseFile(fset, name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && slices.Contains(tasklogicWikiOnly, id.Name) {
					t.Errorf("%s: %s, which only the wiki calls: a test of the doors asks the wiki too (NewsFor, NewsAll)", fset.Position(id.Pos()), id.Name)
				}
				return true
			})
		}
	}
}

// historyWikiOnly: the names of package history only the wiki and history
// itself use, each with why: those that read or keep the files of a commit
// its reader doesn't see (GitLogAll's see didn't take them; only the wiki
// knows who reads: HideNames, an undo), and those that set what the whole
// process takes. A door that read the first would show a reader what is
// hidden from them.
var historyWikiOnly = map[string]string{
	"LogEntry.HiddenChanges": "the files of a commit its reader doesn't see",
	"LogEntry.AddHidden":     "keeps a file of a commit its reader doesn't see",
	"CommitSplit":            "a commit's files split by what its reader sees, the hidden ones among them",
	"CommitSplit.Hidden":     "the files of a commit its reader doesn't see",
	"OwnStateCommit":         "a question asked of the files of a commit its reader doesn't see",
	"GitEntry.MovedFrom":     "the path in another place a page's history starts at, which its reader may not see",
	"LogEntry.Outside":       "the files of a commit outside the asked paths, which its reader may not see",
	"ChangedTasks.Seen":      "the tasks UndoOffers takes as seen: one a door made would offer undos past what the reader sees",
	"ChangedTasks.Gone":      "the tasks a door would name as deleted: only the wiki's TasksOfChanges fills it",
	"ChangedTasks.Lists":     "the lists UndoOffers takes as the reader's: only the wiki's TasksOfChanges fills it",
}

// TestOnlyTheWikiReadsHiddenChanges: the names of historyWikiOnly are used
// in go/internal/wiki, its store and go/internal/history alone, and no
// interface outside them declares one of its methods; nor is a value of a
// type with a field on the list made there (hiddenStructsMade). The tests of package main, the
// web and the tools, and package wikitest the tests import, which the typed
// source leaves out, are read for the functions', methods' and types' names
// (a field's is too common a word).
func TestOnlyTheWikiReadsHiddenChanges(t *testing.T) {
	s := readTypedSource(t)
	var history *types.Package
	for _, p := range s.wiki.Imports() {
		if p.Path() == "zonewiki/internal/history" {
			history = p
		}
	}
	if history == nil {
		t.Fatal("package history wasn't read: the guard would pass whatever the source says")
	}
	only, names := map[types.Object]string{}, map[string]string{}
	built, builtNames := map[types.Object]string{}, map[string]string{} // the types with a field on the list: their fields on it
	for key, why := range historyWikiOnly {
		typ, name, _ := strings.Cut(key, ".")
		obj := history.Scope().Lookup(typ)
		if tn, ok := obj.(*types.TypeName); ok && name != "" {
			obj, _, _ = types.LookupFieldOrMethod(tn.Type(), true, history, name)
		}
		if obj == nil || !obj.Exported() {
			t.Fatalf("historyWikiOnly names %s, which package history doesn't have or doesn't export: the guard would pass whatever the source says", key)
		}
		only[obj] = key + " (" + why + ")"
		if v, field := obj.(*types.Var); !field || !v.IsField() {
			names[obj.Name()] = only[obj]
		} else {
			builtNames[typ] = strings.TrimPrefix(builtNames[typ]+", "+key, ", ")
		}
	}
	for typ := range builtNames {
		fields := strings.Split(builtNames[typ], ", ")
		slices.Sort(fields)
		builtNames[typ] = strings.Join(fields, ", ")
		built[history.Scope().Lookup(typ)] = builtNames[typ]
	}
	hiddenStructsMade(t, built)
	for id, obj := range s.info.Uses {
		what, ok := only[obj]
		if !ok {
			continue
		}
		at := s.fset.Position(id.Pos())
		if dir := path.Dir(filepath.ToSlash(at.Filename)); dir != "internal/wiki" && dir != "internal/content" && dir != "internal/shared" && dir != "internal/pages" && dir != "internal/tasks" && dir != "internal/store" && dir != "internal/history" {
			t.Errorf("%s: %s, which only the wiki uses: ask the wiki for what the reader sees", at, what)
		}
	}
	peopleWikiOnlyInterfaces(t, s, only)
	fset := token.NewFileSet()
	for _, glob := range []string{"*_test.go", "internal/web/*_test.go", "internal/mcp/*_test.go", "internal/wiki/wikitest/*.go"} {
		dir := path.Dir(glob)
		tests, _ := filepath.Glob(glob)
		if len(tests) == 0 {
			t.Fatalf("no tests in %s: the guard would pass whatever they say", dir)
		}
		for _, name := range tests {
			f, err := parser.ParseFile(fset, name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(f, func(n ast.Node) bool {
				if id, ok := n.(*ast.Ident); ok && names[id.Name] != "" {
					t.Errorf("%s: %s, which only the wiki uses: a test of the doors asks the wiki too", fset.Position(id.Pos()), names[id.Name])
				}
				return true
			})
		}
	}
}

// hiddenStructsMade: no package of go/ but the wiki, its store and history
// (their tests aside; web, mcp, main and wikitest with theirs) makes a value
// of a type of built, which has a field on historyWikiOnly, nor of a type
// whose struct is the same: a literal, keyed or not (wiki.ChangedTasks{seen,
// nil, nil} names no field), elided or of the door's own type or an
// anonymous struct, or a conversion to one, nor instantiates a generic that
// can make one (a type parameter not of methods alone) with such a type
// (builtStructOf says which is). Each folder is type-checked with
// its tests, as TestOnlyTheWikiAsksTheAccessLayer does.
func hiddenStructsMade(t *testing.T, built map[types.Object]string) {
	t.Helper()
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	var checked []string
	for _, dir := range goFolders(t) {
		if dir == "internal/wiki" || dir == "internal/content" || dir == "internal/shared" || dir == "internal/pages" || dir == "internal/tasks" || dir == "internal/store" || dir == "internal/history" {
			continue
		}
		info := checkLayerFolderWithTests(t, im, dir)
		checked = append(checked, dir)
		for expr, tv := range info.Types {
			what := "a literal of"
			switch e := expr.(type) {
			case *ast.CompositeLit:
			case *ast.CallExpr:
				if fun, ok := info.Types[e.Fun]; !ok || !fun.IsType() {
					continue
				}
				what = "a conversion to"
			default:
				continue
			}
			if obj := builtStructOf(tv.Type, built); obj != nil {
				t.Errorf("%s: %s %s (the struct of %s), which fills %s, which only the wiki uses: ask the wiki for it",
					im.s.fset.Position(expr.Pos()), what, tv.Type, obj.Name(), built[obj])
			}
		}
		// A generic of the door's own makes one through its type parameter
		// (T{…} or T(x) with T ~struct{…}), which the literal's type above
		// doesn't name: its instance with such a type does, inferred too.
		// A type parameter whose constraint is methods alone (any) can't
		// make one.
		for id, inst := range info.Instances {
			var params *types.TypeParamList
			switch obj := info.Uses[id].(type) {
			case *types.Func:
				params = obj.Origin().Signature().TypeParams()
			case *types.TypeName:
				if n, ok := types.Unalias(obj.Type()).(*types.Named); ok {
					params = n.Origin().TypeParams()
				}
			}
			for i := range inst.TypeArgs.Len() {
				arg := inst.TypeArgs.At(i)
				if i < params.Len() && params.At(i).Constraint().Underlying().(*types.Interface).IsMethodSet() {
					continue
				}
				if obj := builtStructOf(arg, built); obj != nil {
					t.Errorf("%s: %s instantiated with %s (the struct of %s), which can make one and so fills %s, which only "+
						"the wiki uses: ask the wiki for it", im.s.fset.Position(id.Pos()), id.Name, arg, obj.Name(), built[obj])
				}
			}
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest", "internal/access"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
}

// builtStructOf: the type of built whose struct typ is (by its structure:
// a pointer to it, an alias, a named type of its own), or nil.
func builtStructOf(typ types.Type, built map[types.Object]string) types.Object {
	if p, ok := types.Unalias(typ).Underlying().(*types.Pointer); ok {
		typ = p.Elem()
	}
	for obj := range built {
		if types.Identical(typ.Underlying(), obj.Type().Underlying()) {
			return obj
		}
	}
	return nil
}

// pagefilesWriters: the functions of package pagefiles that write, move or
// take away files (os's writers, package atomicfile), each with how many
// uses: WriteText, a page, plain or synced (ZONE_SYNC; held where it is
// called by TestAPageIsWrittenInOnePlace). Any other function of pagefiles
// that does is a new door past the wiki, and fails until it is held as
// WriteText is.
var pagefilesWriters = map[string]int{
	"internal/pagefiles/pages.go WriteText": 2,
}

// osWriters: the functions of package os that change files.
var osWriters = []string{"WriteFile", "Create", "CreateTemp", "OpenFile", "Rename", "Remove", "RemoveAll", "Mkdir", "MkdirAll",
	"MkdirTemp", "Link", "Symlink", "Chmod", "Chown", "Lchown", "Chtimes", "Truncate", "CopyFS"}

// TestOnlyTheListedPagefilesWrite: in package pagefiles only the functions
// pagefilesWriters names use os's writers or package atomicfile, as often
// as it says.
func TestOnlyTheListedPagefilesWrite(t *testing.T) {
	s := readTypedSource(t)
	found := map[string][]string{}
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok || s.info.Uses[id] == nil || s.info.Uses[id].Pkg() == nil {
			return false
		}
		obj := s.info.Uses[id]
		_, isFunc := obj.(*types.Func)
		return obj.Pkg().Path() == "zonewiki/internal/atomicfile" || isFunc && obj.Pkg().Path() == "os" && slices.Contains(osWriters, obj.Name())
	}) {
		if strings.HasPrefix(where, "internal/pagefiles/") {
			found[where] = at
		}
	}
	holdTo(t, nil, found, pagefilesWriters, "a file written, moved or taken away in package pagefiles",
		"Write through the wiki, which asks who may first; a new writer in pagefiles is held like WriteText "+
			"(TestAPageIsWrittenInOnePlace) before it goes on pagefilesWriters.")
}

// peopleWikiOnlyInterfaces: an interface declared outside the wiki, its
// store and package people whose method set (embedded interfaces' methods
// too, from those folders as well) has a method with the name and the
// signature of one of only's methods fails: a value of package people's
// type would answer it past the wiki without its type being named. One of
// another signature, such as storage.Pages.Names, it could not answer;
// one whose signature mentions a type parameter (interface{ Names() T })
// is matched by name alone, since an instance could have only's. In
// package people such an interface is held only where its own method is
// on peopleWikiOnly (Type.Method), so that its uses are held too; any
// other fails, a type or one written out alike.
func peopleWikiOnlyInterfaces(t *testing.T, s *source, only map[types.Object]string) {
	t.Helper()
	methods := map[string]string{}
	sigs := map[string][]types.Type{} // each such method's signatures, by name
	for obj, key := range only {
		if _, isFunc := obj.(*types.Func); isFunc && strings.Contains(key, ".") {
			methods[obj.Name()] = key
			sigs[obj.Name()] = append(sigs[obj.Name()], obj.Type())
		}
	}
	// answers: whether a method so declared could be answered by one of
	// only's: the same name and the same signature (receivers aside).
	answers := func(m *types.Func) bool {
		return peopleTypeParamIn(m.Type()) ||
			slices.ContainsFunc(sigs[m.Name()], func(sig types.Type) bool { return types.Identical(sig, m.Type()) })
	}
	for name, f := range s.files {
		dir := path.Dir(name)
		if dir == "internal/wiki" || dir == "internal/content" || dir == "internal/shared" || dir == "internal/pages" || dir == "internal/tasks" || dir == "internal/store" {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			it, ok := n.(*ast.InterfaceType)
			if !ok {
				return true
			}
			iface, ok := s.info.Types[it].Type.(*types.Interface)
			if !ok {
				t.Fatalf("%s: an interface without its type: the guard would pass whatever it declares", s.fset.Position(it.Pos()))
			}
			for m := range iface.Methods() {
				if _, held := only[m.Origin()]; dir == "internal/people" && held {
					continue
				}
				at := m.Pos() // an embedded interface's method is reported where it is embedded
				if at < it.Pos() || at >= it.End() {
					at = it.Pos()
				}
				if what, ok := methods[m.Name()]; ok && answers(m) {
					t.Errorf("%s: an interface declares %s, named as %s, which only the wiki asks: through the interface it would be asked "+
						"past the wiki without naming its type. Ask the wiki.", s.fset.Position(at), m.Name(), what)
				}
			}
			return true
		})
	}
}

// peopleTypeParamIn: whether a type parameter is in t, so that an
// instance could make it any type (peopleWikiOnlyInterfaces).
func peopleTypeParamIn(t types.Type) bool {
	switch t := types.Unalias(t).(type) { // an alias, generic too, by what it stands for
	case *types.TypeParam:
		return true
	case *types.Signature:
		for v := range t.Params().Variables() {
			if peopleTypeParamIn(v.Type()) {
				return true
			}
		}
		for v := range t.Results().Variables() {
			if peopleTypeParamIn(v.Type()) {
				return true
			}
		}
	case *types.Map:
		return peopleTypeParamIn(t.Key()) || peopleTypeParamIn(t.Elem())
	case interface{ Elem() types.Type }: // slice, array, pointer, channel
		return peopleTypeParamIn(t.Elem())
	case *types.Named:
		return slices.ContainsFunc(slices.Collect(t.TypeArgs().Types()), peopleTypeParamIn)
	case *types.Struct:
		for f := range t.Fields() {
			if peopleTypeParamIn(f.Type()) {
				return true
			}
		}
	case *types.Interface:
		for m := range t.Methods() {
			if peopleTypeParamIn(m.Type()) {
				return true
			}
		}
	}
	return false
}

// peopleExported: package people's exported names, at its top ("Name") and
// the exported methods of every type it declares ("Type.Method"), its
// unexported types' too, whose values the wiki hands out.
func peopleExported(people *types.Package) []string {
	var keys []string
	for _, name := range people.Scope().Names() {
		obj := people.Scope().Lookup(name)
		if obj.Exported() {
			keys = append(keys, name)
		}
		tn, ok := obj.(*types.TypeName)
		if !ok || tn.IsAlias() {
			continue
		}
		named, ok := tn.Type().(*types.Named)
		if !ok {
			continue
		}
		for m := range named.Methods() {
			if m.Exported() {
				keys = append(keys, name+"."+m.Name())
			}
		}
		if it, ok := named.Underlying().(*types.Interface); ok {
			for m := range it.ExplicitMethods() {
				if m.Exported() {
					keys = append(keys, name+"."+m.Name())
				}
			}
		}
	}
	return keys
}

// holdTo: what was found outside the files inside names is what the list
// says, function by function: no use the list doesn't have, and no entry
// the source doesn't have any more.
func holdTo(t *testing.T, inside []string, found map[string][]string, today map[string]int, what, instead string) {
	t.Helper()
	wheres := make([]string, 0, len(found)+len(today))
	for where := range found {
		wheres = append(wheres, where)
	}
	for where := range today {
		if found[where] == nil {
			wheres = append(wheres, where)
		}
	}
	slices.Sort(wheres)
	for _, where := range wheres {
		at, listed := found[where], today[where]
		switch {
		case listed == 0 && len(inside) == 0:
			t.Errorf("%s: %s, in a function that isn't among today's exceptions (%s).\n%s",
				where, what, strings.Join(at, ", "), instead)
		case listed == 0:
			t.Errorf("%s: %s, outside %s, in a function that isn't among today's exceptions (%s).\n%s",
				where, what, strings.Join(inside, " and "), strings.Join(at, ", "), instead)
		case len(at) > listed:
			t.Errorf("%s: %d times %s, where today's exceptions have %d (%s): one that is new.\n%s",
				where, len(at), what, listed, strings.Join(at, ", "), instead)
		case len(at) < listed:
			t.Errorf("%s: listed here with %d, and the source has %d now: %s. The list only gets shorter: "+
				"lower the number, or take the entry out when none is left.", where, listed, len(at), what)
		}
	}
}

// source: the package's source but its tests, parsed and its names resolved
// (go/types), so that a guard asks what a name is, not how it is spelled:
// p.Kind of a place, not the Kind of a refusal; SpacesDir the constant, not
// a variable someone called so. pkg is package main; wiki is the wiki
// (go/internal/wiki), whose operations most of what the guards hold are,
// store its store (go/internal/store), mcp the assistants' tools (go/internal/mcp) and web the web
// (go/internal/web), place what a place is and where it is kept
// (go/internal/place); the guards hold them as they hold package main: "the
// package" below is the six (held).
type source struct {
	t      *testing.T
	fset   *token.FileSet
	files  map[string]*ast.File
	info   *types.Info
	pkg    *types.Package
	wiki   *types.Package
	store  *types.Package
	access *types.Package
	// content: package content (pages and tasks), which Wiki holds as its
	// field Content; its names are the wiki's to the guards, as they were
	// in package wiki.
	content *types.Package
	// shared: package shared (what content's pages and tasks rest on),
	// which Content embeds; its names are the wiki's to the guards, as
	// content's are.
	shared *types.Package
	// pages: package pages (content's pages, which Content embeds); its
	// names are the wiki's to the guards, as content's are.
	pages *types.Package
	// tasks: package tasks (content's tasks, which Content embeds); its
	// names are the wiki's to the guards, as content's are.
	tasks *types.Package
	// search: package search (the indexes, the ranking, semantic search),
	// which Wiki holds as its Search field; its names are the wiki's to
	// the guards, as they were in package wiki.
	search *types.Package
	// news: package news (watching, mentions, what is told and mailed),
	// which Wiki holds as its News field; its names are the wiki's to
	// the guards, as they were in package wiki.
	news *types.Package
	// spaces: package spaces (spaces made, moved and given away, groups,
	// sign-up, links, the settings' edits, the naming of a wiki), which
	// Wiki holds as its Spaces field; its names are the wiki's to the
	// guards, as they were in package wiki.
	spaces *types.Package
	mcp    *types.Package
	web    *types.Package
	place  *types.Package
	people *types.Package
	// pagefiles: package pagefiles, whose WriteText writes a page and whose
	// pagefilesWikiOnly names only the wiki calls; its files are held
	// (heldFolders), its names aren't among held()'s.
	pagefiles *types.Package
	known     map[string]bool // the names asked for that are there (there)
}

// held: the packages the guards hold besides package main, whose names
// package main writes with the package's name in front (wiki.PlaceOf,
// place.Everyone).
func (s *source) held() []*types.Package {
	return []*types.Package{s.wiki, s.content, s.shared, s.pages, s.tasks, s.search, s.news, s.spaces, s.store, s.access, s.mcp, s.web, s.place, s.people}
}

// readSource: the files of package main, the wiki, the tools, the web and
// place (not the rest of go/internal/) out of readTypedSource, with every name
// resolved, the other packages' too: the package's exported names are other
// packages' names as well (Place.Name, os.DirEntry's Name), told apart by
// what they select.
func readSource(t *testing.T) *source {
	t.Helper()
	typed := readTypedSource(t)
	s := &source{t: t, known: map[string]bool{}, fset: typed.fset, files: packageFiles(typed), info: typed.info, pkg: typed.pkg, wiki: typed.wiki, store: typed.store, access: typed.access, content: typed.content, shared: typed.shared, pages: typed.pages, tasks: typed.tasks, search: typed.search, news: typed.news, spaces: typed.spaces, mcp: typed.mcp, web: typed.web, place: typed.place, people: typed.people, pagefiles: typed.pagefiles}
	if s.pkg == nil || s.function("PlaceOf") == nil || s.member("Place", "Kind") == nil || s.member("Settings", "MemberOf") == nil {
		t.Fatal("the package's names weren't resolved: the guards would pass whatever the source says")
	}
	for _, typ := range functionTypes {
		if _, ok := s.lookup(typ).(*types.TypeName); !ok {
			t.Fatalf("functionTypes names %s, which isn't a type of the packages held: the guards would find none of its methods. Name what it is now.", typ)
		}
	}
	if onDisk := placePackageFiles(); !slices.Equal(onDisk, placePackage) {
		t.Fatalf("package place's files are %q, and placePackage lists %q: list a new file there only if the guards may leave it out as they leave place.go", onDisk, placePackage)
	}
	if onDisk := packageFilesOnDisk("internal/people"); !slices.Equal(onDisk, peoplePackage) {
		t.Fatalf("package people's files are %q, and peoplePackage lists %q: list a new file there, after a look at what of it only the wiki may call (peopleWikiOnly)", onDisk, peoplePackage)
	}
	for _, name := range slices.Concat(accessFile, placeFile, membershipFile, accessFiles, kindFiles, peoplePackage) {
		if s.files[name] == nil {
			t.Fatalf("%s isn't there: accessFile, placeFile, membershipFile, accessFiles and kindFiles name the files the guards leave out", name)
		}
	}
	return s
}

// named: n is one of the package's own names (a function, constant or
// variable declared at its top), used.
func (s *source) named(n ast.Node, names ...string) bool {
	s.there("", names)
	id, ok := n.(*ast.Ident)
	if !ok || !slices.Contains(names, id.Name) {
		return false
	}
	obj := s.info.Uses[id]
	return obj != nil && (s.own(obj.Pkg()) && obj.Parent() == obj.Pkg().Scope() || obj == s.function(id.Name))
}

// bare: e as the name it is, where it is a name of a package held written
// with the package's name (place.Everyone: Everyone), for named and of
// asked of an expression rather than of every node (a walk meets the name
// itself anyway).
func (s *source) bare(e ast.Expr) ast.Expr {
	if sel, ok := e.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok {
			if pn, ok := s.info.Uses[id].(*types.PkgName); ok && slices.Contains(s.held(), pn.Imported()) {
				return sel.Sel
			}
		}
	}
	return e
}

// own: p is package main or one of the packages held.
func (s *source) own(p *types.Package) bool {
	return p != nil && (p == s.pkg || slices.Contains(s.held(), p))
}

// lookup: what the package declares at its top under name, in package main
// or a package held (nil when none does).
func (s *source) lookup(name string) types.Object {
	if obj := s.pkg.Scope().Lookup(name); obj != nil {
		return obj
	}
	for _, p := range s.held() {
		if obj := p.Scope().Lookup(name); obj != nil {
			return obj
		}
	}
	return nil
}

// function: a function of the package by its name: one declared at its top,
// a method of Access, Content, Search, News, Spaces or Wiki, which is what a function
// that reaches a wiki's state is (wiki.go), a method of Server, which is what one of the web is
// (server.go), or a method of Tools, which is what one of the tools is
// (mcp.go). nil when there is none. A name that is a method of two of
// them (not the one promoted into another) fails the test: the guards
// would match only one. So
// does a name that is both a function at the top of a package (lookup's,
// or the one a forward of the wiki's stands for) and one of their methods:
// the guards would match the function alone,
// and every call of the method would pass unseen.
func (s *source) function(name string) types.Object {
	top, _ := s.lookup(name).(*types.Func)
	if _, forward := s.lookup(name).(*types.Var); forward {
		// A forward (a var of the wiki's *names.go, as contentnames.go had: var AppendHeading = pages.AppendHeading)
		// is held by its function, of the same name in a package below.
		for _, p := range s.held() {
			if f, ok := p.Scope().Lookup(name).(*types.Func); ok {
				top = f
				break
			}
		}
	}
	var found *types.Func
	for _, typ := range functionTypes {
		obj, ok := s.member(typ, name).(*types.Func)
		switch {
		case !ok || obj == found:
		case found == nil:
			found = obj
		default:
			s.t.Fatalf("%s is a method of %s and of %s: the one a wk.%s selects hides the other's, and a guard naming it would see the other's calls no more. Rename one.", name, declaredOn(found), declaredOn(obj), name)
		}
	}
	switch {
	case top != nil && found != nil:
		s.t.Fatalf("%s is a function of package %s and a method of %s: a guard naming it would see the function's calls and not the method's. Rename one.", name, top.Pkg().Name(), declaredOn(found))
	case top != nil:
		return top
	case found != nil:
		return found
	}
	return nil
}

// declaredOn: the type that declares the method f (wiki.Search for a
// method of Search's that Wiki has too), as the clash messages name it.
func declaredOn(f *types.Func) string {
	t := f.Type().(*types.Signature).Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		return n.Obj().Pkg().Name() + "." + n.Obj().Name()
	}
	return t.String()
}

// functionTypes: the types whose methods function finds by name. Each is
// one of the packages' types, or readSource fails: a type gone (moved,
// renamed) would leave its methods unfound, and a guard naming one of them
// would find nothing.
var functionTypes = []string{"Access", "Wiki", "Search", "News", "Spaces", "Content", "Server", "Tools"}

// of: n is x.name, with name one of names and what it selects typ's own
// field or method of that name. It is asked of what is selected, not of
// x's type, so a member reached through a struct that embeds typ, a pointer
// or another name of the type (type loc = place) is typ's too. Where
// nothing is known of x here (a name left unresolved), x.name counts as
// well: better a use to look at than one passed over.
func (s *source) of(n ast.Node, typ string, names ...string) bool {
	s.there(typ, names)
	sel, ok := n.(*ast.SelectorExpr)
	if !ok || !slices.Contains(names, sel.Sel.Name) {
		return false
	}
	if selected := s.info.Selections[sel]; selected != nil {
		// An access method asked for is matched through Wiki too: a Wiki
		// wrapper method of the same name, called through wk, would answer
		// the question where a rule naming Access alone wouldn't see it.
		obj := selected.Obj()
		return obj == s.member(typ, sel.Sel.Name) || typ == "Access" && obj == s.member("Wiki", sel.Sel.Name)
	}
	if id, ok := sel.X.(*ast.Ident); ok {
		if _, imported := s.info.Uses[id].(*types.PkgName); imported {
			return false // another package's name: taskmodel.SpaceOwner
		}
	}
	return true
}

// there: every one of names is there, as named or of asks for it: a
// name of the package's (lookup, function) where typ is "", else typ's
// field or method. A guard that asks for one that isn't there (renamed,
// moved to another type or package) would find nothing and pass whatever
// the source says, so the test fails instead.
func (s *source) there(typ string, names []string) {
	for _, name := range names {
		key := typ + "." + name
		if s.known[key] {
			continue
		}
		if typ == "" && s.lookup(name) == nil && s.function(name) == nil || typ != "" && s.member(typ, name) == nil {
			why := fmt.Sprintf("a guard asks for %s, which the packages don't have: it would pass whatever the source says. "+
				"Name what it is now (its type, its new name) in the guard.", strings.TrimPrefix(key, "."))
			s.t.Fatal(why)
		}
		if to := s.forwardOf(s.lookup(name)); typ == "" && to != "" && to != name && !slices.Contains(names, to) {
			s.t.Fatalf("a guard asks for %s, which the wiki declares as package access's %s: it would see the wiki's name "+
				"and not access's, which access's own code says. Name %s in the guard (or both).", name, to, to)
		}
		s.known[key] = true
	}
}

// forwardOf: the name in package access that obj, a name of the wiki's,
// forwards (a catalog's msgNoPage = access.MsgNoPage, messages.go's
// MsgReadOnly); "" for any other. A guard naming the wiki's name finds
// access's own declaration only when the names are the same (there).
func (s *source) forwardOf(obj types.Object) string {
	if obj == nil || obj.Pkg() != s.wiki {
		return ""
	}
	toAccess := func(e ast.Expr) string {
		if call, ok := e.(*ast.CallExpr); ok {
			e = call.Fun
		}
		if sel, ok := e.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				if pn, ok := s.info.Uses[id].(*types.PkgName); ok && pn.Imported() == s.access {
					return sel.Sel.Name
				}
			}
		}
		return ""
	}
	for _, d := range s.files[s.fset.Position(obj.Pos()).Filename].Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if s.info.Defs[d.Name] == obj && d.Body != nil && len(d.Body.List) == 1 {
				if r, ok := d.Body.List[0].(*ast.ReturnStmt); ok && len(r.Results) == 1 {
					return toAccess(r.Results[0])
				}
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch sp := spec.(type) {
				case *ast.TypeSpec:
					if s.info.Defs[sp.Name] == obj {
						return toAccess(sp.Type)
					}
				case *ast.ValueSpec:
					for i, id := range sp.Names {
						if s.info.Defs[id] == obj && i < len(sp.Values) {
							return toAccess(sp.Values[i])
						}
					}
				}
			}
		}
	}
	return ""
}

// member: the field or method name of the package's type typ (nil when it
// has none), typ being one of the package's names for it: the wiki's
// Settings is package people's, whose unexported fields are asked of it.
func (s *source) member(typ, name string) types.Object {
	tn, ok := s.lookup(typ).(*types.TypeName)
	if !ok {
		return nil
	}
	pkg := tn.Pkg()
	if named, ok := types.Unalias(tn.Type()).(*types.Named); ok {
		pkg = named.Obj().Pkg() // the wiki's name for a type of people's: its unexported fields are people's
	}
	obj, _, _ := types.LookupFieldOrMethod(tn.Type(), true, pkg, name)
	return obj
}

// imported: fun is one of names of the package imported from path
// (filepath.Join).
func (s *source) imported(fun ast.Expr, path string, names ...string) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || !slices.Contains(names, sel.Sel.Name) {
		return false
	}
	id, _ := sel.X.(*ast.Ident)
	pkg, ok := s.info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == path
}

// outside: where the source outside the files inside names (accessFile,
// kindFiles …) has what is asks for: "file.go function" (a method as
// "type.method"; a constant, variable or type declared at the top of a
// file by its name) to each position there. Declarations of one name in a
// file add up under that name.
func (s *source) outside(inside []string, is func(ast.Node) bool) map[string][]string {
	found := map[string][]string{}
	for name, f := range s.files {
		if slices.Contains(inside, name) {
			continue
		}
		for _, d := range f.Decls {
			for _, decl := range declared(d) {
				where := name + " " + decl.name
				ast.Inspect(decl.node, func(n ast.Node) bool {
					if n != nil && is(n) {
						p := s.fset.Position(n.Pos())
						found[where] = append(found[where], fmt.Sprintf("%s:%d", p.Filename, p.Line))
					}
					return true
				})
			}
		}
	}
	return found
}

// declared: what a declaration at the top of a file declares, by name: a
// function (a method as "type.method", also of a type with parameters), or
// each constant, variable and type, with all that is written in it (a
// variable's function, a struct's fields). That is all a file has but its
// imports, which name packages, not folders. Every declaration is handed
// back, each once and whole: two of one name in a file (its init functions,
// variables called _, in one block or apart) come as two, which
// outside counts together as one entry; one that names several
// (var a, b = …) comes under its first name.
func declared(d ast.Decl) []declaration {
	var out []declaration
	switch x := d.(type) {
	case *ast.FuncDecl:
		name := x.Name.Name
		// A method of Wiki, of Search, its search (searchstruct.go), of
		// News, its news (newsstruct.go), of Spaces, its spaces
		// (spacesstruct.go), of Content, its pages and tasks
		// (contentstruct.go), and of the three it embeds, Shared, Pages and
		// Tasks (sharedstruct.go, pagesstruct.go, tasksstruct.go), or of
		// Access, its access layer
		// (accessstruct.go), is a function that is handed its wiki: named as
		// a function, so that a list's entry stays what it was when one
		// becomes another.
		// A method of Server, the web's (server.go), or
		// of Tools, the tools' (mcp.go), is named with its type as any other
		// method: Server.page, Tools.readPage. So is a method of Store, the
		// wiki's store (store.go): Store.Now. Named bare, it would take
		// taskfiles.Store's methods with it, which this sees by the name of
		// their type alone.
		if r := ""; x.Recv != nil && len(x.Recv.List) == 1 {
			if r = receiver(x.Recv.List[0].Type); r != "Wiki" && r != "Search" && r != "News" && r != "Spaces" && r != "Content" && r != "Shared" && r != "Pages" && r != "Tasks" && r != "Access" {
				name = r + "." + name
			}
		}
		out = append(out, declaration{name, x})
	case *ast.GenDecl:
		for _, spec := range x.Specs {
			switch sp := spec.(type) {
			case *ast.ValueSpec:
				out = append(out, declaration{sp.Names[0].Name, sp})
			case *ast.TypeSpec:
				out = append(out, declaration{sp.Name.Name, sp})
			case *ast.ImportSpec:
			default:
				panic(fmt.Sprintf("a declaration the guards don't read: %T", spec))
			}
		}
	default:
		panic(fmt.Sprintf("a declaration the guards don't read: %T", d))
	}
	return out
}

// declaration: a name declared at the top of a file and all of what
// declares it.
type declaration struct {
	name string
	node ast.Node
}

// receiver: the name of a method's type: T of T, *T, T[K] and *T[K, V].
func receiver(t ast.Expr) string {
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.ParenExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.Name
		default:
			panic(fmt.Sprintf("a receiver the guards don't read: %T", t))
		}
	}
}

// A page is written in one place: LandFiles (go/internal/shared/placelanding.go),
// whose writes the git store places (landPlan.placeOne;
// TestContentLandsItsWritesThroughOneDoor holds that LandFiles alone
// hands them in), which asks of all an operation
// writes at once, before anything is written, what the wiki's guide
// would pull in after it (GuidePullsRefused). So a page written on the way (a link re-pointed by
// a rename or a folder's move, an embed by a tag's or a list's rename, a
// note's append) is asked as the page the operation is for, and a door
// added later is asked as the others are. Counted: WriteText, which writes
// a page, os.Rename, unix.Renameat2 (and Renameat), store's renameNew and
// atomicfile.Rename, which move one's file, and atomicfile.Remove, which takes one away, wherever else they are called;
// the list says for each why it may. WriteText and atomicfile's two are
// found by what they are (any import name, a call or a value handed on),
// in package main and every package it imports, pagefiles' own files too
// (not a package nothing imports yet, wikitest, or another main under
// cmd/), and renameNew too, so each caller is counted; os.Rename and
// unix's in the held folders (renamenew_other.go, built off Linux, isn't
// read on Linux). Not seen: a page taken away by
// os.Remove (called on many files that are no pages: a delete can only
// make the guide pull in less, as its pulls are read nearest first) or
// written another way (os.WriteFile, atomicfile's writers). atomicfile's
// staging is held by stagingHeld.
func TestAPageIsWrittenInOnePlace(t *testing.T) {
	today := map[string]int{
		"internal/gitstore/aside.go asideCopyBack":       1, // the git store's Land: an old file set aside on another file system, staged back
		"internal/gitstore/aside.go asides.keep":         2, // the git store's Land: a removal, its file moved aside (or, on another file system, taken away once copied)
		"internal/gitstore/aside.go asides.putBack":      2, // the git store's Land: a write taken back (its old file renamed back, or the new file taken away)
		"internal/gitstore/land.go landPlan.placeOne":    2, // the git store's Land, LandFiles' writes: a write moved, moved back
		"internal/gitstore/land.go landPlan.stage":       1, // the git store's Land: its bodies staged before its lock
		"internal/gitstore/land.go landPlan.stageTexts":  1, // the git store's Land: its texts staged before its lock
		"internal/search/retrieval.go LogQuery":          1, // the query log, kept in Zonewiki's own folder: no page
		"internal/store/spool.go Store.SpoolMail":        1, // a mail into the spool: no page
		"internal/store/firstwrite.go Store.placeStore":  1, // a store's repository made on its first write put in place: a new folder, never over an entry there, no page
		"internal/store/spaceerase.go Store.eraseFolder": 1, // a space deleted for good: its folder renamed with its .git into its intent's folder in .zone, never over an entry there, under the move's locks
		"internal/store/initfolder.go initMoveOne":       1, // --init before the start, under the folder's lock: a folder at the top moved into main/ once asked, never over an entry there (P3 b)
		"internal/store/renamenew_linux.go renameNew":    1, // a folder moved to a name nothing holds (RENAME_NOREPLACE); its callers are counted as renameNew's
		"transfermove.go importRun.moveSteps":            2, // zonewiki import on the host: a whole wiki put in place, .zone entry by entry beside the settings lock's file
		"transfer.go writeArchiveFile":                   1, // zonewiki export on the host: the archive, outside the wiki
		"renamepairs.go takeRenamePair":                  1, // zonewiki format on the host, the wiki stopped: the switch puts the verified stage in place by renames alone (design-6c P7 to P10)
	}
	s := readSource(t)
	writeText := s.pagefiles.Scope().Lookup("WriteText")
	if _, ok := writeText.(*types.Func); !ok {
		t.Fatal("package pagefiles has no function WriteText: the guard would pass whatever the source says. Name what writes a page now.")
	}
	// atomicfile's Rename and Remove, which move and take away a file,
	// and its staging, which writes texts as a batch.
	typed := readTypedSource(t)
	var moves []types.Object
	if p := typedSource.im.pkgs["zonewiki/internal/atomicfile"]; p != nil {
		moves = []types.Object{p.Scope().Lookup("Rename"), p.Scope().Lookup("Remove"), p.Scope().Lookup("StageSynced"), p.Scope().Lookup("StageTexts"), p.Scope().Lookup("StageWritten")}
	}
	for _, m := range moves {
		if _, ok := m.(*types.Func); !ok {
			t.Fatal("package atomicfile has no function Rename, Remove or StageSynced: the guard would pass whatever the source says. Name what moves or writes a page now.")
		}
	}
	if len(moves) == 0 {
		t.Fatal("package atomicfile wasn't read: the guard would pass whatever the source says")
	}
	// store's renameNew, a folder moved to a name nothing holds: every
	// use is counted, as the os.Rename it replaced was.
	if p := typedSource.im.pkgs["zonewiki/internal/store"]; p != nil {
		renameNew := p.Scope().Lookup("renameNew")
		if _, ok := renameNew.(*types.Func); !ok {
			t.Fatal("package store has no function renameNew: the guard would pass whatever the source says. Name what moves a folder now.")
		}
		moves = append(moves, renameNew)
	} else {
		t.Fatal("package store wasn't read: the guard would pass whatever the source says")
	}
	// WriteText and atomicfile's in main and every package it imports, as
	// both are leaves any of them may import; os.Rename in the held
	// folders, as before.
	found := typed.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident) // every use, a call or the function as a value, by any import name
		return ok && (s.info.Uses[id] == writeText || slices.Contains(moves, s.info.Uses[id]))
	})
	for where, at := range s.outside(nil, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !ok {
			return false
		}
		fn, ok := s.info.Uses[sel.Sel].(*types.Func)
		return ok && fn.Pkg() != nil && (fn.Pkg().Path() == "os" && fn.Name() == "Rename" ||
			fn.Pkg().Path() == "golang.org/x/sys/unix" && (fn.Name() == "Renameat2" || fn.Name() == "Renameat"))
	}) {
		found[where] = append(found[where], at...)
	}
	holdTo(t, nil, found, today, "a page written (WriteText, atomicfile.StageSynced), a file moved (os.Rename, unix.Renameat2, renameNew, atomicfile.Rename) or taken away (atomicfile.Remove)",
		"Write a page through LandFiles, with every other file the operation writes, so that what the wiki's guide "+
			"pulls in after it is asked of them all at once (GuidePullsRefused) before anything is written.")
	stagingHeld(t, typed)
}

// stagingToday: the functions that use atomicfile's staging (StageSynced,
// StageNew, a Staged's methods), each with how many uses and why it may.
// None is content's: a page is written through LandFiles, which the store
// places.
var stagingToday = map[string]int{
	"internal/gitstore/land.go landPlan.stage":      1, // the git store's Land: its bodies staged before its lock
	"internal/gitstore/land.go landPlan.stageTexts": 1, // the git store's Land: its texts staged before its lock
	"internal/gitstore/land.go landPlan.placeOne":   1, // the git store's Land: a staged text placed
	"internal/gitstore/aside.go asideCopyBack":      2, // the git store's Land: an old file set aside on another file system, staged back and placed
	"internal/gitstore/land.go landPlan.drop":       1, // the git store's Land: the texts not placed, taken away
}

// stagingHeld: atomicfile's staging (StageSynced, StageNew and every
// exported method of Staged, found by what they are) is used only in the
// functions stagingToday lists, as often as it says, in package main and
// every package it imports. A name not found fails: the guard would pass
// whatever the source says.
func stagingHeld(t *testing.T, typed *source) {
	t.Helper()
	atomicfile := typedSource.im.pkgs["zonewiki/internal/atomicfile"]
	if atomicfile == nil || len(typed.files) == 0 {
		t.Fatal("package atomicfile wasn't read: the guard would pass whatever the source says")
	}
	staging := stagingObjects(t, atomicfile)
	found := typed.outside(nil, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		return ok && slices.Contains(staging, typed.info.Uses[id])
	})
	holdTo(t, nil, found, stagingToday, "a file staged or placed (atomicfile.StageSynced, StageNew, Staged's methods)",
		"Write a page through LandFiles, which the store places; a file that is no page goes on stagingToday with why.")
}

// stagingObjects: atomicfile's StageSynced, StageTexts, StageNew, StageWritten and every exported
// method of Staged; fails where one isn't there.
func stagingObjects(t *testing.T, atomicfile *types.Package) []types.Object {
	t.Helper()
	staging := []types.Object{atomicfile.Scope().Lookup("StageSynced"), atomicfile.Scope().Lookup("StageTexts"), atomicfile.Scope().Lookup("StageNew"), atomicfile.Scope().Lookup("StageWritten")}
	for _, o := range staging {
		if _, ok := o.(*types.Func); !ok {
			t.Fatal("package atomicfile has no function StageSynced or StageNew: the guard would pass whatever the source says. Name what stages a write now.")
		}
	}
	if tn, ok := atomicfile.Scope().Lookup("Staged").(*types.TypeName); ok {
		if named, ok := tn.Type().(*types.Named); ok {
			for m := range named.Methods() {
				if m.Exported() {
					staging = append(staging, m)
				}
			}
		}
	}
	if len(staging) < 4 {
		t.Fatal("package atomicfile's Staged has no Place or Drop: the guard would pass whatever the source says. Name what places a staged file now.")
	}
	return staging
}

// reachedThroughLayer: a type of a layer whose fields and methods only the
// folders inside (from go/) select. Every other package of go/ (package
// main, the web, the tools, wikitest, the rest of go/internal/), its tests
// too, selects them only as layerMembersToday lists. The store's Store is
// Wiki's field Store, so its exported members are a door's to select
// (wk.Store.GitBlob, wk.Store.ReloadMu): a door that used one would go past
// the wiki's operations, which check who may.
var reachedThroughLayer = []struct {
	pkg, typ string
	inside   []string
}{
	// internal/search: a layer of the wiki's own, as content is (Wiki
	// holds it as a field); it reads the settings, the state folder and the clock.
	// internal/news: the same (Wiki holds it as a field); it reads the settings,
	// the state folder, the clock and git's answers, and sends mail.
	// internal/spaces: the same (Wiki holds it as a field); it reads and takes
	// the settings, the state folder and the clock, and lands its writes.
	{"zonewiki/internal/store", "Store", []string{"internal/wiki", "internal/content", "internal/shared", "internal/pages", "internal/tasks", "internal/search", "internal/news", "internal/spaces", "internal/store", "internal/access"}},
}

// layerMembersToday: today's uses of those members outside, keyed
// "<folder from go/> <Type>.<member>": by package, not by function and count
// as holdTo's lists are, since the question is whether a package may touch
// the member at all, and a handler split in two shouldn't move an entry.
// An entry whose uses are gone fails. A new entry comes only with its reason
// beside it, for a member that gives no access (a stamp, a fact of git),
// in place of what the package did itself before.
// Today's are what the doors used of the wiki before the store was a
// package of its own (3.3-M1): the settings, the clock, git, the usage, a
// request's bookkeeping. None of the names exported for the move (GitBlob,
// HistoryOf, ReloadMu …) is among them.
var layerMembersToday = map[string]bool{
	". Store.BuildOf":                              true,
	". Store.Cfg":                                  true,
	". Store.ConfigPath":                           true,
	". Store.Current":                              true,
	". Store.DropFormatTemps":                      true, // the format takes away its guard's cut-off writes before it looks at the files, as the start does: no page, no access
	". Store.InitFolder":                           true, // eval --sample makes its own copy of a folder a wiki, as --init does: no wiki of anyone's, no access
	". Store.LoadConfig":                           true,
	". Store.LoadWiki":                             true,
	". Store.OwnerError":                           true, // export and import check the folder's owner as the start does (WikiFolderError)
	". Store.TakeFolder":                           true, // export and import take the wiki's folder as the start does (design-6e section 3): the layout its files say, a check, no access
	". Store.StartStores":                          true, // export puts a wiki's settings in effect and reads its stores per space from its folders as the start does, to clone each: folders, no access
	". Store.ListedRepos":                          true, // export holds its copy against the spaces the settings list and the list of repositories made: keys, no access
	". Store.SpaceUnderway":                        true, // export refuses while a space is halfway through a move or a deletion: a yes or no, no access
	". Store.OpenSequences":                        true, // export refuses while a move of pages between spaces is halfway: said by its id to who runs the command on the host, no access
	". Store.GitSetup":                             true, // the export's tests run a wiki beside it, its repositories set up as the start does: tests only, no access
	". Store.FinishSequences":                      true, // the export's tests finish a stopped move as the start does: tests only, no access
	". Store.OtherStoreError":                      true, // the commands refuse the other store's folder as the start does (F3/F4): a check, no access
	". Store.Layout":                               true, // the wiki's layout of stores, by which a command's message names a user's or a space's folder (design-R7): no access given
	". Store.Repositories":                         true, // the wiki's repositories, which zonewiki export clones on the host: folders, no access given
	". Store.NoRepository":                         true, // export refuses a store without its repository, by the store's own rule: a check, no access
	". Store.StartKind":                            true,
	". Store.StartFolder":                          true, // the user commands' tests make their folder a new wiki as the start makes it (startWikiFolder): tests only, folders, no access
	". Store.LockSettings":                         true, // zonewiki import moves .zone in under the settings lock, as every writer of the settings and spaces' files takes it: a lock, no access
	". Store.LogKeptWhole":                         true, // the format's one pass over the old history for the last-change table (6c5): a read of versions on a stopped wiki, no access
	". Store.LockSettingsForFormat":                true, // a format holds the settings lock from its start to its end (6c3a; the commands' test holds it so): a lock, no access
	". Store.ShareSettings":                        true, // zonewiki user invite, reset and remove write the links, the removed users' names and the grants under the settings lock, shared, so they wait for a format and refuse one cut off (userCommand.shareSettings): a lock, no access
	". Store.FormatHeld":                           true, // the settings commands say once that they wait for a running format (sayFormatWait): a word, no access
	". Store.RootRepoError":                        true, // the settings' and spaces' commands refuse a folder with a .git at its root, as the start does (takeFolder): a refusal, no access
	". Store.Importing":                            true, // the import says it starts over where one didn't finish (TakeFolder); no access given
	". Store.UnfinishedImport":                     true, // adopt refuses a folder an import didn't finish in, as the start does; no access given
	". Store.FormatRefusal":                        true, // the commands refuse, at TakeFolder and under the settings lock, where the wiki's format isn't served (store.FormatRefusalIn, refuseFormatNotServed): a refusal, no access
	". Store.Settings":                             true,
	". Store.SettingsError":                        true,
	". Store.StartSettings":                        true,
	". Store.StartUsage":                           true,
	". Store.StatePath":                            true,
	"internal/mcp Store.Cfg":                       true,
	"internal/mcp Store.CountUsage":                true,
	"internal/mcp Store.Layout":                    true, // the wiki's layout of stores, by which a refusal names a space's folder, the main space's folder holds the wiki's guide (design-R7) and a task's links resolve from its owner's space (FindTaskBacklinks; design-6b, Settled: Layout): no access given
	"internal/mcp Store.Routed":                    true, // probeToolsWiki: what the store is asked of the probe's places, compared across a triple; no access given
	"internal/mcp Store.Settings":                  true,
	"internal/mcp Store.UsageActive":               true,
	"internal/mcp Store.Zone":                      true,
	"internal/web Store.Cfg":                       true,
	"internal/web Store.CheckRoom":                 true,
	"internal/web Store.Clock":                     true,
	"internal/web Store.CountUsage":                true,
	"internal/web Store.Current":                   true,
	"internal/web Store.FlushUsage":                true,
	"internal/web Store.FlushUsageSoon":            true,
	"internal/web Store.GitSetup":                  true,
	"internal/web Store.LastLook":                  true, // a stamp, set by tests alone: whether the next request looks at the settings file again; no access
	"internal/web Store.Layout":                    true, // the wiki's layout of stores, by which a render resolves links and a link is written (design-6b, Settled: Layout): no access given
	"internal/web Store.LoadUsage":                 true,
	"internal/web Store.LoadWiki":                  true,
	"internal/web Store.NeedsEmail":                true,
	"internal/web Store.Now":                       true,
	"internal/web Store.Packing":                   true,
	"internal/web Store.RelativeTime":              true,
	"internal/web Store.SendMail":                  true,
	"internal/web Store.Settings":                  true,
	"internal/web Store.SettingsError":             true,
	"internal/web Store.StatePath":                 true,
	"internal/web Store.UsageActive":               true,
	"internal/web Store.UsageFirstDay":             true,
	"internal/web Store.UsageStats":                true,
	"internal/web Store.WarnRequireEmailIdle":      true,
	"internal/web Store.WikiRel":                   true,
	"internal/web Store.Zone":                      true,
	"internal/store/storetest Store.Cfg":           true, // storetest.GitOn: a test's wiki turned to what a start with git makes of it; tests only, no access given
	"internal/store/storetest Store.GitSetup":      true, // storetest.GitOn: a test's wiki turned to what a start with git makes of it; tests only, no access given
	"internal/store/storetest Store.Layout":        true, // storetest.GitOn: a test's wiki turned to what a start with git makes of it; tests only, no access given
	"internal/store/storetest Store.Repositories":  true, // storetest.GitOn: a test's wiki turned to what a start with git makes of it; tests only, no access given
	"internal/store/storetest Store.Settings":      true, // storetest.GitOn: a test's wiki turned to what a start with git makes of it; tests only, no access given
	"internal/store/storetest Store.ShareSettings": true, // storetest.GitOn: a test's wiki turned to what a start with git makes of it; tests only, no access given
	"internal/store/storetest Store.StartFolder":   true, // storetest's own tests: a fresh folder made a new wiki as a start makes it; no access given
	"internal/store/storetest Store.StartStores":   true, // storetest.GitOn: a test's wiki turned to what a start with git makes of it; tests only, no access given
	"internal/wiki/wikitest Store.Cfg":             true,
	"internal/wiki/wikitest Store.Clock":           true,
	"internal/wiki/wikitest Store.ConfigPath":      true,
	"internal/wiki/wikitest Store.GitSetup":        true,
	"internal/wiki/wikitest Store.Layout":          true, // DoorsTwins: where the doors' probe puts each place's files, as the wiki's layout keeps them; no access given
	"internal/wiki/wikitest Store.PagesByHand":     true, // New, ImportOpWiki: a test's pages put in the store as a hand puts them, after the start it made; tests only, no access given (TestOnlyTestsSplitStores)
	"internal/wiki/wikitest Store.Land":            true,
	"internal/wiki/wikitest Store.ReloadMu":        true, // SetupReloadRace: holds a reload back while a test changes the settings file; tests only, no access given
	"internal/wiki/wikitest Store.Settings":        true,
	"internal/wiki/wikitest Store.SplitStores":     true, // OnSpaceStores: a test's wiki on sibling stores, a door's test too; tests only (TestOnlyTestsSplitStores)
	"internal/wiki/wikitest Store.StartFolder":     true, // New: a fresh folder made a new wiki as a start makes it; no access given
	"internal/wiki/wikitest Store.StartSettings":   true, // ProbeWiki: its settings put in effect as a start does; no access given
	"internal/wiki/wikitest Store.StartStores":     true, // New, WithUsers, ProbeWiki: the stores read by the settings, as a start reads them; no access given
	"internal/wiki/wikitest Store.StatePath":       true, // WithRedirects: the redirect table put in a test's .zone as the format writes it; tests only, no access given
	"internal/wiki/wikitest Store.Steps":           true, // AtCommitOf: a test's hand edit at a commit step, no access given
	"internal/wiki/wikitest Store.Routed":          true, // ProbeWiki: fails its test on a store asked of a name its asker doesn't see; no access given
	"internal/wiki/wikitest Store.TakeFolder":      true, // ProbeWiki: the wiki's folder taken as a start of format 4 takes it; no access given
}

// TestTheStoreIsReachedThroughTheWiki: outside the folders reachedThroughLayer
// names with a type, no field or method declared on it is selected (wk.X
// through an embedding or st.X directly, a call or a value) but as
// layerMembersToday lists. Each package is type-checked with its tests,
// against readTypedSource's packages, so a member is found by what it is.
// Not seen: a member called through an interface that *Store satisfies
// (wk.Store handed as a Throttle's clock).
func TestTheStoreIsReachedThroughTheWiki(t *testing.T) {
	readTypedSource(t)
	shared := typedSource.im
	im := &internalImporter{t: t, pkgs: maps.Clone(shared.pkgs), std: shared.std,
		s: &source{fset: shared.s.fset, files: map[string]*ast.File{}, info: &types.Info{}}}
	members := map[types.Object]string{} // a member → "Type.member"
	insideOf := map[types.Object][]string{}
	for _, r := range reachedThroughLayer {
		var named *types.Named
		if p := im.pkgs[r.pkg]; p != nil {
			if tn, ok := p.Scope().Lookup(r.typ).(*types.TypeName); ok {
				named, _ = tn.Type().(*types.Named)
			}
		}
		var st *types.Struct
		if named != nil {
			st, _ = named.Underlying().(*types.Struct)
		}
		if st == nil || st.NumFields() == 0 || named.NumMethods() == 0 {
			t.Fatalf("%s has no struct type %s with fields and methods: the guard would pass whatever the source says", r.pkg, r.typ)
		}
		for i := range st.NumFields() {
			members[st.Field(i)], insideOf[st.Field(i)] = r.typ+"."+st.Field(i).Name(), r.inside
		}
		for i := range named.NumMethods() {
			members[named.Method(i)], insideOf[named.Method(i)] = r.typ+"."+named.Method(i).Name(), r.inside
		}
	}
	found, selections := map[string][]string{}, 0
	var checked []string
	for _, dir := range layerFoldersOutside(t) {
		info := checkLayerFolderWithTests(t, im, dir)
		checked, selections = append(checked, dir), selections+len(info.Selections)
		for id, obj := range info.Uses {
			if what, ok := members[obj]; ok && !slices.Contains(insideOf[obj], dir) {
				at := im.s.fset.Position(id.Pos())
				found[dir+" "+what] = append(found[dir+" "+what], fmt.Sprintf("%s:%d", at.Filename, at.Line))
			}
		}
	}
	for _, dir := range []string{".", "internal/web", "internal/mcp", "internal/wiki/wikitest"} {
		if !slices.Contains(checked, dir) {
			t.Fatalf("%s wasn't checked: the guard would pass whatever it says", dir)
		}
	}
	if selections == 0 {
		t.Fatal("no selection was found in the packages checked: the guard would pass whatever the source says")
	}
	for _, key := range slices.Sorted(maps.Keys(found)) {
		if !layerMembersToday[key] {
			slices.Sort(found[key])
			t.Errorf("%s: selected outside its layer (%s), and not among today's uses (layerMembersToday).\n"+
				"Call the wiki's operation that checks who may instead; if the use is deliberate and gives no access, add %q to the list with its reason beside it.",
				key, strings.Join(found[key], ", "), key)
		}
	}
	for key := range layerMembersToday {
		if found[key] == nil {
			t.Errorf("%s: listed in layerMembersToday, and the source no longer selects it there: take the entry out.", key)
		}
	}
}

// layerFoldersOutside: the folders of go/ with Go files (goFolders), but
// those inside every type of reachedThroughLayer.
func layerFoldersOutside(t *testing.T) []string {
	return slices.DeleteFunc(goFolders(t), func(dir string) bool {
		for _, r := range reachedThroughLayer {
			if !slices.Contains(r.inside, dir) {
				return false
			}
		}
		return true
	})
}

// goFolders: the folders of go/ with Go files, from go/ ("." for package
// main), but hidden ones and testdata.
func goFolders(t *testing.T) []string {
	t.Helper()
	var dirs []string
	err := filepath.WalkDir(".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && p != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata") {
			return filepath.SkipDir
		}
		if dir := filepath.ToSlash(filepath.Dir(p)); !d.IsDir() && strings.HasSuffix(p, ".go") && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

// checkLayerFolderWithTests: the package in dir type-checked with its tests
// (those go build takes), its external tests (package x_test) against it,
// the packages it imports taken from im; what each name is used as, and
// what each declared name is. Files built only with one of tags (such as
// faultpoints) are type-checked too.
func checkLayerFolderWithTests(t *testing.T, im *internalImporter, dir string, tags ...string) *types.Info {
	t.Helper()
	names, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	byName, own := map[string][]*ast.File{}, ""
	ctx := build.Default
	ctx.BuildTags = append(slices.Clone(ctx.BuildTags), tags...)
	for _, name := range names {
		if match, err := ctx.MatchFile(dir, filepath.Base(name)); err != nil {
			t.Fatal(err)
		} else if !match {
			// Not built on this system (darwin is released too), so not type-checked: it may hold only code that
			// imports nothing of Zonewiki's, which can't reach a wiki or its store.
			f, err := parser.ParseFile(im.s.fset, name, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, spec := range f.Imports {
				if dir == "." && filepath.Base(name) == sqliteMainFile && sqliteMainMayImport[strings.Trim(spec.Path.Value, `"`)] {
					continue // the tagged build's store, which imports nothing of Zonewiki (TestOnlyTheTaggedBuildHasTheDriver), handed to the store's opener
				}
				if dir == sqliteStoreFolder && sqliteMayImport(name, strings.Trim(spec.Path.Value, `"`)) {
					continue // the tagged store's interface and leaves, which reach no wiki: TestOnlyTheTaggedBuildHasTheDriver
				}
				if sqliteTaggedTestMayImport(t, dir, name, strings.Trim(spec.Path.Value, `"`)) {
					continue // a package's tests run on the SQLite store under its tag: TestOnlyTheTaggedBuildHasTheDriver
				}
				if strings.HasPrefix(strings.Trim(spec.Path.Value, `"`), "zonewiki/") {
					t.Fatalf("%s is not built on %s, so the guard can't read it, and it imports %s: keep code that may reach the wiki in files every system builds",
						name, build.Default.GOOS, spec.Path.Value)
				}
			}
			continue
		}
		f, err := parser.ParseFile(im.s.fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "_test.go") {
			own = f.Name.Name
		}
		byName[f.Name.Name] = append(byName[f.Name.Name], f)
		if im.s.files != nil {
			im.s.files[filepath.ToSlash(name)] = f // for a guard that walks the files too (accessVarWrites)
		}
	}
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}, Defs: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
		Types: map[ast.Expr]types.TypeAndValue{}, Instances: map[*ast.Ident]types.Instance{}}
	if dir == sqliteStoreFolder && len(byName) == 0 {
		return info // built only with the tag sqlitestore; it imports of Zonewiki only the storage interface and leaves (TestOnlyTheTaggedBuildHasTheDriver)
	}
	if own == "" || len(byName) > 2 || len(byName) == 2 && byName[own+"_test"] == nil {
		t.Fatalf("%s holds the packages %v: the guard reads one package and its external tests", dir, slices.Sorted(maps.Keys(byName)))
	}
	pkgPath := "zonewiki/" + dir
	if dir == "." {
		pkgPath = "main"
	}
	conf := types.Config{Importer: im, Error: im.failed}
	pkg, _ := conf.Check(pkgPath, im.s.fset, byName[own], info)
	if ext := byName[own+"_test"]; ext != nil {
		before := im.pkgs[pkgPath]
		im.pkgs[pkgPath] = pkg // the external tests see the package with its tests, as go test builds it
		conf.Check(pkgPath+"_test", im.s.fset, ext, info)
		im.pkgs[pkgPath] = before
	}
	if len(im.errs) > 0 {
		t.Fatalf("%s didn't type-check with its tests (%d errors), so the guard can't tell what a name is:\n%s",
			dir, len(im.errs), strings.Join(im.errs[:min(len(im.errs), 10)], "\n"))
	}
	return info
}
