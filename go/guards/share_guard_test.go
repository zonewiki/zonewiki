package guards

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// shareDoor: the one file that answers a share link, whoever asks.
const shareDoor = "internal/web/shareweb.go"

// shareDoorAsks: all of the wiki that file asks.
var shareDoorAsks = regexp.MustCompile(`^sv\.wk\.(Pages\.OpenShare|Store\.Settings|Store\.Cfg\.ShareLinks)\b`)

// shareDoorOwn: the server's methods that file declares, and no other does.
// shareDoorServer: all of the server that it asks: those, the wiki (then
// shareDoorAsks) and its slots, the
// pages' and the files'. byShare holds every route to one way, and
// shareMade asks OpenShare in it; sharePage (a page's link, a folder's start and
// each page of it) and shareFile make what it sends, a page and an open file of
// OpenShare's; shareSays and shareDrawn are the
// frame; shareRoutes and shareExempt ask the switch.
const shareDoorOwn = `byShare|shareRoutes|shareExempt|shareMade|sharePage|shareFile|shareSays|shareDrawn`

var (
	shareDoorOwnRE  = regexp.MustCompile(`^(` + shareDoorOwn + `)$`)
	shareDoorServer = regexp.MustCompile(`^sv(\.(wk|shareSlots|shareFileSlots|` + shareDoorOwn + `)\b| \*Server\))`)
)

// shareDoorNever: what it doesn't name, and why.
var shareDoorNever = map[string]string{
	"newReq": "asks as the request's session", "userOf": "asks as the request's session", "AsUser": "asks as a user",
	"readSession": "reads a cookie", "signedIn": "reads a cookie", "Cookie": "reads a cookie", "Cookies": "reads a cookie", "SetCookie": "sets a cookie",
	"page": "draws the wiki's frame", "drawView": "draws the wiki's frame", "renderMd": "renders for a user",
	"serverError": "logs the address", "partUnread": "logs the address", "RequestURI": "is the address", "String": "may be the address",
	"FindShare": "finds a link without what it shows", "Shares": "lists the links",
	// These four answer whoever asks, nobody too.
	"ListedAround": "names pages to anyone", "PagesAround": "names pages to anyone", "MarkLabel": "names a space to anyone", "OfferedTitle": "names a space to anyone",
}

// shareFaults: what is wrong with the file text at path (from go/) as to
// share links, and how many routes of theirs it registers.
func shareFaults(t *testing.T, path, text string) (faults []string, routes int) {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, text, parser.SkipObjectResolution) // without its comments
	if err != nil {
		t.Fatal(err)
	}
	door := filepath.ToSlash(path) == shareDoor
	fault := func(n ast.Node, why string) { faults = append(faults, fset.Position(n.Pos()).String()+": "+why) }
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			sel, ok := n.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "HandleFunc" || len(n.Args) != 2 {
				return true
			}
			lit, ok := n.Args[0].(*ast.BasicLit)
			if !ok {
				return true
			}
			pattern, _ := strconv.Unquote(lit.Value)
			_, at, _ := strings.Cut(pattern, "/")
			if door {
				routes++
			}
			if isShare := at == "share" || strings.HasPrefix(at, "share/"); isShare != door {
				fault(n, "the share links' routes, and no others, are registered in "+shareDoor)
			} else if door && !byShareCall(n.Args[1]) {
				fault(n, "a share link's route goes through byShare")
			}
		case *ast.FuncDecl:
			if n.Recv != nil && !door && shareDoorOwnRE.MatchString(n.Name.Name) {
				fault(n, n.Name.Name+" is declared in "+shareDoor+" alone")
			}
		case *ast.Ident:
			if n.Name == "OpenShare" && !door && !strings.HasPrefix(filepath.ToSlash(path), "internal/pages/") {
				fault(n, "OpenShare is asked in "+shareDoor+" alone")
			}
			if why := shareDoorNever[n.Name]; door && why != "" {
				fault(n, n.Name+" "+why)
			}
		}
		return true
	})
	if door {
		var code bytes.Buffer
		if err := printer.Fprint(&code, fset, f); err != nil {
			t.Fatal(err)
		}
		for _, at := range regexp.MustCompile(`[\w.]*\bwk\b`).FindAllStringIndex(code.String(), -1) {
			if rest := code.String()[at[0]:]; !shareDoorAsks.MatchString(rest) {
				line, _, _ := strings.Cut(rest, "\n")
				faults = append(faults, path+": it asks the wiki "+line)
			}
		}
		for _, at := range regexp.MustCompile(`\bServer\b`).FindAllStringIndex(code.String(), -1) {
			if !strings.HasSuffix(code.String()[:at[0]], "(sv *") {
				faults = append(faults, path+": the server is called sv there, and by no other name")
			}
		}
		for _, at := range regexp.MustCompile(`\bsv\b`).FindAllStringIndex(code.String(), -1) {
			if rest := code.String()[at[0]:]; !shareDoorServer.MatchString(rest) {
				line, _, _ := strings.Cut(rest, "\n")
				faults = append(faults, path+": it asks the server "+line)
			}
		}
	}
	return faults, routes
}

// byShareCall: e is sv.byShare(…).
func byShareCall(e ast.Expr) bool {
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "byShare"
}

// A share link opens the wiki to someone without an account, so its routes
// are in one file, each behind byShare, which asks OpenShare and nothing
// else, and logs no address: that is all it takes to open a link.
func TestShareLinksHaveOneDoor(t *testing.T) {
	routes := 0
	for _, path := range packagePaths(t) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		text, err := readGo(path)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.ToSlash(path) == shareDoor && !bytes.Contains(text, []byte("withAsker(r, letIn(s, access.Nobody()), \"\")")) {
			t.Errorf("%s: its requests aren't asked as nobody", path)
		}
		faults, n := shareFaults(t, path, string(text))
		routes += n
		for _, f := range faults {
			t.Error(f)
		}
	}
	if routes == 0 {
		t.Error("no route of the share links was found: the guard sees nothing")
	}
}

func TestAShareLinksDoorElsewhereIsFound(t *testing.T) {
	const other = "internal/web/pageweb.go"
	for _, c := range []struct {
		path, body, fault string // "": none
	}{
		{shareDoor, `mux.HandleFunc("GET /share/{token}", sv.byShare(sv.sharePage))`, ""},
		{shareDoor, `mux.HandleFunc("GET /share/{token}", sv.x)`, "byShare"},
		{shareDoor, `mux.HandleFunc("GET /pages", sv.byShare(sv.x))`, "no others"},
		{shareDoor, `sv.wk.Pages.OpenShare(ctx, token, rest, host)`, ""},
		{shareDoor, `s := sv.wk.Store.Settings() // sv.wk.Pages.X`, ""},
		{shareDoor, `mux.HandleFunc("GET /share/{token}/file/{name}", sv.serveUpload)`, "byShare"},
		{shareDoor, `sv.wk.Shared.OpenUpload(p, name)`, "asks the wiki"},
		{shareDoor, `sv.wk.Pages.PageText(slug)`, "asks the wiki"},
		{shareDoor, `sv.wk.Access.Sees(p, a)`, "asks the wiki"},
		{shareDoor, `wk := sv.wk`, "asks the wiki"},
		{shareDoor, `x := sv.wk.Pages`, "asks the wiki"},
		{shareDoor, `rq := sv.newReq(r)`, "newReq"},
		{shareDoor, `sv.pageText(w, r)`, "asks the server"},
		{shareDoor, `s := sv`, "asks the server"},
		{shareDoor, `sv.shareOffer(rq, slug, at)`, "asks the server"},
		{shareDoor, `}; func (s *Server) shareX() { s.pageText()`, "is called sv"},
		{shareDoor, `x := (*Server).pageText`, "is called sv"},
		{shareDoor, `}; type wide = Server; func (s *wide) shareX() { s.pageText()`, "is called sv"},
		{other, `}; func (s *Server) shareDrawn() {`, "is declared in"},
		{shareDoor, `free, err := sv.shareSlots.Wait(ctx, token)`, ""},
		{shareDoor, `turns := sv.shareFileSlots`, ""},
		{shareDoor, `mux.HandleFunc("GET /share/{token}/page/{rest...}", sv.pageView)`, "byShare"},
		{shareDoor, `serverError(w, r, err)`, "logs the address"},
		{shareDoor, `x := ac.PagesAround(p)`, "PagesAround"},
		{other, `mux.HandleFunc("GET /share/{token}/x", sv.byShare(sv.x))`, "no others"},
		{other, `mux.HandleFunc("GET /pages", sv.x)`, ""},
		{other, `mux.HandleFunc("GET /shared", sv.x)`, ""},
		{other, `o, err := sv.wk.Pages.OpenShare(ctx, token, rest, host)`, "OpenShare is asked"},
	} {
		faults, _ := shareFaults(t, c.path, "package p\n\nfunc f() {\n"+c.body+"\n}\n")
		if c.fault == "" && len(faults) > 0 || c.fault != "" && !slices.ContainsFunc(faults, func(f string) bool { return strings.Contains(f, c.fault) }) {
			t.Errorf("%s in %s: %q, want one of %q", c.body, c.path, faults, c.fault)
		}
	}
}
