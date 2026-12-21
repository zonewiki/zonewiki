package shared

import (
	"testing"
	"zonewiki/internal/place"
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
	if l := cn.Layout(); l != place.SpaceStores {
		t.Fatalf("layout %v, want the new paths", l)
	}
	writersLand(t, cn, "alice", "main/_assets/a.png", "png", false)
	e := storage.Entry{Rel: "main/_assets/a.png", Size: 3}
	if writes, _, _ := cn.carriedUpload(e, "spaces/_assets/a.png"); len(writes) > 0 && writes[0].From != "" {
		t.Errorf("carried to a rel in no store: %+v, a move within one store", writes)
	}
	if writes, _, err := cn.carriedUpload(e, "dev/_assets/a.png"); err != nil || len(writes) != 1 || writes[0].From != e.Rel {
		t.Errorf("carried to dev, in the one store: %+v %v, want a move", writes, err)
	}
}
