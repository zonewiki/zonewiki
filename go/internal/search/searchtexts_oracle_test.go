package search_test

// The oracle for E3: search's two texts as they were made before they went
// through the registry of embeds (taskRefsAsTitles and TasksRE, as written
// then), compared byte for byte with SearchText and SemanticText now over
// fixtures and a generated corpus. Kept for the change that made them
// through the registry; removed after it.

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
)

func oracleTaskRefsAsTitles(wk *searchWiki, slug, content string) string {
	ms := tasksyntax.TaskRefRE.FindAllStringSubmatch(content, -1)
	if ms == nil {
		return content
	}
	refs := make([]string, len(ms))
	for i, m := range ms {
		refs[i] = strings.ToLower(m[1])
	}
	tasks := wk.TasksEveryReaderSees(wk.PlaceOf(slug), refs)
	return tasksyntax.TaskRefRE.ReplaceAllStringFunc(content, func(s string) string {
		if t := tasks[strings.ToLower(tasksyntax.TaskRefRE.FindStringSubmatch(s)[1])]; t != nil {
			return mdtext.PlainTaskTitle(t.Title)
		}
		return ""
	})
}

func oracleSearchText(wk *searchWiki, slug, content string) string {
	return textsearch.StripLinkTargets(oracleTaskRefsAsTitles(wk, slug, content))
}

func oracleSemanticText(wk *searchWiki, content, slug string) (string, string) {
	meta, body := mdtext.ParseFrontmatter(oracleTaskRefsAsTitles(wk, slug, content))
	var lead []string
	for _, s := range []string{meta.Tldr, strings.Join(meta.Tags, " ")} {
		if s != "" {
			lead = append(lead, s)
		}
	}
	body = tasksyntax.TasksRE.ReplaceAllString(mdtext.StripH1(body), "")
	if len(lead) > 0 {
		body = strings.Join(lead, "\n") + "\n\n" + body
	}
	return mdtext.PageTitle(content, slug), body
}

func TestSearchTextsAreAsTheOracleSays(t *testing.T) {
	wk := testSearch(t, nil)
	searchWithGroups(t, wk, nil, "alice:dev", "bob")
	own := searchNewTask(t, wk, "alice", "Alice's **own** `code` [x](/page/y)", true)
	team := searchNewTask(t, wk, "alice", "Team task <b>", false)
	bobs := searchNewTask(t, wk, "bob", "Bob's own", true)
	inbox := searchNewTask(t, wk, "bob", "Bob in no list", false, "list", "")
	ids := []string{own.ID, team.ID, bobs.ID, inbox.ID}
	slugs := []string{"main/notes/x", "main/index", "main/wiki-guide", layouttest.Own("alice", "x"), layouttest.Own("bob", "x"), layouttest.Space("dev", "x"), "main/secret/x"}
	frags := []string{"# Title\n\n", "---\ntldr: The gist\ntags: [a, b]\n---\n", "---\ntags: [c]\n---\n# H\n",
		"text ", "\n\n", "`", "```\n", "\n```\n", "    indented\n", "[[tasks: list=team view=open]]", "[[Tasks:list=x]]",
		"[[tasks:]]", "[[tasks: list=mine]]\n", "[[task:ffff0000]]", "[[task:abc]]", "[[task:", "]]", "[[tasks:", "[link](/page/z)",
		"[[Wiki Link]]", "ZONETASKSPLACEHOLDER_0", "" + "0", "- item\n", "## Heading [[task:%s]]\n", "Ünïcode ",
	}
	for _, id := range ids {
		frags = append(frags, "[[task:"+id[:8]+"]]", "[[task:"+strings.ToUpper(id[:8])+"]]", "[[task:"+id+"]]", "[[task:"+id[:4]+"]]")
	}
	texts := []string{
		"", "plain", "# T\n\n[[tasks: list=team]]\n\nSee [[task:" + own.ID[:8] + "]] and [[task:" + team.ID[:8] + "]].\n\n```\n[[task:" + bobs.ID[:8] + "]]\n[[tasks: x]]\n```\n",
		"---\ntldr: Short\ntags: [t1]\n---\n# T\n\n[[tasks:[[task:" + team.ID[:8] + "]]]]\n", // a [[task:…]] joined across a removed [[tasks: …]]
		"[[task:[[tasks: list=x]]" + team.ID[:8] + "]]", "# [[task:" + team.ID[:8] + "]]\n",
	}
	r := rand.New(rand.NewSource(3))
	for range 1500 {
		var b strings.Builder
		for range 1 + r.Intn(12) {
			f := frags[r.Intn(len(frags))]
			if strings.Contains(f, "%s") {
				f = fmt.Sprintf(f, ids[r.Intn(len(ids))][:8])
			}
			b.WriteString(f)
		}
		texts = append(texts, b.String())
	}
	n, titled := 0, map[string]int{}
	for _, text := range texts {
		for _, slug := range slugs {
			n++
			for _, title := range []string{"Alice's", "Team task", "Bob's own", "Bob in no list"} {
				if strings.Contains(wk.SearchText(slug, text), title) {
					titled[title+" @ "+slug]++
				}
			}
			if got, want := wk.SearchText(slug, text), oracleSearchText(wk, slug, text); got != want {
				t.Errorf("SearchText(%q, %q):\n got %q\nwant %q", slug, text, got, want)
			}
			gt, gb := wk.SemanticText(text, slug)
			wt, wb := oracleSemanticText(wk, text, slug)
			if gt != wt || gb != wb {
				t.Errorf("SemanticText(%q, %q):\n got %q %q\nwant %q %q", text, slug, gt, gb, wt, wb)
			}
		}
	}
	t.Logf("%d texts × pages compared; titles given: %v", n, titled)
	if titled["Team task @ main/notes/x"] == 0 || titled["Alice's @ ~/alice/home/x"] == 0 {
		t.Errorf("the corpus gives no task's title: %v", titled)
	}
}
