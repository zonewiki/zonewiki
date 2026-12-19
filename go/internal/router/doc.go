// Package router keeps a wiki in several stores, one per space's folder
// (design-router.md of the "one git repo per space" plan), each a
// storage.Store whose names are those below its folder: the Router (a
// rel routed to its store, a listing asked of every store it reaches, a
// landing refused across stores) over the prefix adapter (under, over
// Renamed), which translates a store's names to the wiki's and back at
// every edge. The store opens it behind OpenPages and lands through it
// (For, Rels).
package router
