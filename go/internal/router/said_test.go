package router

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// saidLines: the lines f logs of stores that couldn't answer.
func saidLines(t *testing.T, f func()) []string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	f()
	os.Stderr = was
	_ = w.Close()
	out, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "couldn't answer") {
			lines = append(lines, line)
		}
	}
	return lines
}

// A store that can't answer is in the log once per cause, however many
// listings reach it, the whole wiki's or its own: again when its cause
// changes, and when it answered in between; a request that ended says
// nothing of the store and is told each time.
func TestRouterLogsAFailedStoreOncePerCause(t *testing.T) {
	errs := map[Key]error{}
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		return routerListing{errs: errs, key: key}, nil
	}
	r := New(routerSpaces, Fixed("dev", "zeta"), open, routerRules)
	list := func() []string {
		return saidLines(t, func() {
			for _, in := range []storage.Scope{storage.Whole(), storage.Under("dev"), storage.Under("zeta")} {
				_ = r.Names(context.Background(), in, func(string) bool { return true })
			}
		})
	}
	for i, c := range []struct {
		dev  error
		want int
		says string
	}{
		{nil, 0, ""}, {errors.New("shut"), 1, "shut"}, {errors.New("shut"), 0, ""}, {errors.New("torn"), 1, "torn"},
		{nil, 0, ""}, {errors.New("torn"), 1, "torn"}, {context.Canceled, 2, "canceled"}, {errors.New("torn"), 0, ""},
	} {
		errs["dev"] = c.dev
		got := list()
		if len(got) != c.want || c.want > 0 && (!strings.Contains(got[0], `"dev"`) || !strings.Contains(got[0], c.says)) {
			t.Errorf("listing %d (dev: %v) logged %q; want %d lines", i+1, c.dev, got, c.want)
		}
	}
}
