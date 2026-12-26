package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// errPagestoreUnopened: the error the unopened store of
// TestPagestoreUnopenedEveryCallAnswersItsError couldn't be opened with.
var errPagestoreUnopened = errors.New("the store couldn't be opened")

// A store that couldn't be opened (unopened and its files)
// answers every call with its own error and nothing else: no value, no
// entry handed out, so it never reads as an empty store or history.
func TestPagestoreUnopenedEveryCallAnswersItsError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p, files := unopened{errPagestoreUnopened}, unopenedFiles{errPagestoreUnopened}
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
		"LogAll":        {p.LogAll(ctx, storage.LogAll{In: storage.Whole()}, func(storage.VersionAt, storage.Change) bool { return see() })},
		"EachHistory":   {p.EachHistory(storage.LogAsk{In: storage.Whole()}, func(router.Key, storage.History) error { see(); return nil })},
		"Files.Open":    two(files.Open(ctx, "a.png")),
		"Files.Stat":    two(files.Stat(ctx, "a.png")),
		"Files.List":    two(files.List(ctx, "")),
		"Files.Entries": {files.Entries(ctx, storage.Whole(), func(storage.Entry) bool { return see() })},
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
