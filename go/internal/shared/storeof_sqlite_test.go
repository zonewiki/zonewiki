package shared

import (
	"slices"
	"testing"
	"zonewiki/internal/storage"
)

// On SQLite, where a space's rel and a rel no space keeps both have the
// key "" of the one store, an upload carried to a rel in no store is
// never moved there as within one store (Write.From): a rel in no store
// is never in one with a rel in one.
func TestOnSQLiteAnUploadCarriedToNoStoreIsNoMove(t *testing.T) {
	x4OnSQLite(t, "carriedUpload's store test")
	cn := importOpContent(t)
	cn.PageStore()
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	writersLand(t, cn, "alice", "main/_assets/a.png", "png", false)
	e := storage.Entry{Rel: "main/_assets/a.png", Size: 3}
	if writes, _, _ := cn.carriedUpload(e, "spaces/_assets/a.png"); len(writes) > 0 && writes[0].From != "" {
		t.Errorf("carried to a rel in no store: %+v, a move within one store", writes)
	}
	writes, expect, err := cn.carriedUpload(e, "dev/_assets/a.png")
	if err != nil || len(writes) != 1 || writes[0].From != e.Rel || writes[0].MayFail ||
		!slices.Contains(expect, storage.Expect{Rel: "dev/_assets/a.png"}) || !slices.Contains(expect, storage.Expect{Rel: e.Rel, At: e.At}) {
		t.Errorf("carried to dev, in the one store: %+v %+v %v, want a move that may not fail, onto no file, of the file as listed", writes, expect, err)
	}
}
