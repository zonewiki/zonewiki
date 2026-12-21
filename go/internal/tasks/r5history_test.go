package tasks

import "zonewiki/internal/storage"

// r5History: the history of the main space's store "main", its rels the
// wiki's (main/…); a test reaching another space's store asks HistoryIn
// itself.
func (cn *Tasks) r5History() storage.History {
	h, err := cn.HistoryIn("main")
	if err != nil {
		panic(err)
	}
	return h
}
