// The settings file's edits, the same for the commands (commands.go) and
// the browser (the admin page, the Groups page, sign-up and the links): a
// user's role, groups and whether disabled, a group's section, a file
// saved only when the settings it makes are good and onto the file as it
// was read (saveConfig), and a change the running Zonewiki takes at once
// (changeSettings). And a group in a line, and who a change took out of
// one.
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/settingsfile"
)

// saveConfig writes f, if the settings it makes are good.
func (wk *Wiki) saveConfig(f *settingsfile.File) error {
	if len(f.Lines) == 0 || !strings.HasPrefix(strings.TrimSpace(f.Lines[0]), "#") {
		header := []string{"# Zonewiki's settings and users (docs/spec/users.md). " +
			"Zonewiki reloads this file when it changes."}
		if len(f.Lines) > 0 && strings.TrimSpace(f.Lines[0]) != "" {
			header = append(header, "")
		}
		f.Lines = append(header, f.Lines...)
	}
	parsed, err := parseConfig(f.Text())
	var s *Settings
	if err == nil {
		s, err = loadSettings(parsed)
	}
	if err == nil {
		err = keepsAdmin(settingsOf(f.Read), s)
	}
	if err != nil {
		return fmt.Errorf("not changed: %w", err)
	}
	// One command at a time, and only onto the file it read: another's
	// change in between (a command, an editor) isn't overwritten.
	if err := os.MkdirAll(filepath.Dir(wk.configPath()), 0o777); err != nil {
		return err
	}
	unlock, err := lockFile(wk.configPath() + ".lock")
	if err != nil {
		return err
	}
	defer unlock()
	b, err := os.ReadFile(wk.configPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if string(b) != f.Read {
		return fmt.Errorf("not changed: %s changed while this command ran. Run it again.", configName())
	}
	return settingsfile.Write(wk.configPath(), f.Text())
}

// settingsOf: the settings text makes; empty ones if it has an error (a
// file Zonewiki doesn't start with has no admin to keep).
func settingsOf(text string) *Settings {
	if f, err := parseConfig(text); err == nil {
		if s, err := loadSettings(f); err == nil {
			return s
		}
	}
	return &Settings{}
}

// setUserRole writes a user's role in the settings file (editor, the
// default: no key). One edit for the command and the admin page.
func setUserRole(f *settingsfile.File, name, role string) {
	if role == roleEditor {
		f.Unset(name, "role")
	} else {
		f.Set(name, "role", role)
	}
}

// setUserDisabled writes whether a user is disabled; enabled, they are
// approved too (pending goes: a sign-up waiting for an admin). One edit
// for the command and the admin page.
func setUserDisabled(f *settingsfile.File, name string, disabled bool) {
	if disabled {
		f.Set(name, "disabled", "yes")
		return
	}
	f.Unset(name, "disabled")
	f.Unset(name, "pending")
}

// setGroups writes a user's groups in the settings file (none: no key).
func setGroups(f *settingsfile.File, name string, groups []string) {
	if len(groups) == 0 {
		f.Unset(name, "groups")
	} else {
		f.Set(name, "groups", strings.Join(groups, ", "))
	}
}

// setIncludes writes what a group includes in the settings file (nothing:
// no key, and no section when it says nothing else: the group is its name
// on users again).
func setIncludes(f *settingsfile.File, name string, includes []string) {
	setGroupKey(f, name, "includes", includes)
}

// setOwners writes a group's owners in the settings file (none: no key).
func setOwners(f *settingsfile.File, name string, owners []string) {
	setGroupKey(f, name, "owners", owners)
}

// setGroupKey writes a key of a group's section (no values: the key goes,
// and with its last key the section).
func setGroupKey(f *settingsfile.File, name, key string, values []string) {
	if len(values) > 0 {
		f.SetGroup(name, key, strings.Join(values, ", "))
		return
	}
	f.UnsetGroup(name, key)
	if parsed, err := parseConfig(f.Text()); err == nil {
		if g := parsed.Group(name); g != nil && len(g.Values) == 0 {
			f.RemoveGroup(name)
		}
	}
}

// groupLine: a group as the commands and the admin page say it: "product
// includes dev, design: alice, bob", "dev: alice", "old: nobody is in it".
func groupLine(s *Settings, group string) string {
	line := group
	if in := s.Includes[group]; len(in) > 0 {
		line += " includes " + strings.Join(in, ", ")
	}
	if owners := s.Owners[group]; len(owners) > 0 {
		line += " (owners: " + strings.Join(owners, ", ") + ")"
	}
	if members := s.groupMembers(group); len(members) > 0 {
		return line + ": " + strings.Join(members, ", ")
	}
	return line + ": nobody is in it"
}

// leftGroup: who was in group with the settings before and is no longer,
// A–Z: whom a narrowing takes its lists and pages from.
func leftGroup(before, now *Settings, group string) []string {
	var left []string
	for _, name := range before.groupMembers(group) {
		if !now.memberOf(name, group) {
			left = append(left, name)
		}
	}
	return left
}

// changeSettings applies edit to the settings file and saves it as the
// commands do (saveConfig), then has Zonewiki take it now instead of within
// the second (it takes effect once the requests running end, this one
// too). The log names user as who made it.
func (wk *Wiki) changeSettings(user string, edit func(f *settingsfile.File) error) error {
	f, err := readConfigFile(wk.configPath())
	if err != nil {
		return err
	}
	if f == nil {
		f = settingsfile.Empty()
	}
	if err := edit(f); err != nil {
		return err
	}
	if err := wk.saveConfig(f); err != nil {
		return err
	}
	wk.settingsAuthor.Store(&user)
	wk.reloadMu.Lock()
	wk.lastLook = time.Time{}
	wk.reloadMu.Unlock()
	wk.reloadSettings()
	return nil
}
