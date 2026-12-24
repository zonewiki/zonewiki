package storetest

import (
	"context"
	"errors"
	"zonewiki/internal/storage"
)

// FailingStore: a store whose Folders, Names and TextAt of a rel fail while
// set: *Fail names the method ("Folders", "Names", "TextAt <rel>"; "TextAt" every rel, "Read <slug>" a page's read, "Stat <slug>" a page's stat, "Open <rel>" a file's open, "Deleted texts" a walk of the deleted with their texts).
type FailingStore struct {
	storage.Store
	Fail *string
}

func (f FailingStore) Folders(ctx context.Context, under string) ([]string, error) {
	if *f.Fail == "Folders" {
		return nil, ErrFailing
	}
	return f.Store.Folders(ctx, under)
}

func (f FailingStore) Names(ctx context.Context, in storage.Scope, see func(string) bool) error {
	if *f.Fail == "Names" {
		return ErrFailing
	}
	return f.Store.Names(ctx, in, see)
}

func (f FailingStore) Read(ctx context.Context, slug string) (string, storage.Stamp, error) {
	if *f.Fail == "Read "+slug {
		return "", storage.Stamp{}, ErrFailing
	}
	return f.Store.Read(ctx, slug)
}

func (f FailingStore) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.Fail == "Stat "+slug {
		return storage.PageInfo{}, ErrFailing
	}
	return f.Store.Stat(ctx, slug)
}

func (f FailingStore) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	if *f.Fail == "TextAt" || *f.Fail == "TextAt "+rel {
		return "", ErrFailing
	}
	return f.Store.TextAt(ctx, v, rel)
}

func (f FailingStore) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if *f.Fail == "Deleted texts" && ask.Texts {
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
	Fail *string
}

func (f FailingFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if *f.Fail == "Open "+rel {
		return nil, ErrFailing
	}
	return f.Files.Open(ctx, rel)
}

// ErrFailing: what FailingStore fails with.
var ErrFailing = errors.New("the store can't be read (x3)")
