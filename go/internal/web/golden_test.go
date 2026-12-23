package web

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/textsearch"
	"zonewiki/internal/wiki/wikitest"
)

// goldenPageLinkRE: a markdown link to a page by its address.
var goldenPageLinkRE = regexp.MustCompile(`\]\(/page/([^)])`)

// The text functions' answers on every string in Zonewiki's tests of 2026-10
// and some edge cases, recorded then from the Python Zonewiki before it was
// removed: they still give them. The browser's copies of some of them
// (public/js/mdtext.js) are held to the same file by
// tests/test_text_parity.py, so the two sides can't drift apart. A
// deliberate change to one of them changes its cases here too:
// ZONE_GOLDEN_UPDATE=1 go test -run TestGolden writes what they give now
// (check the mismatches it logs first).
func TestGolden(t *testing.T) {
	wk := wikitest.New(t, nil) // with settings: links are rewritten in the main space, which a wiki without settings has none of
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
		Now   string                       `json:"now"`
		Today string                       `json:"today"`
		Cases []map[string]json.RawMessage `json:"cases"`
	}
	if err := json.NewDecoder(zr).Decode(&golden); err != nil {
		t.Fatal(err)
	}
	at, _ := time.ParseInLocation("2006-01-02T15:04:05", golden.Now, time.Local)
	wikitest.Clock(t, wk, at)
	day, _ := time.ParseInLocation("2006-01-02", golden.Today, time.Local)

	update := os.Getenv("ZONE_GOLDEN_UPDATE") == "1"
	failures := map[string]int{}
	var c map[string]json.RawMessage
	check := func(name, text string, got any, raw json.RawMessage) {
		// Through JSON both, so Go's types compare as Python's.
		gb, _ := json.Marshal(got)
		var g, w any
		_ = json.Unmarshal(gb, &g)
		_ = json.Unmarshal(raw, &w)
		if reflect.DeepEqual(g, w) {
			return
		}
		if failures[name]++; failures[name] <= 3 || update {
			t.Errorf("%s(%q):\n got %s\nwant %s", name, text, gb, raw)
		}
		if update {
			c[name] = gb
		}
	}
	for _, c = range golden.Cases {
		var text string
		_ = json.Unmarshal(c["text"], &text)
		slug := "folder/sub/page"
		sections := render.PageSections(text)
		check("split_sections", text, sections, c["split_sections"])
		var ranges []any
		for i := 0; i <= len(sections); i++ {
			if s, e, ok := render.SectionRange(text, i); ok {
				ranges = append(ranges, []int{s, e})
			} else {
				ranges = append(ranges, nil)
			}
		}
		check("section_char_range", text, ranges, c["section_char_range"])
		// Whatever the text, each ✎ has its section.
		_, shown := mdtext.ParseFrontmatter(mdtext.StripH1(text))
		if n := strings.Count(web(wk).markdown(nil, shown, &render.Env{EditSlug: "p"}, false), `class="section-edit-btn"`); n != len(sections)-1 {
			t.Errorf("%d ✎ for %d sections: %q", n, len(sections)-1, text)
		}
		meta, body := mdtext.ParseFrontmatter(text)
		m := map[string]any{}
		if meta.Tags != nil {
			m["tags"] = meta.Tags
		}
		if meta.Tldr != "" {
			m["tldr"] = meta.Tldr
		}
		if meta.Sources != nil {
			m["sources"] = meta.Sources
		}
		check("parse_frontmatter", text, []any{m, body}, c["parse_frontmatter"])
		masked, stash := mdtext.MaskCode(text)
		if stash == nil {
			stash = []string{}
		}
		check("mask_code", text, []any{masked, stash}, c["mask_code"])
		check("page_title", text, mdtext.PageTitle(text, "some-slug"), c["page_title"])
		check("strip_h1", text, mdtext.StripH1(text), c["strip_h1"])
		// checkboxes, toggle and toggle_notes are the browser's alone (its
		// count by lines, for a card's subtasks): tests/test_text_parity.py.
		check("to_slug", text, mdtext.ToSlug(text), c["to_slug"])
		check("section_anchor", text, mdtext.SectionAnchor(text), c["section_anchor"])
		// What the browser has too (js/mdtext.js): a heading's id, a
		// wikilink's parts, a query's words.
		check("heading_id", text, mdtext.HeadingID(text), c["heading_id"])
		wlPage, wlSection, wlLabel := mdtext.SplitWikilink(text)
		check("split_wikilink", text, []string{wlPage, wlSection, wlLabel}, c["split_wikilink"])
		q := textsearch.ParseQuery(text)
		check("query_text", text, q.Text, c["query_text"])
		where := [][]string{}
		for _, l := range [][]string{q.Kinds, q.ExcludeKinds, q.Places, q.ExcludePlaces, q.Statuses, q.ExcludeStatus} {
			where = append(where, append([]string{}, l...))
		}
		check("query_where", text, where, c["query_where"])
		check("plain_task_title", text, mdtext.PlainTaskTitle(text), c["plain_task_title"])
		check("slug_display_name", text, mdtext.SlugDisplayName(text), c["slug_display_name"])
		targets := []string{}
		from, _ := place.FromPage(place.SpaceStores, "main/"+slug)
		inMain := goldenPageLinkRE.ReplaceAllString(text, "](/page/main/$1") // recorded on one store, where /page/x was main's x
		linked := pagefiles.PageLinkTargets(inMain, from, nil)
		for s := range linked {
			// Recorded with a wikilink's target its slug alone, not its
			// name as written beside it.
			if slug := mdtext.ToSlug(s); slug == s || !linked[slug] {
				targets = append(targets, strings.TrimPrefix(s, "main/"))
			}
		}
		sort.Strings(targets)
		check("page_link_targets", text, targets, c["page_link_targets"])
		misses := map[string]string{}
		for link, rel := range pages.MdLinkMisses(inMain, from, func(string) bool { return true }, func(rel string) bool { return rel == "main/folder/a" || rel == "main/x" }) {
			misses[strings.ReplaceAll(link, "](/page/main/", "](/page/")] = strings.TrimPrefix(rel, "main/")
		}
		check("md_link_misses", text, misses, c["md_link_misses"])
		check("rewrite_page_links", text, wk.Pages.RewritePageLinks(text, "main/folder/a", "main/other/b", "main/"+slug, ""), c["rewrite_page_links"])
		// Recorded on one store, where /page/x was main/x; on stores per space it
		// is no page of main's, so its two such cases keep their /page/x.
		check("rewrite_to_section", text, wk.Pages.RewritePageLinks(text, "main/x", "main/y", "main/"+slug, "New Heading"), c["rewrite_to_section"])
		rebased, _ := wk.Pages.RebaseLinks(text, "main/"+slug, "main/moved/page", map[string]string{"main/folder/a": "main/z/a"})
		// With a repository per space a raw-HTML src, an image's and a
		// reference definition's destination are rebased too (rebaseLinks): the
		// four such cases say so, where they were recorded as left.
		check("rebase_links", text, rebased, c["rebase_links"])
		check("add_frontmatter_tags", text, mdtext.AddFrontmatterTags(text, []string{"new", "A"}), c["add_frontmatter_tags"])
		section, tags := mdtext.NoteAsSection(text, "Heading")
		if tags == nil {
			tags = []string{}
		}
		check("note_as_section", text, []any{section, tags}, c["note_as_section"])
		check("promoted_slug", text, mdtext.PromotedSlug("Folder X", text, "2026-01-02"), c["promoted_slug"])
		check("page_wikilink", text, mdtext.PageWikilink("s", text), c["page_wikilink"])
		check("note_slug_shape", text, place.SpaceStores.QuicknoteRE().MatchString("~/alice/home/"+text), c["is_note"]) // recorded before users: the shape alone; IsQuicknote has its own tests
		check("clean_tags", text, taskmodel.CleanTags([]string{text, "#" + text}), c["clean_tags"])
		check("clean_list", text, nilIfEmpty(tasksyntax.CleanList(text)), c["clean_list"])
		check("parse_date_word", text, nilIfEmpty(wk.Tasks.ParseDateWord(text, day)), c["parse_date_word"])
		params := [][]string{}
		for _, m := range tasksyntax.TasksRE.FindAllStringSubmatch(text, -1) {
			p := tasksyntax.ParseTasksParams(tasksyntax.EmbedArgs(m))
			for _, k := range p.Keys {
				params = append(params, []string{k, p.M[k]})
			}
		}
		check("tasks_params", text, params, c["tasks_params"])
	}
	if len(failures) > 0 {
		t.Log(fmt.Sprint("mismatches by function: ", failures))
	}
	if update && len(failures) > 0 {
		out, err := os.Create("../../testdata/golden.json.gz")
		if err != nil {
			t.Fatal(err)
		}
		zw := gzip.NewWriter(out)
		if err := json.NewEncoder(zw).Encode(golden); err != nil {
			t.Fatal(err)
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := out.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
