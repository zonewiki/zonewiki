package shared

import (
	"maps"
	"slices"
	"sync"
	"time"
)

// HourlyCap counts what a key did in the last hour, up to Limit. Keys
// whose times all expired are dropped at most once an hour (swept), so
// that many askers, each once, don't grow by for good. In memory: a restart
// forgets.
// Open to pages and spaces, whose fields hold theirs.
//
//zone:door pages spaces
type HourlyCap struct {
	sync.Mutex
	Limit int
	by    map[string][]time.Time
	swept time.Time
}

// NewHourlyCap: a cap of limit an hour, nothing counted yet.
// Open to pages and spaces, which make theirs.
//
//zone:door pages spaces
func NewHourlyCap(limit int) *HourlyCap {
	return &HourlyCap{Limit: limit, by: map[string][]time.Time{}}
}

// Take counts one for key at the wiki's time; false when key had Limit in
// the last hour.
func (c *HourlyCap) Take(wiki interface{ Now() time.Time }, key string) bool {
	c.Lock()
	defer c.Unlock()
	now := wiki.Now()
	expired := func(t time.Time) bool { return now.Sub(t) >= time.Hour }
	if now.Sub(c.swept) >= time.Hour {
		maps.DeleteFunc(c.by, func(_ string, ts []time.Time) bool { return len(ts) == 0 || expired(ts[len(ts)-1]) })
		c.swept = now
	}
	recent := slices.DeleteFunc(c.by[key], expired)
	if len(recent) >= c.Limit {
		c.by[key] = recent
		return false
	}
	c.by[key] = append(recent, now)
	return true
}
