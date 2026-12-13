package store

import (
	"os"
	"testing"
)

// Today's history code on gitstore's bench repository
// (ZONE_BENCH_HISTORY_REPO, made by internal/gitstore's
// BenchmarkGitstoreHistory first), for B6.4a1's before and after: the
// Changes view's first page (GitLogAll, 50) and a page's history
// (FileLog, then its commits' changes and renames, as content asks them).
func BenchmarkStoreHistoryToday(b *testing.B) {
	dir := os.Getenv("ZONE_BENCH_HISTORY_REPO")
	if dir == "" {
		b.Skip("ZONE_BENCH_HISTORY_REPO names no repository: run internal/gitstore's BenchmarkGitstoreHistory with it first")
	}
	st := testStore(b, nil)
	cfg := *st.Cfg
	cfg.Data, cfg.Caps.History = dir, true
	st.Cfg = &cfg
	b.Run("ChangesFirstPage", func(b *testing.B) {
		for b.Loop() {
			if got, err := st.GitLogAll("", nil, 50, nil, nil); err != nil || len(got) == 0 {
				b.Fatalf("GitLogAll: %d, %v", len(got), err)
			}
		}
	})
	b.Run("PageHistory", func(b *testing.B) {
		for b.Loop() {
			got, err := st.FileLog("", "pages/p1.md", 50)
			if err != nil || len(got) == 0 {
				b.Fatalf("FileLog: %d, %v", len(got), err)
			}
			shas := make([]string, len(got))
			for i, e := range got {
				shas[i] = e.Sha
			}
			st.CommitsChanges(shas)
			st.CommitsRenames(shas)
		}
	})
}
