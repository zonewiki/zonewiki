package wiki

import (
	"testing"
	"zonewiki/internal/content"
	"zonewiki/internal/tasks"
)

// What content.New makes is made: a map left nil would panic at its first
// write (a base text kept, an upload ticket, a task brought in), and
// WriteIndexFiles false would leave every search index in memory only. A
// wiki's content is made by content.New, NewWiki's and NewWikiIn's alike,
// with its access layer on the content's own store.
func TestAWikisContentHasWhatNewContentMakes(t *testing.T) {
	for when, made := range map[string]func() *Wiki{"new": NewWiki, "of a folder": func() *Wiki { return testWiki(t, nil) }} {
		cn := made().Content
		for what, unmade := range map[string]bool{
			"GivenBases":           cn.GivenBases == nil || cn.GivenBases.Texts == nil,
			"WrittenBases":         cn.WrittenBases == nil || cn.WrittenBases.Texts == nil,
			"UploadTickets.ByHash": cn.UploadTickets.ByHash == nil,
			"NoshareCache":         cn.NoshareCache == nil,
			"MetaCache":            cn.MetaCache == nil,
			"Brought.By":           cn.Brought.By == nil,
			"CountsKept.Of":        cn.CountsKept.Of == nil,
			"WriteIndexFiles":      !cn.WriteIndexFiles,
			"the access layer":     cn.Access == nil || cn.Access.Store != cn.Store,
		} {
			if unmade {
				t.Errorf("%s: content.New left %s unmade", when, what)
			}
		}
	}
}

// A content without its hook would tell no one of a task write:
// content.New refuses to make one, as NewAccess refuses a nil task store
// hook.
func TestNewContentRefusesANilHook(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("content.New made a content whose TaskWritten is nil")
		}
	}()
	content.New(NewWiki().Store, tasks.Hooks{})
}
