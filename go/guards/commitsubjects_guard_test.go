package guards

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"testing"
)

// subjectsMade: the functions that make a part of a commit's subject of
// text, each with how many (TestSubjectsAreSaid).
var subjectsMade = map[string]int{
	"internal/commitwords/commitwords.go Word.Say":  1, // the table's words: what a subject is made of
	"internal/history/changes.go AssistantSuffix":   1, // who wrote it through what: the mark and the trailers
	"internal/history/changes.go PartMark":          1, // the same mark of a part of a change across stores
	"internal/history/changes.go WithTrailers":      1, // trailer lines after the subject
	"internal/mcp/mcpargs.go msgSuffix":             1, // the caller's summary: free text after the subject
	"internal/pages/pageopsedit.go ChangePageOp":    1, // the words its callers give ("Update", "Append to", an entry's) before the page's name
	"internal/store/land.go Store.otherStoresNamed": 1, // a said message, another store's paths in it replaced
	"internal/store/land.go asStore":                1, // the message of the landing the store was handed, for who hears of it once landed and a test's Steps
	"internal/store/intent.go Store.replayPart":     1, // the message a part's file recorded, said so by LandSequence
}

// TestSubjectsAreSaid: a commit's subject is said with the table's words
// (commitwords' Say). The compiler refuses a string for one
// (commitwords.Subject); this refuses what it lets through, outside
// subjectsMade: a constant ("Saved it", a constant's name, a part of a
// sum) and a conversion. "" is no words: a store refuses such a message.
// The message of a storage.Landing, which the store hands on as a string,
// is a Subject made one there (string(l.Message)).
//
// Not seen: what a slot holds (PageUpdated.Say("Upload x")), a subject
// filled by json or reflection, a conversion by a generic function's type
// parameter, and a commit git is asked for directly,
// which TestContentIsCommittedByLandOnly holds.
func TestSubjectsAreSaid(t *testing.T) {
	found := map[string][]string{}
	for _, s := range []*source{readTypedSource(t), readTaggedSource(t)} { // a file of both builds is found alike in each
		maps.Copy(found, s.outside(nil, subjectsOfText(t, s)))
	}
	holdTo(t, nil, found, subjectsMade, "a commit's subject made of raw text",
		"Say it with an entry of the table (commitwords.PageUpdated.Say(slug)); a new wording is a new entry in internal/commitwords/commitwords.go.")
}

// subjectsOfText: whether a node of s makes a commit's subject of text
// (TestSubjectsAreSaid). A constant counts once, whole: not again for what
// it is written of.
func subjectsOfText(t *testing.T, s *source) func(ast.Node) bool {
	subject := s.im.pkgs["zonewiki/internal/commitwords"].Scope().Lookup("Subject").Type()
	landing := s.im.pkgs["zonewiki/internal/storage"].Scope().Lookup("Landing").Type()
	message, _, _ := types.LookupFieldOrMethod(landing, false, nil, "Message")
	if message == nil {
		t.Fatal("storage.Landing has no field Message: name what holds a landing's message now, or the guard passes any")
	}
	isSubject := func(e ast.Expr) bool {
		tv := s.info.Types[e]
		return tv.Type != nil && types.Identical(tv.Type, subject)
	}
	isType := func(e ast.Expr) bool { return s.info.Types[e].IsType() }
	said := func(e ast.Expr) bool { // string(a Subject)
		call, ok := e.(*ast.CallExpr)
		return ok && isType(call.Fun) && isSubject(call.Args[0])
	}
	var whole ast.Expr // the constant counted last
	return func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.KeyValueExpr:
			if k, ok := n.Key.(*ast.Ident); ok && s.info.Uses[k] == message {
				return !said(n.Value)
			}
		case *ast.CompositeLit: // of a storage.Landing without its fields' names
			if tv := s.info.Types[n]; types.Identical(tv.Type, landing) && len(n.Elts) > 0 {
				_, keyed := n.Elts[0].(*ast.KeyValueExpr)
				return !keyed
			}
		case *ast.AssignStmt:
			for i, l := range n.Lhs {
				sel, ok := l.(*ast.SelectorExpr)
				if ok && s.info.Uses[sel.Sel] == message && (n.Tok != token.ASSIGN || len(n.Rhs) != len(n.Lhs) || !said(n.Rhs[i])) {
					return true
				}
			}
		}
		e, ok := n.(ast.Expr)
		if !ok || !isSubject(e) || isType(e) || whole != nil && whole.Pos() <= e.Pos() && e.End() <= whole.End() {
			return false
		}
		if v := s.info.Types[e].Value; v != nil {
			whole = e
			return constant.StringVal(v) != ""
		}
		call, ok := e.(*ast.CallExpr)
		return ok && isType(call.Fun)
	}
}
