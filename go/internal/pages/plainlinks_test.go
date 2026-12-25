package pages

import (
	"errors"
	"html"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// plainLinksCase: a text written at from, rebased for to (moves: the
// move's), what it becomes and the links it made plain, as written.
type plainLinksCase struct {
	text, from, to string
	moves          map[string]string
	want           string
	plain          []string
}

// plainLinksCheck: each case rebased under the wiki's settings (nil
// where noSettings), its text and its list as wanted.
func plainLinksCheck(t *testing.T, cn *Pages, noSettings bool, cases []plainLinksCase) {
	t.Helper()
	s := cn.Settings()
	if noSettings {
		s = nil
	}
	for _, c := range cases {
		got, plain := cn.rebaseLinks(s, c.text, c.from, c.to, c.moves)
		if got != c.want || !slices.Equal(plain, c.plain) {
			t.Errorf("%s → %s, %q:\n got %q %q\nwant %q %q", c.from, c.to, c.text, got, plain, c.want, c.plain)
		}
	}
}

// A moved page's bare wikilink is rebased where every reader of its new
// place sees the target's (alice's home: alice is in dev; main's, which
// everyone sees); written as its words where not (ops: bob isn't in
// dev), "|w" as w, an embed (one "!" before it, not escaped) as its
// label too, its label's HTML and table bar kept as text; and listed, as written, in
// the order of the text. A page that stays keeps a link to a moved page
// as written where its readers don't see where it went, and lists
// nothing; nor does a move within one space.
func TestPlainLinksByWhoSeesTheTarget(t *testing.T) {
	t.Parallel()
	cn := linksReadersWiki(t)
	const text = "[[plan]] [[plan|w]] ![[img]] [[/main/x]] [[plan|<b>x</b> & y|z]] [[plan|# h]]"
	plainLinksCheck(t, cn, false, []plainLinksCase{
		{text: text, from: "dev/notes/p", to: "ops/p",
			want:  `plan w img [[/main/x]] \<b\>x\</b\> \& y\|z \# h`,
			plain: []string{"[[plan]]", "[[plan|w]]", "[[img]]", "[[plan|<b>x</b> & y|z]]", "[[plan|# h]]"}},
		{text: "[[plan]] [[plan|w]] ![[plan]]", from: "dev/notes/p", to: "~/alice/home/p", want: "[[/dev/plan]] [[/dev/plan|w]] ![[/dev/plan]]"},
		{text: `\![[plan]] !![[plan]]`, from: "dev/notes/p", to: "ops/p", want: `\!plan !plan`, plain: []string{"[[plan]]", "[[plan]]"}},
		{text: "[[x]]", from: "main/p", to: "dev/p", want: "[[/main/x]]"},
		{text: "[[/dev/plan]]", from: "main/q", to: "main/q", moves: map[string]string{"dev/plan": "ops/plan"}, want: "[[/dev/plan]]"},
		{text: "[[/dev/plan]]", from: "~/alice/home/q", to: "~/alice/home/q", moves: map[string]string{"dev/plan": "ops/plan"}, want: "[[/ops/plan]]"},
		{text: "[[plan]]", from: "dev/notes/p", to: "dev/q", want: "[[plan]]"},
		{text: "[[b]] [[c]]", from: "dev/a", to: "ops/a", moves: map[string]string{"dev/a": "ops/a", "dev/b": "ops/b", "dev/c": "main/c"}, want: "[[b]] [[/main/c]]"},
	})
	// The label renders as the link's words did: its HTML as text.
	if got := render.Markdown(`\<b\>x\</b\> \& y`, &render.Env{}, true); !strings.Contains(got, "&lt;b&gt;x&lt;/b&gt; &amp; y") {
		t.Errorf("the plain label renders %q", got)
	}
}

// A plain label renders as its characters wherever on the page it lands,
// a line's start included: nothing in it opens a block (a fence, a list,
// a rule, a heading, a definition), raw HTML, a span that reaches past it
// (code, emphasis, math), a link (a URL, a mention), and the text after
// it renders as before.
func TestPlainLinksLabelRendersAsText(t *testing.T) {
	t.Parallel()
	cn := linksReadersWiki(t)
	for _, label := range []string{"```", "~~~", "* a", "***", "___", "- a", "1) a", "2. a", ": d", "# h", "> q", "=",
		`x\<b>`, `x\<img src=x onerror=alert(1)>`, "<b>x</b>", "`a", "*a", "_a", "~~a", "$a", "&amp;",
		"https://x.org/a", "www.x.org", "a@x.org", "@bob", "a | b", `a\`, "(a), b; c? d/e 5%"} {
		got, _ := cn.rebaseLinks(cn.Settings(), "[[plan|"+label+"]] after*b$\n", "dev/notes/p", "ops/p", nil)
		want := "<p>" + html.EscapeString(label) + " after*b$</p>"
		if out := strings.TrimSpace(render.Markdown(got, &render.Env{}, false)); out != want {
			t.Errorf("label %q, written %q, renders\n%s\nwant\n%s", label, got, out, want)
		}
	}
}

// A label written plain makes no link with the text around it: no
// markdown link of a "[..]" before it and a "(" that starts it, no
// wikilink, embed or reference link of brackets around it.
func TestPlainLinksContextFormsNoLink(t *testing.T) {
	t.Parallel()
	cn := linksReadersWiki(t)
	for _, text := range []string{"[see][[plan|(dev/plan]])", "[[[[plan]]]]", "[[[plan]]]\n\n[plan]: /x", "[see][[[plan]]]\n\n[plan]: /x",
		"![[plan|![[plan]]]]", "[[a [[plan]] b]]", "[[a [[plan]] [[plan|c]]]]", "\\[[[[plan]]]]"} {
		got, _ := cn.rebaseLinks(cn.Settings(), text, "dev/notes/p", "ops/p", nil)
		if out := render.Markdown(got, &render.Env{}, false); strings.Contains(out, "<a") || strings.Contains(out, "<img") {
			t.Errorf("%q written %q renders a link:\n%s", text, got, out)
		}
		for _, ix := range mdtext.WikilinkRE.FindAllStringIndex(got, -1) {
			if !escapedAt(got, ix[0]) {
				t.Errorf("%q written %q has the wikilink %q", text, got, got[ix[0]:ix[1]])
			}
		}
	}
}

// Where who reads the target can't be known, or nobody does, the link is
// written plain: an ended space, one whose file can't be read, a removed
// user's space, no settings at all. A relative href judged so leads to
// no page and is listed too.
func TestPlainLinksFailClosed(t *testing.T) {
	t.Parallel()
	for _, file := range []string{"members = alice:owns, carol\nended = yes\n", "members = alice, carol\nlisted = often\n"} {
		cn := linksReadersWiki(t)
		accesstest.WriteSpace(t, cn.Access, "dev", file)
		plainLinksCheck(t, cn, false, []plainLinksCase{
			{text: "[[plan|p]]", from: "dev/notes/p", to: "~/alice/home/p", want: "p", plain: []string{"[[plan|p]]"}},
		})
	}
	cn := linksReadersWiki(t)
	plainLinksCheck(t, cn, false, []plainLinksCase{
		{text: "[[plan]]", from: "~/zed/home/p", to: "~/alice/home/p", want: "plan", plain: []string{"[[plan]]"}},
	})
	plainLinksCheck(t, cn, true, []plainLinksCase{
		{text: "[[plan]] [i](../plan.md)", from: "dev/notes/p", to: "~/alice/home/p", want: "plan [i](../plan.md)", plain: []string{"[[plan]]", "../plan.md"}},
		{text: "[[plan]]", from: "dev/notes/p", to: "dev/q", want: "[[plan]]"},
	})
}

// The main space is judged as any: where its list doesn't take in every
// reader of where a page goes, a wikilink to a main page is its words
// and a relative href to one leads to no page there, both listed; where
// it takes in everyone, both are rebased.
func TestPlainLinksMainJudgedAsAny(t *testing.T) {
	t.Parallel()
	open := linksReadersWiki(t)
	plainLinksCheck(t, open, false, []plainLinksCase{
		{text: "[[x]] [y](x.md)", from: "main/p", to: "dev/p", want: "[[/main/x]] [y](/page/main/x)"},
	})
	closed := linksReadersWiki(t)
	accesstest.WriteSpace(t, closed.Access, "main", "members = alice:owns\n")
	plainLinksCheck(t, closed, false, []plainLinksCase{
		{text: "[[x]] [y](x.md)", from: "main/p", to: "dev/p", want: "x [y](../x.md)", plain: []string{"[[x]]", "x.md"}},
	})
}

// A move's yes is to the links it makes plain: a link put on the page
// between the question and the write asks again, nothing moved; the yes
// to that question moves it, its links plain. A move within one space
// asks nothing.
func TestPlainLinksYesBindsTheWrite(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("the page changed on disk, as the files' store keeps it")
	}
	cn := linksReadersWiki(t)
	storetest.GitOn(t, cn.Store)
	accesstest.PutFile(t, cn.Access, "dev/notes/p.md", []byte("# P\n\n[[plan]]\n"))
	alice := access.AsUser("alice")
	if err := cn.CheckTarget(alice, "dev/notes/p", "dev/q", ""); err != nil {
		t.Fatalf("within dev: %v", err)
	}
	yes := yesTo(cn, alice, "dev/notes/p", "ops/p")
	if yes == "" {
		t.Fatal("no question for a move to ops")
	}
	accesstest.PutFile(t, cn.Access, "dev/notes/p.md", []byte("# P\n\n[[plan]] [[roadmap]]\n"))
	ph := sharedtest.HoldPages(t, cn)
	_, err := cn.MovePage(ph, alice, cn.SafePath("dev/notes/p"), cn.SafePath("ops/p"), "dev/notes/p", "ops/p", "Move", nil, cn.movedAcross(false, "dev/notes/p", "ops/p"), yes)
	var ask *shared.AskError
	if !errors.As(err, &ask) || ask.Digest() == yes || !strings.Contains(ask.Facts, "[[roadmap]]") {
		t.Fatalf("a link added since: %v", err)
	}
	if accesstest.Text(cn.Access, "ops/p.md") != "" || !strings.Contains(accesstest.Text(cn.Access, "dev/notes/p.md"), "[[roadmap]]") {
		t.Fatal("moved without a yes to its links")
	}
	if _, err := cn.MovePage(ph, alice, cn.SafePath("dev/notes/p"), cn.SafePath("ops/p"), "dev/notes/p", "ops/p", "Move", nil, cn.movedAcross(false, "dev/notes/p", "ops/p"), ask.Digest()); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(cn.Access, "ops/p.md"); got != "# P\n\nplan roadmap\n" {
		t.Errorf("moved: %q", got)
	}
}

// A move's first question (CheckTarget's, before anything is read for
// the write: moveAsk) lists the links it makes plain, after who sees the
// page there and who no longer does (carol, in dev, loses it; bob, in
// ops, gains it).
func TestPlainLinksFirstQuestionListsThem(t *testing.T) {
	t.Parallel()
	cn := linksReadersWiki(t)
	storetest.GitOn(t, cn.Store)
	accesstest.PutFile(t, cn.Access, "dev/notes/p.md", []byte("# P\n\n[[plan]]\n"))
	err := cn.CheckTarget(access.AsUser("alice"), "dev/notes/p", "ops/p", "")
	var ask *shared.AskError
	if !errors.As(err, &ask) {
		t.Fatalf("a move to ops: %v", err)
	}
	text := ask.Text()
	who, plain := strings.Index(text, "bob"), strings.Index(text, "Links on it to pages not everyone in ")
	if who < 0 || plain < who || !strings.HasSuffix(text, " sees become plain text or lead to no page: [[plan]].") || !strings.Contains(ask.Facts, `plain "dev/notes/p" "[[plan]]"`) {
		t.Errorf("asked: %q\nfacts: %q", text, ask.Facts)
	}
}

// A note appended to a page whose readers don't all see what its links
// point to asks first, its question listing them (Alice's home's page
// isn't seen by carol, in dev): without a yes nothing is written; a yes
// to a question asked before a link was added asks again, nothing
// written; the yes to the question of the note as it is writes the links
// as their words.
func TestPlainLinksAppendAsked(t *testing.T) {
	t.Parallel()
	const note = "~/alice/home/2026-12-01_10-00-00_idea"
	alice := access.AsUser("alice")
	pg := linksReadersWiki(t)
	storetest.GitOn(t, pg.Store)
	accesstest.PutFile(t, pg.Access, note+".md", []byte("# Idea\n\n[[plan]]\n"))
	accesstest.PutFile(t, pg.Access, "~/alice/home/plan.md", []byte("# Plan\n"))
	accesstest.PutFile(t, pg.Access, "dev/d.md", []byte("# D\n"))
	ph := sharedtest.HoldPages(t, pg)
	unchanged := func(what string) {
		t.Helper()
		if got := accesstest.Text(pg.Access, "dev/d.md"); got != "# D\n" {
			t.Errorf("%s: written: %q", what, got)
		}
	}
	var ask *shared.AskError
	_, _, _, err := pg.AppendQuicknote(ph, alice, note, "dev/d", "Idea", "", "")
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "plain text or lead to no page: [[plan]].") || !strings.Contains(ask.Facts, `plain "`+note+`" "[[plan]]"`) {
		t.Fatalf("no yes: %v", err)
	}
	unchanged("no yes")
	old := ask.Digest()
	accesstest.PutFile(t, pg.Access, note+".md", []byte("# Idea\n\n[[plan]] [[late]]\n"))
	_, _, _, err = pg.AppendQuicknote(ph, alice, note, "dev/d", "Idea", "", old)
	if !errors.As(err, &ask) || !strings.Contains(ask.Text(), "plain text or lead to no page: [[plan]], [[late]].") {
		t.Fatalf("a link added since the yes: %v", err)
	}
	unchanged("a link added since the yes")
	if _, _, _, err := pg.AppendQuicknote(ph, alice, note, "dev/d", "Idea", "", noteAcrossAppendYes(pg, alice, note, "dev/d", "Idea")); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(pg.Access, "dev/d.md"); !strings.HasSuffix(got, "## Idea\n\nplan late\n") {
		t.Errorf("appended: %q", got)
	}
}
