package store

import (
	"context"
	"errors"
	"io"
	"reflect"
	"testing"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// errPagestoreUnopened: the error the unopened store of
// TestPagestoreUnopenedEveryCallAnswersItsError couldn't be opened with.
var errPagestoreUnopened = errors.New("the store couldn't be opened")

// A store that couldn't be opened (unopened, its files and its history)
// answers every call with its own error and nothing else: no value, no
// entry handed out, so it never reads as an empty store or history.
func TestPagestoreUnopenedEveryCallAnswersItsError(t *testing.T) {
	ctx := context.Background()
	p, files, h := unopened{errPagestoreUnopened}, unopenedFiles{errPagestoreUnopened}, unopenedHistory{errPagestoreUnopened}
	handed := false
	see := func() bool { handed = true; return true }
	two := func(v any, err error) []any { return []any{v, err} }
	three := func(k router.Key, v any, err error) []any { return []any{k, v, err} }
	read := func() []any { s, st, err := p.Read(ctx, "a"); return []any{s, st, err} }
	for name, answer := range map[string][]any{
		"Read":          read(),
		"Stat":          two(p.Stat(ctx, "a")),
		"Names":         {p.Names(ctx, storage.Whole(), func(string) bool { return see() })},
		"List":          {p.List(ctx, storage.Whole(), func(storage.PageInfo) bool { return see() })},
		"Texts":         {p.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { return see() })},
		"Folders":       two(p.Folders(ctx, "")),
		"Taken":         two(p.Taken(ctx, "a")),
		"PagePath":      two(p.PagePath(ctx, "a")),
		"HistoryOf":     two(p.HistoryOf("")),
		"HistoryAt":     three(p.HistoryAt("a.md")),
		"EachHistory":   {p.EachHistory(storage.LogAsk{In: storage.Whole()}, func(router.Key, storage.History) error { see(); return nil })},
		"Files.Open":    two(files.Open(ctx, "a.png")),
		"Files.Stat":    two(files.Stat(ctx, "a.png")),
		"Files.List":    two(files.List(ctx, "")),
		"Files.Entries": {files.Entries(ctx, storage.Whole(), func(storage.Entry) bool { return see() })},
		"Head":          two(h.Head(ctx)),
		"Stamp":         two(h.Stamp(ctx)),
		"Log":           {h.Log(ctx, storage.LogAsk{}, func(storage.Change) bool { return see() })},
		"Change":        two(h.Change(ctx, "abcdef0")),
		"Changes":       {h.Changes(ctx, []storage.Version{"abcdef0"}, storage.ChangesAsk{}, func(storage.Change) bool { return see() })},
		"TextAt":        two(h.TextAt(ctx, "abcdef0", "a.md")),
		"OpenAt":        two(h.OpenAt(ctx, "abcdef0", "a.md")),
		"CopyAt":        {h.CopyAt(ctx, "abcdef0", "a.md", io.Discard)},
		"SizeAt":        two(h.SizeAt(ctx, "abcdef0", "a.md")),
		"SameAt":        two(h.SameAt(ctx, "abcdef0", "a.md")),
		"Diff":          two(h.Diff(ctx, storage.DiffAsk{})),
		"Deleted":       {h.Deleted(ctx, storage.DeletedAsk{}, func(storage.Removal) bool { return see() })},
		"Unversioned":   two(h.Unversioned(ctx, storage.UnversionedAsk{})),
	} {
		last := len(answer) - 1
		if err, _ := answer[last].(error); err != errPagestoreUnopened {
			t.Errorf("%s: error %v, want the store's", name, answer[last])
		}
		for i, v := range answer[:last] {
			if v != nil && !reflect.ValueOf(v).IsZero() {
				t.Errorf("%s: answer %d is %#v besides the error", name, i, v)
			}
		}
	}
	if v, h, ok := p.Version("abcdef0"); ok || h != nil || !v.IsZero() {
		t.Errorf("Version: %+v, %v, %v; want none", v, h, ok)
	}
	if handed {
		t.Error("something handed out by a store that couldn't be opened")
	}
}
