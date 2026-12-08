package wiki_test

import (
	"testing"
	"zonewiki/internal/wiki"
)

func TestFormatSize(t *testing.T) {
	t.Parallel()
	for n, want := range map[int64]string{
		512: "512 bytes", 1 << 10: "1 KB", 100 << 20: "100 MB", 3 << 29: "1.5 GB", 5 << 30: "5 GB",
		5<<30 - 1<<20: "5.0 GB", 2 << 40: "2 TB",
	} {
		if got := wiki.FormatSize(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
