// Package router keeps a wiki in several stores, one per space's folder
// (design-router.md of the "one git repo per space" plan), each a
// storage.Store whose names are those below its folder. So far it holds
// the prefix adapter alone (under, over Renamed): a store's names
// translated to the wiki's and back at every edge. Nothing uses it yet.
package router
