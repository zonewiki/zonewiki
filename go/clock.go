// The wiki's clock and timezone (docs/spec/users.md, The wiki's timezone):
// every time Zonewiki shows and every day it reckons is in the wiki's
// timezone, asked here, never as time.Local.
package main

import "time"

// now is Zonewiki's clock, in the wiki's timezone (zone): what day it is,
// what is due, when the morning is. A test sets the wiki's clock instead
// (Wiki.clock).
func (wk *Wiki) now() time.Time {
	if wk.clock != nil {
		return wk.clock()
	}
	return time.Now().In(wk.zone())
}

// zone: the wiki's timezone, the setting timezone; unset, the process's
// (TZ). Every time Zonewiki shows, and every day it reckons, is in it:
// asked here, never as time.Local.
func (wk *Wiki) zone() *time.Location {
	if s := wk.current.Load(); s != nil && s.Zone != nil {
		return s.Zone
	}
	return serverZone()
}

// serverZone: the process's timezone (TZ), which a wiki without the
// setting keeps.
func serverZone() *time.Location { return time.Local }
