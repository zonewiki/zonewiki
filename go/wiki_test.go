package main

// wk is the wiki a test works on: the tests' functions reach it by this
// name, as the server's functions reach the wiki they are handed by theirs.
// testWiki gives a test a wiki of its own here and puts the one before back
// when the test ends; a test without one works on the wiki the test run
// starts with, which has no folder and no settings. The server's own code
// doesn't see this variable: a function there is handed its wiki.
var wk *Wiki

func init() { wk = newWiki() }
