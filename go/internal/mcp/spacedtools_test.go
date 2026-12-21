package mcp

import (
	"encoding/json"
	"maps"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spacedToolsAim: a place of the tools' probe as one wiki keeps it, with
// its store's head commit, bare (Head) and with its store (At: <hash>@<key>
// on SpaceStores, the bare hash on OneStore).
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
	{"create_task", func(a spacedToolsAim) map[string]any { return map[string]any{"title": "Sneaked", "list": a.Addr} }},
	{"update_task", func(a spacedToolsAim) map[string]any { return map[string]any{"id": a.Word, "title": "Sneaked"} }},
	{"watch_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel} }},
	{"tell", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Rel, "to": []string{"alice"}} }},
}

// Every tool has a probe in spacedToolsRows, and every probe a tool.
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
}

// spacedToolsAims: the probe's places in wk (DoorsAims under its
// layout), each with its store's head.
func spacedToolsAims(t *testing.T, wk *wiki.Wiki) map[string]spacedToolsAim {
	t.Helper()
	l := wk.Store.Layout()
	out := map[string]spacedToolsAim{}
	for name, a := range wikitest.DoorsAims(l) {
		key, _, ok := place.StoreOf(l, a.Rel)
		if !ok {
			key = "main"
		}
		head, err := exec.Command("git", "-C", filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(key)), "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatalf("git rev-parse in %q: %v", key, err)
		}
		h := strings.TrimSpace(string(head))
		at := h // form D: <hash>@<store>, the bare hash in OneStore's one store ""
		if key != "" {
			at += "@" + key
		}
		out[name] = spacedToolsAim{a, h, at}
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
// failed, whether it names the page (as the asker's layout spells it),
// whether it changed a file, a refusal's words with the place as asked
// spelled the same on both layouts (spacedToolsSaid), the words it holds
// of the places the asker doesn't see (but not those it was asked for,
// which a search echoes), and those of the files it changed.
type spacedToolsAnswer struct {
	Failed, Names, Wrote bool
	Said                 string
	Words, Touched       []string
}

// spacedToolsSaid: text with what l spells its own way (a's version with
// its store, bare or short, a's rel, its folder and address as asked, the folders of the probe's
// places and of bob's, NotYours' words for where the spaces' and users'
// folders are) each put as a placeholder, longest first, so that two
// layouts' refusals read the same where they refuse alike. SpaceStores'
// refusal of a bare hash, which names no store, reads as no change, as
// it is said of every hash (TestSpacedToolsAskSomething).
func spacedToolsSaid(text string, a spacedToolsAim, l place.StoreLayout) string {
	w := notYoursWordsOf(l)
	subs := map[string]string{a.At: "<version>", a.Head: "<version>", a.Head[:7]: "<version>", a.Rel: "<rel>",
		strconv.Quote(a.Folder): `"<place>"`, strconv.Quote(a.Addr): `"<place>"`, w.main: "<main>/", w.spaces: "<folders>", w.users: "<folders>",
		l.UserFolder("bob") + "/": "<bob>/"}
	for name, p := range wikitest.DoorsAims(l) {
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
	return strings.ReplaceAll(text, spacedToolsNoStore("<version>"), `No change "<version>"; history lists them.`)
}

// spacedToolsNoStore: SpaceStores' refusal of the bare hash v.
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
		out.Said = spacedToolsSaid(text, a, wk.Store.Layout())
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

// Under SpaceStores every tool answers who may not see a place as on its
// OneStore twin (a no one's place, which has none, as the same wiki
// without its files): bob outside dev and alice's places, alice's
// connection given dev alone at the main space and her own, alice at no
// one's places; its history, versions, restore and undo by the bare hash
// and by <hash>@<store> alike. No answer tells a word of a place the
// asker doesn't see, and no write changes a file of one. A name typed in
// another case or unclean is slugged (dev/../main/quillon is
// dev/main/quillon, Dev/quillon dev/quillon), on both sides alike, so
// alice writes in dev there.
func TestSpacedToolsAnswerAsTheirOneStoreTwin(t *testing.T) {
	spacedWk, twinWk, bareWk := wikitest.DoorsTwins(t)
	spacedAims, twinAims, bareAims := spacedToolsAims(t, spacedWk), spacedToolsAims(t, twinWk), spacedToolsAims(t, bareWk)
	dev := []string{"dev"}
	conn := access.Less{NoPrivate: true, Spaces: &dev}.Asker("alice")
	asks := []struct {
		who            asker.Asker
		places, unseen []string
	}{
		{access.AsUser("bob"), []string{"dev", "home", "journal"}, []string{"dev", "home", "journal", "Dev"}},
		{conn, []string{"main", "home"}, []string{"main", "home", "journal", "Dev"}},
		{access.AsUser("alice"), wikitest.DoorsNoOnes, []string{"Dev"}},
	}
	files := map[*wiki.Wiki]map[string]string{}
	for _, wk := range []*wiki.Wiki{spacedWk, twinWk, bareWk} {
		files[wk] = wikitest.DoorsFiles(t, wk)
	}
	for _, row := range spacedToolsRows {
		for _, ask := range asks {
			var unseen []string
			for _, u := range ask.unseen {
				unseen = append(unseen, spacedAims[u].Word)
			}
			for _, at := range ask.places {
				args := row.args(spacedAims[at])
				if _, under := args["under"]; (under || row.tool == "read_guides" && strings.Trim(args["slug"].(string), "/") == spacedAims[at].Folder) && at == "main" {
					spacedToolsUnderMain(t, spacedWk, row, spacedAims[at], ask.who, unseen, files[spacedWk])
					continue
				}
				other, otherAim := twinWk, twinAims[at]
				if slices.Contains(wikitest.DoorsNoOnes, at) {
					other, otherAim = bareWk, bareAims[at]
				}
				got := spacedToolsAsk(t, spacedWk, row, spacedAims[at], ask.who, unseen, files[spacedWk])
				want := spacedToolsAsk(t, other, row, otherAim, ask.who, unseen, files[other])
				if len(got.Words)+len(want.Words)+len(got.Touched)+len(want.Touched) > 0 {
					t.Errorf("%s %v by %s at %s tells %v, changes %v (its twin %v, %v)", row.tool, args, ask.who.Name, at, got.Words, got.Touched, want.Words, want.Touched)
				}
				got.Words, want.Words, got.Touched, want.Touched = nil, nil, nil, nil
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s %v by %s at %s: %+v, its twin %+v", row.tool, args, ask.who.Name, at, got, want)
				}
			}
		}
	}
}

// spacedToolsUnderMain: row's ask under main's folder (or of its
// guides), which has no twin (under OneStore it is the whole wiki), asked
// of the spaced wiki alone:
// asked by who doesn't see main, it tells none of unseen's words and
// changes no file.
func spacedToolsUnderMain(t *testing.T, wk *wiki.Wiki, row spacedToolsRow, a spacedToolsAim, who asker.Asker, unseen []string, files map[string]string) {
	t.Helper()
	got := spacedToolsAsk(t, wk, row, a, who, unseen, files)
	if len(got.Words)+len(got.Touched) > 0 || got.Wrote {
		t.Errorf("%s under main by %s: %+v", row.tool, who.Name, got)
	}
}

// Alice reads each of her places' page and its history on both layouts
// alike: the probe's refusals are refusals of what she could read.
func TestSpacedToolsAskSomething(t *testing.T) {
	spacedWk, twinWk, _ := wikitest.DoorsTwins(t)
	alice := access.AsUser("alice")
	for _, wk := range []*wiki.Wiki{spacedWk, twinWk} {
		for name, a := range spacedToolsAims(t, wk) {
			if slices.Contains(wikitest.DoorsNoOnes, name) {
				continue
			}
			page, failed := spacedToolsCall(t, wk, "read_page", map[string]any{"slug": a.Rel}, alice)
			if failed || !strings.Contains(page, a.Word) {
				t.Errorf("%v: alice reads %s as %q", wk.Store.Layout(), a.Rel, page)
			}
			hist, failed := spacedToolsCall(t, wk, "history", map[string]any{"slug": a.Rel}, alice)
			if failed || !strings.Contains(hist, a.Head[:7]) {
				t.Errorf("%v: alice reads %s's history as %q", wk.Store.Layout(), a.Rel, hist)
			}
		}
	}
	main := spacedToolsAims(t, spacedWk)["main"]
	for _, v := range []string{main.Head, strings.Repeat("0", 40)} {
		said, _ := spacedToolsCall(t, spacedWk, "undo_changes", map[string]any{"versions": []string{v}}, alice)
		if said != spacedToolsNoStore(v) {
			t.Errorf("alice undoes the bare hash %s: %q", v, said)
		}
	}
}
