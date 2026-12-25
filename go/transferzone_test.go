package main

import (
	"io"
	"path/filepath"
	"testing"
	"time"

	"zonewiki/internal/wiki"
)

// The day in the name an export gives its file is the wiki's, not the
// process's: of two zones a day apart, one differs from the process's.
func TestExportsNameIsOfTheWikisDay(t *testing.T) {
	for _, hours := range []int{14, -12} {
		wk := wiki.NewWiki()
		zone := time.FixedZone("", hours*3600)
		wk.Store.Current.Store(&wiki.Settings{Zone: zone})
		r := &exportRun{stdout: io.Discard}
		before := time.Now().In(zone).Format("2006-01-02")
		if err := r.destination(wk); err != nil {
			t.Fatal(err)
		}
		after := time.Now().In(zone).Format("2006-01-02")
		if name := filepath.Base(r.output); name != "zonewiki-"+before+".tar.gz" && name != "zonewiki-"+after+".tar.gz" {
			t.Errorf("in the zone %+d: %s, want the day %s", hours, name, after)
		}
	}
}
