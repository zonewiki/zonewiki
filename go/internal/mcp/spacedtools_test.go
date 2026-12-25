package mcp

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spacedToolsAim: a place of the tools' probe as one wiki keeps it, with
// its store's head commit, bare (Head) and with its store (At:
// <hash>@<key>).
type spacedToolsAim struct {
	wikitest.DoorsAim
	Head, At string
}

// spacedToolsRow: a tool and its arguments aimed at a place.
type spacedToolsRow struct {
	tool string
	args func(a spacedToolsAim) map[string]any
}

// spacedToolsRows: the tools' probes, each a tool and its arguments aimed
// at a place; every tool has at least one.
var spacedToolsRows = []spacedToolsRow{
	{"search_wiki", func(a spacedToolsAim) map[string]any { return map[string]any{"query": a.Word} }},
	{"search_wiki", func(a spacedToolsAim) map[string]any { return map[string]any{"query": a.Word, "under": a.Folder} }},
	{"search_tasks", func(a spacedToolsAim) map[string]any { return map[string]any{"query": a.Word, "list": a.Addr} }},
	{"search_tasks", func(a spacedToolsAim) map[string]any {
		return map[string]any{"query": a.Word, "list": spacedToolsList(a)}
	}},
	{"search_tasks", func(a spacedToolsAim) map[string]any {
		return map[string]any{"query": a.Word, "list": spacedToolsPrivate}
	}},
	{"grep_wiki", func(a spacedToolsAim) map[string]any { return map[string]any{"pattern": a.Word} }},
	{"grep_wiki", func(a spacedToolsAim) map[string]any { return map[string]any{"pattern": "X", "under": a.Folder} }},
	{"read_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel} }},
	{"list_pages", func(a spacedToolsAim) map[string]any { return map[string]any{"under": a.Folder} }},
	{"check_links", func(a spacedToolsAim) map[string]any { return map[string]any{"under": a.Folder} }},
	{"list_tags", func(spacedToolsAim) map[string]any { return map[string]any{} }},
	{"history", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel} }},
	{"history", func(a spacedToolsAim) map[string]any { return map[string]any{"under": a.Folder} }},
	{"history", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "version": a.Head} }},
	{"history", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "version": a.At} }},
	{"history", func(a spacedToolsAim) map[string]any { return map[string]any{"version": a.At} }},
	{"zone_help", func(a spacedToolsAim) map[string]any { return map[string]any{"query": a.Word} }},
	{"read_guides", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel} }},
	{"read_guides", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Folder} }},
	{"read_guides", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Folder + "/"} }},
	{"read_file", func(a spacedToolsAim) map[string]any { return map[string]any{"url": "/uploads/" + a.Addr + "/x.png"} }},
	{"read_file", func(a spacedToolsAim) map[string]any { return map[string]any{"url": "_assets/x.png", "page": a.Rel} }},
	{"write_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": a.Rel, "content": "# Sneaked\n", "overwrite": true}
	}},
	{"write_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": a.Rel + "-new", "content": "# Sneaked\n"}
	}},
	{"edit_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": a.Rel, "old_string": a.Word, "new_string": "sneaked"}
	}},
	{"replace_in_pages", func(a spacedToolsAim) map[string]any {
		return map[string]any{"find": a.Word, "replace": "sneaked", "under": a.Folder}
	}},
	{"append_to_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "content": "sneaked"} }},
	{"file_note", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "folder": a.Folder} }},
	{"upload_file", func(a spacedToolsAim) map[string]any {
		return map[string]any{"filename": "s.txt", "text": "s", "page": a.Rel}
	}},
	{"rename_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": a.Rel, "new_slug": a.Rel + "-renamed"}
	}},
	{"delete_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel} }},
	{"restore_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "version": a.Head} }},
	{"restore_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "version": a.At} }},
	{"undo_changes", func(a spacedToolsAim) map[string]any { return map[string]any{"versions": []string{a.At}} }},
	{"undo_changes", func(a spacedToolsAim) map[string]any { return map[string]any{"versions": []string{a.Head}} }},
	{"rename_task_tag", func(a spacedToolsAim) map[string]any { return map[string]any{"tag": a.Word, "new_tag": "sneaked"} }},
	{"create_task_list", func(a spacedToolsAim) map[string]any { return map[string]any{"name": "sneaked", "space": a.Addr} }},
	{"rename_task_list", func(a spacedToolsAim) map[string]any { return map[string]any{"list": a.Addr, "new_name": "sneaked"} }},
	{"rename_task_list", func(a spacedToolsAim) map[string]any {
		return map[string]any{"list": spacedToolsList(a), "new_name": "sneaked"}
	}},
	{"create_task", func(a spacedToolsAim) map[string]any { return map[string]any{"title": "Sneaked", "list": a.Addr} }},
	{"create_task", func(a spacedToolsAim) map[string]any {
		return map[string]any{"title": "Sneaked", "list": spacedToolsList(a)}
	}},
	{"update_task", func(a spacedToolsAim) map[string]any {
		return map[string]any{"id": spacedToolsTask(a), "title": "Sneaked"}
	}},
	{"watch_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel} }},
	{"tell", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "to": []string{"alice"}} }},
}

// spacedToolsTask: the place's task's id, one no task has where it has
// none.
func spacedToolsTask(a spacedToolsAim) string {
	if a.Task == "" {
		return "d0000000-0000-4000-8000-000000000000"
	}
	return a.Task
}

// spacedToolsList: the address of the place's list general, by its space's
// address. No one names alice's own lists by hers: she says
// spacedToolsPrivate.
func spacedToolsList(a spacedToolsAim) string {
	if a.Addr == "main" {
		return "general"
	}
	return a.Addr + "/general"
}

// spacedToolsPrivate: the address of the asker's own list general.
const spacedToolsPrivate = "private/general"

// Every tool has a probe in spacedToolsRows, and every probe a tool and
// its answer in the table, for each asker at each place they may not see
// (a no one's place aside, which is held to the wiki without its files,
// and main's folder: spacedToolsUnderMain); the table has no other.
func TestSpacedToolsCoverEveryTool(t *testing.T) {
	for name := range ToolTable {
		if !slices.ContainsFunc(spacedToolsRows, func(r spacedToolsRow) bool { return r.tool == name }) {
			t.Errorf("tool %s: no probe in spacedToolsRows", name)
		}
	}
	for _, r := range spacedToolsRows {
		if _, ok := ToolTable[r.tool]; !ok {
			t.Errorf("probe of %s: no such tool", r.tool)
		}
	}
	var asks []wikitest.DoorsAsk
	aims := wikitest.DoorsAims()
	for _, row := range spacedToolsRows {
		for _, ask := range spacedToolsAsks() {
			for _, at := range ask.places {
				if !slices.Contains(wikitest.DoorsNoOnes, at) && !row.underMain(at, spacedToolsAim{DoorsAim: aims[at]}) {
					asks = append(asks, wikitest.DoorsAsk{Door: row.door(), Asker: ask.name, Place: at})
				}
			}
		}
	}
	wikitest.ReadDoorsTable(t, spacedToolsTableJSON).Covers(t, asks)
}

// spacedToolsAims: the probe's places in wk (DoorsAims), each with its
// store's head (main's for a place no store keeps).
func spacedToolsAims(t *testing.T, wk *wiki.Wiki) map[string]spacedToolsAim {
	t.Helper()
	out := map[string]spacedToolsAim{}
	for name, a := range wikitest.DoorsAims() {
		key, _, ok := place.StoreOf(a.Rel)
		if !ok {
			key = "main"
		}
		h := storetest.HeadSHA(t, wk.Store, string(key))
		out[name] = spacedToolsAim{a, h, h + "@" + key} // form D: <hash>@<store>
	}
	return out
}

// spacedToolsCall: the tool called with args as who, as the door calls
// it; its answer's text and whether it failed.
func spacedToolsCall(t *testing.T, wk *wiki.Wiki, tool string, args map[string]any, who asker.Asker) (string, bool) {
	t.Helper()
	obj := jsonobj.Obj{}
	for k, v := range args {
		obj[k], _ = json.Marshal(v)
	}
	tl, entry, base := toolsFor(wk), ToolTable[tool], "http://localhost"
	var text string
	var err error
	switch {
	case entry.Write != nil:
		text, err = writeHeld(tl, entry.Write, obj, base, who)
	case entry.Look != nil:
		text, err = replaceNow(tl, obj, base, who)
	case entry.Content != nil:
		var out []ToolContent
		out, err = entry.Content(tl, obj, base, who)
		for _, c := range out {
			text += c.Text + c.Data
		}
	default:
		text, err = entry.Run(tl, obj, base, who)
	}
	if err != nil {
		text += err.Error()
	}
	return text, err != nil
}

// spacedToolsAnswer: what of a tool's answer may tell a place: whether it
// failed, whether it names the page,
// whether it changed a file, a refusal's words with the place as asked
// spelled as a placeholder (spacedToolsSaid), the words it holds
// of the places the asker doesn't see (but not those it was asked for,
// which a search echoes), and those of the files it changed.
type spacedToolsAnswer struct {
	Failed, Names, Wrote bool
	Said                 string
	Words, Touched       []string
}

// spacedToolsSaid: text with what is the probe's own (a's version with its
// store, bare or short, a's rel, its task's id, its folder and
// address as asked, the folders of the probe's places and of bob's,
// NotYours' words for where the spaces' and users' folders are) each put
// as a placeholder, longest first, so that a refusal reads as the table has it, whatever the place.
func spacedToolsSaid(text string, a spacedToolsAim) string {
	w := notYoursWordsOf()
	subs := map[string]string{a.At: "<version>", a.Head: "<version>", a.Head[:7]: "<version>", a.Rel: "<rel>", spacedToolsTask(a): "<task>",
		strconv.Quote(a.Folder): `"<place>"`, strconv.Quote(a.Addr): `"<place>"`, w.main: "<main>/", w.spaces: "<folders>", w.users: "<folders>",
		"~/bob/home/": "<bob>/"}
	for name, p := range wikitest.DoorsAims() {
		if p.Folder != "" && !slices.Contains(wikitest.DoorsNoOnes, name) {
			subs[p.Folder+"/"] = "<" + name + ">/"
		}
	}
	olds := slices.Collect(maps.Keys(subs))
	slices.SortFunc(olds, func(x, y string) int { return len(y) - len(x) })
	for _, old := range olds {
		if old != "" && old != "/" {
			text = strings.ReplaceAll(text, old, subs[old])
		}
	}
	return text
}

// spacedToolsNoStore: the refusal of the bare hash v.
func spacedToolsNoStore(v string) string {
	return `Change "` + v + `" names no space: add the space, as history lists it.`
}

// spacedToolsAsk: row's tool asked of wk by who at a, read as a
// spacedToolsAnswer against the words of unseen; files: wk's files
// before (DoorsFiles), brought up to date.
func spacedToolsAsk(t *testing.T, wk *wiki.Wiki, row spacedToolsRow, a spacedToolsAim, who asker.Asker, unseen []string, files map[string]string) spacedToolsAnswer {
	t.Helper()
	args := row.args(a)
	asked, _ := json.Marshal(args)
	text, failed := spacedToolsCall(t, wk, row.tool, args, who)
	out := spacedToolsAnswer{Failed: failed, Names: strings.Contains(text, a.Rel)}
	if failed {
		out.Said = spacedToolsSaid(text, a)
	}
	now := wikitest.DoorsFiles(t, wk)
	for _, w := range unseen {
		if strings.Contains(text, w) && !strings.Contains(string(asked), w) {
			out.Words = append(out.Words, w)
		}
	}
	for p, was := range files {
		if now[p] == was {
			continue
		}
		out.Wrote = true
		for _, w := range unseen {
			if strings.Contains(was, w) {
				out.Touched = append(out.Touched, w)
			}
		}
	}
	out.Wrote = out.Wrote || len(now) != len(files)
	maps.Copy(files, now)
	for p := range files {
		if _, ok := now[p]; !ok {
			delete(files, p)
		}
	}
	return out
}

// spacedToolsTableJSON: what each tool answers who may not see a place, written
// down from the answers of a wiki kept in one repository, the layout
// before a repository per space; those to a bare hash, a task's id and a
// list by its address, from a wiki of a repository per space.
//
//go:embed testdata/tools.json
var spacedToolsTableJSON []byte

// String: the answer as the tools' table has it.
func (a spacedToolsAnswer) String() string {
	out := "answered"
	if a.Failed {
		out = "refused"
	}
	if a.Names {
		out += ", naming it"
	}
	if a.Wrote {
		out += ", changing files"
	}
	if a.Said != "" {
		out += ": " + a.Said
	}
	return out
}

// door: the probe as the table names it: the tool and its arguments, what
// is the place's in them as a placeholder.
func (r spacedToolsRow) door() string {
	args := r.args(spacedToolsAim{wikitest.DoorsAim{Rel: "<page>", Folder: "<folder>", Addr: "<space>", Word: "<word>", Task: "<task>", Draft: "<draft>"},
		"<hash>", "<hash>@<store>"})
	out := r.tool
	for _, k := range slices.Sorted(maps.Keys(args)) {
		out += " " + k + "=" + strings.TrimSpace(fmt.Sprint(args[k]))
	}
	return out
}

// underMain: whether the probe at the place at asks of main's folder
// itself, which no table has: the wiki it was written from had
// no such folder (spacedToolsUnderMain).
func (r spacedToolsRow) underMain(at string, a spacedToolsAim) bool {
	args := r.args(a)
	_, under := args["under"]
	return (under || r.tool == "read_guides" && strings.Trim(args["slug"].(string), "/") == a.Folder) && at == "main"
}

// spacedToolsAsker: whom the probe asks, by the table's name for them,
// the places they may not see, and those whose words they mustn't be told.
type spacedToolsAsker struct {
	name           string
	who            asker.Asker
	places, unseen []string
}

// spacedToolsAsks: bob outside dev and alice's places, alice's connection
// given dev alone at the main space and her own, alice at no one's places.
func spacedToolsAsks() []spacedToolsAsker {
	dev := []string{"dev"}
	return []spacedToolsAsker{
		{"bob", access.AsUser("bob"), []string{"dev", "home", "journal"}, []string{"dev", "home", "journal", "Dev"}},
		{"conn", access.Less{NoPrivate: true, Spaces: &dev}.Asker("alice"), []string{"main", "home"}, []string{"main", "home", "journal", "Dev"}},
		{"alice", access.AsUser("alice"), wikitest.DoorsNoOnes, []string{"Dev"}},
	}
}

// Every tool answers who may not see a place as the table has it
// (spacedToolsTableJSON), at a no one's place, which no table has, as the
// same wiki without its files: bob outside dev and alice's places, alice's
// connection given dev alone at the main space and her own, alice at no
// one's places; its history, versions, restore and undo by the bare hash
// and by <hash>@<store> alike. No answer tells a word of a place the
// asker doesn't see, and no write changes a file of one. A name typed in
// another case or unclean is slugged (dev/../main/quillon is
// dev/main/quillon, Dev/quillon dev/quillon), on both wikis alike, so
// alice writes in dev there. Each tool writes in the same wiki, so the
// table holds in this order.
func TestSpacedToolsAnswerAsTheTable(t *testing.T) {
	spacedWk, bareWk := wikitest.DoorsWikis(t)
	aims, bareAims := spacedToolsAims(t, spacedWk), spacedToolsAims(t, bareWk)
	table := wikitest.ReadDoorsTable(t, spacedToolsTableJSON)
	files := map[*wiki.Wiki]map[string]string{}
	for _, wk := range []*wiki.Wiki{spacedWk, bareWk} {
		files[wk] = wikitest.DoorsFiles(t, wk)
	}
	for _, row := range spacedToolsRows {
		for _, ask := range spacedToolsAsks() {
			var unseen []string
			for _, u := range ask.unseen {
				unseen = append(unseen, aims[u].Word)
			}
			for _, at := range ask.places {
				if row.underMain(at, aims[at]) {
					spacedToolsUnderMain(t, spacedWk, row, aims[at], ask.who, unseen, files[spacedWk])
					continue
				}
				answer := func(wk *wiki.Wiki, a spacedToolsAim) spacedToolsAnswer {
					out := spacedToolsAsk(t, wk, row, a, ask.who, unseen, files[wk])
					if len(out.Words)+len(out.Touched) > 0 {
						t.Errorf("%s by %s at %s tells %v, changes %v", row.door(), ask.name, at, out.Words, out.Touched)
					}
					return out
				}
				got := answer(spacedWk, aims[at])
				if !slices.Contains(wikitest.DoorsNoOnes, at) {
					table.Holds(t, wikitest.DoorsAsk{Door: row.door(), Asker: ask.name, Place: at}, got.String())
				} else if want := answer(bareWk, bareAims[at]); !reflect.DeepEqual(got, want) {
					t.Errorf("%s by %s at %s: %+v, without its files %+v", row.door(), ask.name, at, got, want)
				}
			}
		}
	}
}

// spacedToolsUnderMain: row's ask under main's folder (or of its
// guides), which the table has no answer to (underMain):
// asked by who doesn't see main, it tells none of unseen's words and
// changes no file.
func spacedToolsUnderMain(t *testing.T, wk *wiki.Wiki, row spacedToolsRow, a spacedToolsAim, who asker.Asker, unseen []string, files map[string]string) {
	t.Helper()
	got := spacedToolsAsk(t, wk, row, a, who, unseen, files)
	if len(got.Words)+len(got.Touched) > 0 || got.Wrote {
		t.Errorf("%s under main by %s: %+v", row.tool, who.Name, got)
	}
}

// Alice reads each of her places' page and its history, changes its task
// and searches the lists: the probe's refusals are refusals of what she
// could read.
func TestSpacedToolsAskSomething(t *testing.T) {
	wk, _ := wikitest.DoorsWikis(t)
	alice, aims := access.AsUser("alice"), spacedToolsAims(t, wk)
	for name, a := range aims {
		if slices.Contains(wikitest.DoorsNoOnes, name) {
			continue
		}
		page, failed := spacedToolsCall(t, wk, "read_page", map[string]any{"slug": a.Rel}, alice)
		if failed || !strings.Contains(page, a.Word) {
			t.Errorf("alice reads %s as %q", a.Rel, page)
		}
		hist, failed := spacedToolsCall(t, wk, "history", map[string]any{"slug": a.Rel}, alice)
		if failed || !strings.Contains(hist, a.Head[:7]) {
			t.Errorf("alice reads %s's history as %q", a.Rel, hist)
		}
		if a.Task == "" {
			continue
		}
		if said, failed := spacedToolsCall(t, wk, "update_task", map[string]any{"id": a.Task, "title": "Hers"}, alice); failed {
			t.Errorf("alice changes %s's task: %q", name, said)
		}
	}
	for _, list := range []string{spacedToolsList(aims["main"]), spacedToolsList(aims["dev"]), spacedToolsPrivate} {
		if found, failed := spacedToolsCall(t, wk, "search_tasks", map[string]any{"list": list}, alice); failed {
			t.Errorf("alice searches the list %s: %q", list, found)
		}
	}
	main := aims["main"]
	for _, v := range []string{main.Head, strings.Repeat("0", 40)} {
		said, _ := spacedToolsCall(t, wk, "undo_changes", map[string]any{"versions": []string{v}}, alice)
		if said != spacedToolsNoStore(v) {
			t.Errorf("alice undoes the bare hash %s: %q", v, said)
		}
	}
}
