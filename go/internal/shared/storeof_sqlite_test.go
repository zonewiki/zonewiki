package shared

import (
	"slices"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// On SQLite, where a space's rel and a rel no space keeps both have the
// key "" of the one store, an upload carried to a rel in no store is
// never moved there as within one store (Write.From): a rel in no store
// is never in one with a rel in one.
func TestOnSQLiteAnUploadCarriedToNoStoreIsNoMove(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "carriedUpload's store test")
	cn := importOpContent(t)
	cn.PageStore()
	if err := cn.StartFolder(cn.Settings()); err != nil {
		t.Fatal(err)
	}
	accesstest.LandEdit(t, cn.Access, "alice", "main/_assets/a.png", "png", false)
	e := storage.Entry{Rel: "main/_assets/a.png", Size: 3}
	if writes, _, _ := cn.carriedUpload(e, "spaces/_assets/a.png", nil); len(writes) > 0 && writes[0].From != "" {
		t.Errorf("carried to a rel in no store: %+v, a move within one store", writes)
	}
	writes, expect, err := cn.carriedUpload(e, "dev/_assets/a.png", nil)
	if err != nil || len(writes) != 1 || writes[0].From != e.Rel || writes[0].MayFail ||
		!slices.Contains(expect, storage.Expect{Rel: "dev/_assets/a.png"}) || !slices.Contains(expect, storage.Expect{Rel: e.Rel, At: e.At}) {
		t.Errorf("carried to dev, in the one store: %+v %+v %v, want a move that may not fail, onto no file, of the file as listed", writes, expect, err)
	}
	// Onto a file there: the free name still free, that file and the one
	// that moves as they were looked at, else the landing refuses.
	accesstest.LandEdit(t, cn.Access, "alice", "dev/_assets/a.png", "other", false)
	there, err := cn.FileStore().Stat(t.Context(), "dev/_assets/a.png")
	if err != nil {
		t.Fatal(err)
	}
	want := []storage.Expect{{Rel: "dev/_assets/a-2.png"}, {Rel: "dev/_assets/a.png", At: there.At}, {Rel: e.Rel, At: e.At}}
	if _, expect, err := cn.carriedUpload(e, "dev/_assets/a.png", nil); err != nil || !slices.Equal(expect, want) {
		t.Errorf("carried onto a file there expects %+v, %v; want %+v", expect, err, want)
	}
}
