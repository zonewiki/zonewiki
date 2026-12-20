package mcp

import (
	"encoding/json"
	"maps"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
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
// whether it changed a file, the words it holds of the places the asker
// doesn't see (but not those it was asked for, which a search echoes),
// and those of the files it changed.
type spacedToolsAnswer struct {
	Failed, Names, Wrote bool
	Words, Touched       []string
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
				if _, under := args["under"]; under && at == "main" {
					continue // main's folder is the whole wiki under OneStore: no twin to ask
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
