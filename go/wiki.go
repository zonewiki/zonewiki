// One wiki, as a running Zonewiki has it: the type Wiki, which holds what
// the process keeps of a wiki beside its files, and wk, the one this
// process serves.
package main

// Wiki is one wiki as Zonewiki serves it: what the process keeps of it
// beside the files in its folder (an index, a cache, a lock, a count). It
// is made by newWiki and handed on as a pointer, never copied: its locks
// are its own.
//
// What a wiki keeps is a field here, not a variable at the top of a file
// (TestTheProcessKeepsNoNewState fails for a new one): a variable is the
// process's, so a test can't have a wiki of its own, what one test left is
// what the next one finds, and two wikis in one process would share it. The
// variables that are still there move here one by one, each under the name
// it had, so that pagesMu stays pagesMu wherever it is read about.
//
// How code reaches it, which holds until every function is handed its wiki
// and the variable wk is gone:
//
//   - A field is read as wk.field. A function that is handed a wiki, as its
//     receiver or as an argument, calls it wk: that hides the variable, so
//     the function's lines read the same before and after, and what it
//     reaches is the wiki it was handed.
//   - A goroutine that goes on after the call that started it is handed its
//     wiki (go func(wk *Wiki) { … }(wk)) and reads the variable nowhere,
//     nor does what it calls: by the time it runs, wk may be another wiki
//     (a test's next one), and it would write there what belongs here.
//     What it calls is handed the wiki in turn.
//   - wk is assigned where a wiki starts: in main, and by the tests'
//     testWiki, which gives a test a wiki of its own and puts the one
//     before back when the test ends, after what the test's wiki still had
//     running has ended.
//   - A field's zero value is ready to use where that can be; what has to
//     be made (a map) is made in newWiki.
type Wiki struct {
	// semantic is the index ZONE_SEMANTIC_SEARCH turns on, nil when it is
	// off: then search is by keywords only and pages have no Related
	// section. Set once, before the wiki answers a request (main; a test,
	// before it searches); the index has its own locks.
	semantic *semanticIndex
}

// newWiki: a wiki that keeps nothing yet.
func newWiki() *Wiki {
	return &Wiki{}
}

// wk is the wiki this process serves: the one way to a wiki's state for
// code that isn't handed its wiki yet (Wiki says how that is to change).
// It is there from the start, so that a command that serves nothing
// (zonewiki user, zonewiki export) finds one too.
var wk = newWiki()
