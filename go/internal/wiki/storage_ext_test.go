package wiki_test

import (
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
)

func TestParseSize(t *testing.T) {
	t.Parallel()
	for s, want := range map[string]int64{
		"300": 300, "300 bytes": 300, "1b": 1, "512KB": 512 << 10, "25MB": 25 << 20, "25 mb": 25 << 20,
		"5GB": 5 << 30, "1.5GB": 3 << 29, "2TB": 2 << 40, " 100MB ": 100 << 20,
	} {
		if got, err := people.ParseSize(s); err != nil || got != want {
			t.Errorf("%q: %d, %v; want %d", s, got, err, want)
		}
	}
	for _, s := range []string{"", "MB", "0", "0.1", "-5MB", "5 PB", "5M", "lots", "1e9", "99999999TB"} {
		if got, err := people.ParseSize(s); err == nil {
			t.Errorf("%q: %d, want an error", s, got)
		}
	}
}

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

func TestSizeSettings(t *testing.T) {
	t.Parallel()
	load := func(text string) (*wiki.Settings, error) {
		t.Helper()
		f, err := people.ParseConfig(text)
		if err != nil {
			t.Fatal(err)
		}
		return people.LoadSettings(f)
	}
	s, err := load("upload-max = 25MB\nstorage-max = 5GB\n")
	if err != nil || s.UploadMax != 25<<20 || s.UploadLimit() != 25<<20 || s.StorageMax != 5<<30 {
		t.Fatalf("%v %+v", err, s)
	}
	// Not set, or empty: 100 MB uploads, no limit on the wiki.
	for _, text := range []string{"", "upload-max =\nstorage-max =\n"} {
		if s, err := load(text); err != nil || s.UploadLimit() != 100<<20 || s.StorageMax != 0 {
			t.Errorf("%q: %v %+v", text, err, s)
		}
	}
	for text, want := range map[string]string{
		"upload-max = big":    ".zone/config line 1: upload-max = big isn't a size",
		"\nstorage-max = 5PB": ".zone/config line 2: storage-max = 5PB isn't a size. Use bytes, or KB, MB, GB, TB",
		"storage-max = 0":     "storage-max = 0 isn't a size",
	} {
		if _, err := load(text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", text, err, want)
		}
	}
	defaults, _ := load("")
	if got := people.SettingsChange(defaults, s); got != "Change settings: upload-max, storage-max" {
		t.Errorf("%q", got)
	}
}
