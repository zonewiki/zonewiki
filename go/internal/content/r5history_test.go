package content

import "zonewiki/internal/storage"

// r5History: the history of the store "" the test's wiki is kept whole
// in; a test on a wiki kept in several stores asks HistoryIn itself.
func (cn *Content) r5History() storage.History {
	h, err := cn.HistoryIn("")
	if err != nil {
		panic(err)
	}
	return h
}
