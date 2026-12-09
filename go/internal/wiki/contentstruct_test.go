package wiki

import (
	"testing"
)

// What newContent makes is made: a map left nil would panic at its first
// write (a base text kept, an upload ticket, a task brought in), and
// WriteIndexFiles false would leave every search index in memory only. A
// wiki's content is made by newContent, NewWiki's and NewWikiIn's alike,
// with its access layer on the content's own store.
func TestAWikisContentHasWhatNewContentMakes(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		cn := made().Content
		for what, unmade := range map[string]bool{
			"givenBases":           cn.givenBases == nil || cn.givenBases.texts == nil,
			"writtenBases":         cn.writtenBases == nil || cn.writtenBases.texts == nil,
			"UploadTickets.ByHash": cn.UploadTickets.ByHash == nil,
			"noshareCache":         cn.noshareCache == nil,
			"metaCache":            cn.metaCache == nil,
			"brought.by":           cn.brought.by == nil,
			"countsKept.of":        cn.countsKept.of == nil,
			"WriteIndexFiles":      !cn.WriteIndexFiles,
			"the access layer":     cn.Access == nil || cn.Access.Store != cn.Store,
		} {
			if unmade {
				t.Errorf("%s: newContent left %s unmade", when, what)
			}
		}
	}
}

// A content without its hook would tell no one of a task write:
// newContent refuses to make one, as NewAccess refuses a nil task store
// hook.
func TestNewContentRefusesANilHook(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("newContent made a content whose TaskWritten is nil")
		}
	}()
	newContent(NewWiki().Store, Hooks{})
}
