// Small rules of the settings that the wiki and its callers share: the
// state folder's name, a yes, a size, an email address, a secret compared,
// a host's name and a visitor's commits' author.

package people

import (
	"crypto/subtle"
	"errors"
	"math"
	"net/mail"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const (
	// VisitorAuthor: who a visitor's commits are by.
	VisitorAuthor = "anonymous"
)

// Zonewiki's own folder in the wiki: the settings file, the session key, the
// caches, drafts. None of it is in git (ExcludeState).
const StateDirName = ".zone"

// Truthy: a setting's value says yes: 1, true or yes, in any case. Anything
// else is no, the empty value too.
func Truthy(s string) bool {
	switch strings.ToLower(s) {
	case "1", "true", "yes":
		return true
	}
	return false
}

// HostName is a Host header's name without its port, lowercase ("[::1]:5080"
// → "[::1]", "Wiki.Example.org:443" → "wiki.example.org").
func HostName(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if strings.HasPrefix(host, "[") {
		before, _, _ := strings.Cut(host, "]")
		return before + "]"
	}
	before, _, _ := strings.Cut(host, ":")
	return before
}

// LocalHosts: the names Zonewiki answers at on its own machine, whatever the
// hosts setting has, each as HostName gives it.
func LocalHosts() []string { return []string{"localhost", "127.0.0.1", "[::1]"} }

// parseNoshare reads noshare (the settings file): "#tag" entries are tags, "folder/"
// entries folders (everything below them); a bare word counts as a tag.
func parseNoshare(spec string) (map[string]bool, []string) {
	tags, folders := map[string]bool{}, []string{}
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if strings.HasSuffix(item, "/") && !strings.HasPrefix(item, "#") {
			folders = append(folders, strings.ToLower(strings.Trim(item, "/"))+"/")
		} else if tag := NoshareTag(item); tag != "" {
			tags[tag] = true
		}
	}
	return tags, folders
}

// NoshareTag: a tag as noshare's are kept and a page's is asked for among
// them: lowercase, without its "#", blanks around it and what nobody sees
// (zero-width and control characters, a soft hyphen), an accent as one
// character with its letter. Two that look alike so far are one.
func NoshareTag(tag string) string {
	seen := strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) {
			return -1
		}
		return r
	}, tag)
	return strings.ToLower(norm.NFC.String(strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(seen), "#"))))
}

var localeRE = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8})*$`)

// SameSecret compares in constant time, as bytes, so non-ASCII passwords work.
func SameSecret(given, secret string) bool {
	return subtle.ConstantTimeCompare([]byte(given), []byte(secret)) == 1
}

var domainRE = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+[a-z][a-z0-9-]*[a-z0-9]$`)

// ValidEmail: a bare address, user@domain, nothing else (no name, no
// comments), as a mail header can carry it, in ASCII: an address names
// an account at the login, and only in ASCII do lowercasing and case
// folding agree, so no look-alike ("alİce") is another user's address.
func ValidEmail(s string) bool { return isASCII(s) && addressShape(s) }

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII })
}

// addressShape: ValidEmail without the ASCII rule, what the settings file
// takes from before it (NonASCIIEmailLines warns of those).
func addressShape(s string) bool {
	if len(s) > 254 || strings.ContainsAny(s, " \t\r\n<>\"(),;:\\[]") {
		return false
	}
	a, err := mail.ParseAddress(s)
	if err != nil || a.Name != "" || a.Address != s {
		return false
	}
	_, domain, _ := strings.Cut(s, "@")
	return domainRE.MatchString(strings.ToLower(domain))
}

var sizeRE = regexp.MustCompile(`(?i)^([0-9]+(?:\.[0-9]+)?) *(|b|bytes?|kb|mb|gb|tb)$`)

// ParseSize: a size as the settings file writes it: bytes, or a number with
// KB, MB, GB or TB (1024 apart, as Zonewiki's caps have always counted: 100 MB is
// 100 × 1024 × 1024 bytes); "1.5GB" too. At least 1 byte.
func ParseSize(s string) (int64, error) {
	m := sizeRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0, errors.New("not a size")
	}
	n, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0, err
	}
	shift := map[string]uint{"kb": 10, "mb": 20, "gb": 30, "tb": 40}[strings.ToLower(m[2])]
	n *= float64(int64(1) << shift)
	if n < 1 || n > math.MaxInt64/2 {
		return 0, errors.New("not a size")
	}
	return int64(n), nil
}
