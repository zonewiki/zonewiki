package wiki

import (
	"path/filepath"
	"testing"
)

func evalWiki(t *testing.T) *Wiki {
	wk := testWiki(t, map[string]string{
		"golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n\n## Reifen\n\nWinterreifen im Keller.\n",
		"git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	})
	return wk
}

// The semantic index is read from the wiki's cache, written elsewhere.
func TestEvalNeverWritesTheWikisCache(t *testing.T) {
	wk := evalWiki(t)
	x := testIndex(t, wk)
	live := x.CachePath
	dir := t.TempDir()
	x.CachePath = filepath.Join(dir, "embeddings.json")
	x.Sync()
	if Exists(live) || !Exists(x.CachePath) {
		t.Error("the wiki's cache was written")
	}
}
