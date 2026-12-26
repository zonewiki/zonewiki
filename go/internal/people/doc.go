// Package people: who the wiki's people are and where each is in: the
// settings (Settings, read from the settings file by LoadSettings, with
// their parsers), the users, their roles and the rules of their names
// (User, Roles), passwords and tokens as they are kept, the groups and
// who is in each, the spaces' files (Space, SpaceEntry) and the space book
// they are read into, each place's member list (MemberList, MembersIn) and
// the people of each place, worked out once for each set of settings
// (Settings.People, with its own lock in peopleMemo).
//
// It knows no wiki and no asker's limits: which place a path is, who may
// see and change what, and what a connection given less may reach are
// package wiki's (place.go, membership.go, access.go), which asks here
// under the lock it holds and uses the types under its own names
// (peoplealias.go). Only the wiki may call what decides who is in what;
// go/guards/access_guard_test.go holds the web, the tools and package main to
// that (peopleWikiOnly). Its texts are its part of the catalog
// (messages.go). Start at Settings.
package people
