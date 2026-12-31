package wikitest

import (
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/wiki"
)

// ShareLink: accesstest's, for wk.
func ShareLink(t *testing.T, wk *wiki.Wiki, target string, folder bool) (token, id string) {
	t.Helper()
	return accesstest.ShareLink(t, wk.Access, target, folder)
}

// EndShare: accesstest's, for wk.
func EndShare(t *testing.T, wk *wiki.Wiki, id string) {
	t.Helper()
	accesstest.EndShare(t, wk.Access, id)
}

// LiftShare: accesstest's, for wk.
func LiftShare(t *testing.T, wk *wiki.Wiki, target string) {
	t.Helper()
	accesstest.LiftShare(t, wk.Access, target)
}
