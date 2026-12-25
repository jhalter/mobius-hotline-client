package internal

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"
)

// Names on a classic Mac can contain slashes and backslashes, but not colons,
// which separate its folders.
var (
	localNames  = newLocalNameReplacer(runtime.GOOS)
	serverNames = newServerNameReplacer(runtime.GOOS)
)

// leavesFolder reports whether some program could read name as a path that
// leads out of the folder it is in: one that starts at the root, or has ".."
// in it, with any system's separators. Windows ignores spaces and dots at the
// end of a name, and older versions took "..." for two folders up.
func leavesFolder(name string) bool {
	name = strings.TrimFunc(name, isBlank)
	parts := strings.FieldsFunc(name, func(r rune) bool { return strings.ContainsRune(`/\:`, r) })
	return strings.HasPrefix(name, "/") || strings.HasPrefix(name, `\`) ||
		slices.ContainsFunc(parts, func(part string) bool {
			onlyDots := strings.TrimFunc(part, func(r rune) bool { return r == '.' || isBlank(r) }) == ""
			return onlyDots && strings.Contains(part, ".")
		})
}

// isBlank reports whether r may show as nothing, or is a byte that is not valid
// UTF-8, which may be a space in another encoding.
func isBlank(r rune) bool {
	return unicode.IsSpace(r) || unicode.IsControl(r) || r == unicode.ReplacementChar
}

// toServerName returns the name to give a server for the local file or folder
// called name. It never returns a path out of a folder, which other people's
// clients might follow when they download the file: a local name that would be
// one is defused.
func toServerName(name string) string {
	converted := serverNames.Replace(name)
	if leavesFolder(converted) {
		return "_" + unsafeNameParts.Replace(converted)
	}
	return converted
}

var unsafeNameParts = strings.NewReplacer("/", "_", `\`, "_", ":", "_")

// validLocalName reports whether name names exactly one entry inside its
// folder on the operating system goos.
func validLocalName(goos, name string) bool {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, "/\x00") {
		return false
	}
	// Windows also separates folders by backslashes, uses colons for drives
	// and alternate data streams, and ignores dots and spaces at the end of a
	// name.
	return goos != "windows" || !strings.ContainsAny(name, `\:`) && strings.TrimRight(name, " .") != ""
}

// newLocalNameReplacer turns a server's name for a file into one to save it
// under. A slash becomes a colon, as on macOS, whose Finder shows it as a
// slash again. Windows can use none of these characters.
func newLocalNameReplacer(goos string) *strings.Replacer {
	if goos == "windows" {
		return strings.NewReplacer("/", "_", `\`, "_", ":", "_")
	}
	return strings.NewReplacer("/", ":")
}

// newServerNameReplacer turns the name of a local file into one for servers.
func newServerNameReplacer(goos string) *strings.Replacer {
	if goos == "windows" {
		return strings.NewReplacer()
	}
	return strings.NewReplacer(":", "/")
}

// localFileName returns the name to save a file or folder under that a server
// calls name. It refuses names that could mean another folder, or that the
// local filesystem can't represent. No honest server has a name that is a path
// out of the folder it is in.
func localFileName(name []byte) (string, error) {
	decoded := decodeHotlineText(name)
	local := localNames.Replace(decoded)
	if leavesFolder(decoded) || !validLocalName(runtime.GOOS, local) || !filepath.IsLocal(local) {
		return "", fmt.Errorf("unsafe name %q", decoded)
	}
	return local, nil
}
