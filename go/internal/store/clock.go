// The wiki's clock and timezone (docs/spec/users.md, The wiki's timezone):
// every time Zonewiki shows and every day it reckons is in the wiki's
// timezone, asked here, never as time.Local.

package store

import "time"

// Now is Zonewiki's clock, in the wiki's timezone (zone): what day it is,
// what is due, when the morning is. A test sets the wiki's clock instead
// (Store.Clock).
// Open as the clock, no page.
//
//zone:door web
func (st *Store) Now() time.Time {
	if st.Clock != nil {
		return st.Clock()
	}
	return time.Now().In(st.Zone())
}

// Zone: the wiki's timezone, the setting timezone; unset, the process's
// (TZ). Every time Zonewiki shows, and every day it reckons, is in it:
// asked here, never as time.Local.
// Open as the clock, no page.
//
//zone:door web mcp
func (st *Store) Zone() *time.Location {
	if s := st.Current.Load(); s != nil && s.Zone != nil {
		return s.Zone
	}
	return ServerZone()
}

// ServerZone: the process's timezone (TZ), which a wiki without the
// setting keeps.
// Open to the doors as it asks no Store.
//
//zone:door
func ServerZone() *time.Location { return time.Local }
