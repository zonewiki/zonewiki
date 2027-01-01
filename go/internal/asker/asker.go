// Package asker: who is asking. Every question about who may see or change
// something is asked for an Asker, not for a user's name: a user, or
// something acting for them that was given less than they have (an
// assistant's connection). An Asker never has more than its user.
//
// Name says who it is: whose pages and tasks are its own, who a change is
// by. What it may see and change is asked of the Asker itself, where the
// rules are (go/internal/access/access.go), so a limit holds at every door.
package asker

import (
	"encoding/json"
	"slices"
)

// Asker is whoever asks. Name is the user ("" for Zonewiki itself). The
// rest is what it was given less than its user has, each only ever taking
// away; all zero: the user themselves, with all they may.
type Asker struct {
	Name string
	// ReadOnly: it reads what its user sees and changes nothing (an
	// assistant's connection its user let only read).
	ReadOnly bool
	// ByToken: its request came with a token (an assistant, a script), not
	// from a signed-in browser: it doesn't write the wiki's guide
	// (go/internal/access: writesGuide), whoever its user is.
	ByToken bool
	// NoPrivate: it wasn't given its user's private place: their private
	// pages, notes and tasks are not there for it.
	NoPrivate bool
	// OnlySpaces: of its user's spaces it was given only those in Spaces
	// (their names A–Z, each whole, the main space's among them as "main";
	// none: no space at all). False: every space its user is in, also one
	// they join later.
	OnlySpaces bool
	Spaces     []string
	// Under: the settings it is asked under where they aren't those in
	// effect, opaque here (nil: those in effect): a write is asked
	// under Since's and under those in effect (go/internal/access:
	// SettingsUnder, UnderBoth).
	Under any
	// Since: the settings its request was let in under, opaque as Under
	// (nil: it came with no request, or is kept beyond one). A write must be
	// allowed by them too (UnderBoth), so that a request running across a
	// change writes nothing that either set refuses.
	Since any
}

// HasPrivate: its user's private place is there for it.
func (a Asker) HasPrivate() bool { return !a.NoPrivate }

// HasSpace: the space of that name is there for it, if its user is in the
// space (which is asked where the spaces' lists are: this only ever takes
// away).
func (a Asker) HasSpace(name string) bool {
	return !a.OnlySpaces || slices.Contains(a.Spaces, name)
}

// Narrowed: it was given less than its user sees (not: less than they may
// change, ReadOnly).
func (a Asker) Narrowed() bool { return a.NoPrivate || a.OnlySpaces }

// WithSpaces: a given only these of its user's spaces, by name (the main
// space's "main"); none: no space at all.
func (a Asker) WithSpaces(names []string) Asker {
	names = slices.Clone(names)
	slices.Sort(names)
	a.OnlySpaces, a.Spaces = true, slices.Compact(names)
	return a
}

// User: the user name themselves, with all they may: a person in the
// browser, and what Zonewiki asks about a user it knows by name (whom a task is
// given to, who gets a mail).
func User(name string) Asker { return Asker{Name: name} }

// String: the name, so a log line or a message that is handed an Asker
// names the user.
func (a Asker) String() string { return a.Name }

// MarshalJSON: the name, so an Asker put into an answer by mistake reads as
// what was meant, never as its fields.
func (a Asker) MarshalJSON() ([]byte, error) { return json.Marshal(a.Name) }
