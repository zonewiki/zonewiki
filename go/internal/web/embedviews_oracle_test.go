package web

// The oracle for E3: renderMd and renderNotes as they ran before the views
// (the [[tasks: …]] and [[task:…]] steps called in a row, the web's own
// copy of the task reference's pattern), compared byte for byte with the
// views over the golden texts and a generated corpus, for a visitor, a
// signed-in reader, sharing mode and none, with and without a page, the
// settings dialog and the side column. Kept for the change that made the
// views; removed after it.

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki/wikitest"
)

var oracleTaskRefMaskedRE = regexp.MustCompile("\ue002(\\d+)\ue003|" + `\[\[task:([0-9a-fA-F][0-9a-fA-F-]{3,35})\]\]`)

func oracleMaskTaskRefs(text string) (string, []string) {
	var refs []string
	text = oracleTaskRefMaskedRE.ReplaceAllStringFunc(text, func(m string) string {
		g := oracleTaskRefMaskedRE.FindStringSubmatch(m)
		if g[2] == "" {
			refs = append(refs, m)
		} else {
			refs = append(refs, strings.ToLower(g[2]))
		}
		return "\ue002" + strconv.Itoa(len(refs)-1) + "\ue003"
	})
	return text, refs
}

func (sv *Server) oracleRenderMd(rq *shared.Req, text string, o RenderOpts) string {
	meta, text := mdtext.ParseFrontmatter(text)
	fmHTML := renderFrontmatterHTML(meta, !o.HideTags, !o.HideTldr)
	text, stash := mdtext.MaskCode(text)
	text, embeds := sv.processTasksEmbeds(rq, text, o.Page, o.EditSlug != "" && o.EditSlug == o.Page)
	text, refs := oracleMaskTaskRefs(text)
	text = mdtext.UnmaskCode(render.EscapeWikilinkPipes(text), stash)
	from := renderFrom(sv.wk.Store.Layout(), o) // where the wiki's own render resolves from: the page's space, or nowhere
	env := &render.Env{EditSlug: o.EditSlug, SectionKeys: o.SectionKeys, SectionChips: sv.sectionTaskChips(rq, o.SectionTasks), Host: requestHost(rq),
		HeadingIDs: o.HeadingIDs, Wikilink: sv.wikilinker(rq, nil, from, o.Page), TOC: o.TOC, Links: o.Links, Uploads: sv.uploadLinks(o.Rel),
		Refuses: hrefRefuser(from)}
	if o.Page != "" {
		env.Mention = sv.wk.News.MentionChips(rq, o.Page)
	}
	result := sv.markdown(nil, text, env, false)
	result = sv.injectTaskRefs(rq, result, refs)
	if o.TOC != nil {
		sv.tocTaskRefs(rq, *o.TOC, refs)
	}
	if len(embeds) > 0 {
		result = injectTasksEmbeds(result, embeds)
	}
	return fmHTML + result + sv.renderSourcesHTML(rq, meta.Sources, result, env, from)
}

func (sv *Server) oracleRenderNotes(rq *shared.Req, texts []string, lineBreaks bool) []string {
	from := place.FromNowhere(place.SpaceStores)
	links, chips := sv.wikilinker(rq, nil, from, ""), sv.wk.News.MentionChips(rq, "")
	out := make([]string, len(texts))
	for i, text := range texts {
		text, stash := mdtext.MaskCode(text)
		text, refs := oracleMaskTaskRefs(text)
		text = mdtext.UnmaskCode(render.EscapeWikilinkPipes(text), stash)
		result := sv.markdown(nil, text, &render.Env{Host: requestHost(rq), HeadingIDs: render.HeadingNoID, Wikilink: links, Mention: chips, LineBreaks: lineBreaks, NoStyle: true, Refuses: hrefRefuser(from)}, false)
		out[i] = sv.injectTaskRefs(rq, result, refs)
	}
	return out
}

func goldenTexts(t *testing.T) []string {
	f, err := os.Open("../../testdata/golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		Cases []map[string]json.RawMessage `json:"cases"`
	}
	if err := json.NewDecoder(zr).Decode(&golden); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range golden.Cases {
		var text string
		_ = json.Unmarshal(c["text"], &text)
		out = append(out, text)
	}
	return out
}

func TestEmbedViewsRenderAsTheOracleSays(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	wikitest.Clock(t, wk, time.Date(2026, 3, 4, 10, 0, 0, 0, time.Local))
	wikitest.WithUsers(t, wk, "alice", "bob")
	sv := web(wk)
	if sv.tasksRE != tasksyntax.TasksRE || sv.taskRefMaskedRE.String() != oracleTaskRefMaskedRE.String() {
		t.Fatalf("the views' patterns: %q, %q", sv.tasksRE, sv.taskRefMaskedRE)
	}
	var own *access.Task
	var team *access.Task
	var done *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		own = wikitest.NewTask(ph, t, wk, "alice", "Alice's **own** <b>", true)
		team = wikitest.NewTask(ph, t, wk, "alice", "Team task ZONETASKSPLACEHOLDER_0", false, "due_date", "2026-03-01")
		done = wikitest.NewTask(ph, t, wk, "bob", "Bob's", false)
	})
	_ = done
	ids := []string{own.ID, team.ID, done.ID}
	frags := []string{"# Title\n\n", "---\ntldr: The gist\ntags: [a, b]\nsources: [\"[s](http://x)\"]\n---\n", "## Heading\n", "## About [[task:%s]]\n",
		"text ", "\n\n", "`", "```\n", "\n```\n", "    indented\n", "[[tasks: list=team view=open]]", "[[Tasks:list=nolist]]", "[[tasks:]]",
		"[[tasks: list=mine]]\n", "[[tasks: list=inbox]]", "\n[[tasks: list=team]]\n", "[[task:ffff0000]]", "[[task:abc]]", "[[task:", "]]",
		"[link](/page/z)", "[[Wiki Link]]", "[[index|home]]", "ZONETASKSPLACEHOLDER_0", "ZONETASKSPLACEHOLDER_1", "\ue002" + "0\ue003", "\ue002" + "9\ue003",
		"- item\n", "- [[task:%s]]\n", "- [ ] box\n", "> quote [[task:%s]]\n", "| a | [[task:%s]] |\n|---|---|\n", "@alice ", "Ünïcode ",
	}
	for _, id := range ids {
		frags = append(frags, "[[task:"+id[:8]+"]]", "[[task:"+strings.ToUpper(id[:8])+"]]")
	}
	texts := goldenTexts(t)
	n := len(texts)
	r := rand.New(rand.NewSource(5))
	for range 400 {
		var b strings.Builder
		for range 1 + r.Intn(10) {
			f := frags[r.Intn(len(frags))]
			if strings.Contains(f, "%s") {
				f = fmt.Sprintf(f, ids[r.Intn(len(ids))][:8])
			}
			b.WriteString(f)
		}
		texts = append(texts, b.String())
	}
	reqs := map[string]func() *shared.Req{
		"visitor": func() *shared.Req { return &shared.Req{User: access.AsUser(store.Visitor)} },
		"alice":   func() *shared.Req { return &shared.Req{User: access.AsUser("alice")} },
		"bob":     func() *shared.Req { return &shared.Req{User: access.AsUser("bob"), Sharing: true} },
		"none":    func() *shared.Req { return &shared.Req{} },
	}
	compared, seen := 0, map[string]int{}
	for name, rq := range reqs {
		for _, text := range texts {
			for oi, o := range []RenderOpts{{}, {Page: "main/notes/x"}, {Page: "main/notes/x", EditSlug: "main/notes/x", HeadingIDs: render.HeadingAsID},
				{Page: layouttest.Own("alice", "x"), EditSlug: layouttest.Own("alice", "x"), HeadingIDs: render.HeadingPID}} {
				var toc1, toc2 []render.TOCEntry
				o1, o2 := o, o
				if oi >= 2 {
					o1.TOC, o2.TOC = &toc1, &toc2
				}
				got, want := sv.renderMd(rq(), text, o1), sv.oracleRenderMd(rq(), text, o2)
				compared++
				if strings.Contains(got, `class="tasks-app"`) {
					seen[name+" list"]++
				}
				if strings.Contains(got, "task-ref-title") {
					seen[name+" chip"]++
				}
				if got != want || !reflect.DeepEqual(toc1, toc2) {
					t.Fatalf("%s %d %q:\n got %q %v\nwant %q %v", name, oi, text, got, toc1, want, toc2)
				}
			}
			for _, lb := range []bool{false, true} {
				got, want := sv.renderNotes(rq(), notesFrom6b2c(place.FromNowhere(place.SpaceStores), text, text+"x"), lb), sv.oracleRenderNotes(rq(), []string{text, text + "x"}, lb)
				compared++
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("notes %s %q:\n got %q\nwant %q", name, text, got, want)
				}
			}
		}
	}
	t.Logf("%d golden and %d generated texts, %d renders compared; lists and chips shown: %v", n, len(texts)-n, compared, seen)
	if seen["alice list"] == 0 || seen["alice chip"] == 0 || seen["visitor list"] != 0 {
		t.Errorf("lists and chips shown: %v", seen)
	}
}
