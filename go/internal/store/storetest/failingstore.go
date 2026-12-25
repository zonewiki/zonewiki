package storetest

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"zonewiki/internal/storage"
)

// FailingStore: a store whose reads fail while *Fail names them, one word at
// a time: "Folders", "Names", "TextAt <rel>" ("TextAt" every rel), "Read
// <slug>" a page's read, "Stat <slug>" a page's stat, "Open <rel>" a file's
// open, "Deleted texts" a walk of the deleted with their texts; the rels and
// slugs are the wiki's, their space first. For a test that fails one whole
// read; one that picks among its asks, acts in between or fails another of
// the store's takes FaultStore. Made by Failing.
type FailingStore struct {
	storage.Store
	Fail *failWord
}

// failWord: the read to fail, and the words set that failed none so far.
type failWord struct {
	word *string
	mu   sync.Mutex
	idle map[string]bool // each word seen: true till a read fails by it
}

// Failing: what makes a store a FailingStore (WrapStores' wrap), and the
// word its reads fail by, "" none. The test fails at its end where a word it
// set failed no read: a misspelt one (a slug without its space) would else
// pass as a read that failed. A word is seen at the next of the reads
// above, or at the end.
func Failing(t testing.TB) (fail *string, wrap func(storage.Store) storage.Store) {
	w := &failWord{word: new(string), idle: map[string]bool{}}
	t.Cleanup(func() {
		w.is() // the word still set
		w.mu.Lock()
		defer w.mu.Unlock()
		for word, idle := range w.idle {
			if idle {
				t.Errorf("FailingStore: no read failed by %q", word)
			}
		}
	})
	return w.word, func(s storage.Store) storage.Store { return FailingStore{Store: s, Fail: w} }
}

// is: whether the word set is one of a read's names.
func (w *failWord) is(names ...string) bool {
	word := *w.word
	if word == "" {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	hit := slices.Contains(names, word)
	if idle, seen := w.idle[word]; !seen || idle {
		w.idle[word] = !hit
	}
	return hit
}

func (f FailingStore) Folders(ctx context.Context, under string) ([]string, error) {
	if f.Fail.is("Folders") {
		return nil, ErrFailing
	}
	return f.Store.Folders(ctx, under)
}

func (f FailingStore) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if f.Fail.is("Names") {
		return ErrFailing
	}
	return f.Store.Names(ctx, in, see)
}

func (f FailingStore) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if f.Fail.is("Read " + slug) {
		return "", storage.Stamp{}, ErrFailing
	}
	return f.Store.Read(ctx, slug)
}

func (f FailingStore) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if f.Fail.is("Stat " + slug) {
		return storage.PageInfo{}, ErrFailing
	}
	return f.Store.Stat(ctx, slug)
}

func (f FailingStore) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if f.Fail.is("TextAt", "TextAt "+rel) {
		return "", ErrFailing
	}
	return f.Store.TextAt(ctx, v, rel)
}

func (f FailingStore) TextsAt(ctx context.Context, ask []storage.At, see func(i int, text string, err error) bool) error {
	return f.Store.TextsAt(ctx, ask, func(i int, text string, err error) bool {
		if f.Fail.is("TextAt", "TextAt "+ask[i].Rel) {
			return see(i, "", ErrFailing)
		}
		return see(i, text, err)
	})
}

func (f FailingStore) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if ask.Texts && f.Fail.is("Deleted texts") {
		return ErrFailing
	}
	return f.Store.Deleted(ctx, ask, see)
}

// Files: the store's files, whose Open of a rel fails while *Fail names
// it ("Open <rel>").
func (f FailingStore) Files() storage.Files {
	return FailingFiles{Files: f.Store.Files(), Fail: f.Fail}
}

func (f FailingStore) Close() error { return f.Store.(interface{ Close() error }).Close() }

// FailingFiles: FailingStore's files.
type FailingFiles struct {
	storage.Files
	Fail *failWord
}

func (f FailingFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if f.Fail.is("Open " + rel) {
		return nil, ErrFailing
	}
	return f.Files.Open(ctx, rel)
}

// ErrFailing: what FailingStore fails with.
var ErrFailing = errors.New("the store can't be read")
