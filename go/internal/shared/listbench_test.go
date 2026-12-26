package shared

import (
	"fmt"
	"testing"
)

// BenchmarkListedStats: what the listing of every page costs a page view
// and a search (Req.ListedStats, through the router and the store), 20,000
// pages in 400 folders two deep.
func BenchmarkListedStats(b *testing.B) {
	const n = 20000
	pages := map[string]string{}
	for i := range n {
		pages[fmt.Sprintf("main/area-%d/topic-%d/page-%d-garden-report", i%20, i%400, i)] = "# Page\n"
	}
	sh := testShared(b, pages)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if stats, err := (&Req{}).ListedStats(sh); len(stats) < n || err != nil {
			b.Fatalf("%d pages, %v", len(stats), err)
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/page")
}
