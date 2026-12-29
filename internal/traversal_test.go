package internal

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// hostileNames try to lead out of the folder they are in on some operating
// system.
var hostileNames = []string{
	"..", ".", "", "../secret.txt", "../../secret.txt", "/secret.txt", "/../secret.txt", "//secret.txt",
	"a/../../secret.txt", "a/..", "..//", "./../secret.txt", ".. /secret.txt", " ../secret.txt",
	`..\secret.txt`, `..\..\secret.txt`, `\secret.txt`, `\\host\share`, `a\..\..\secret.txt`, `..\/secret.txt`, `a/..\secret.txt`,
	"..:secret.txt", "a:..:..:secret.txt", `C:\..\secret.txt`, `C:..\secret.txt`, "..::$DATA",
	".../x", `...\...\x`, ".. ./x", ". ./x", " /etc/x", ` \\h\s`, "...", ".\t.", "\t/etc/x", "x/.\f.",
	"\x00", "a\x00/../secret.txt", "..\x00", "caf\x8e/../../secret.txt",
}

// pathParts splits a name the way the most lenient program could: at any
// system's separators, ignoring the spaces and dots around a part. A part of
// nothing else but them is not a name.
var (
	pathParts = regexp.MustCompile(`[/\\:]`)
	dotsOnly  = regexp.MustCompile(`^\s*\.[\s.]*$`)
)

func FuzzNamesStayInTheirFolder(f *testing.F) {
	for _, name := range append(hostileNames, "AC/DC", "caf\x8e.txt", "é/日本.txt", "\xca/", ".\xca./x") {
		f.Add([]byte(name))
	}
	f.Fuzz(func(t *testing.T, name []byte) {
		if local, err := localFileName(name); err == nil {
			// Exactly one entry in the folder, which cleaning does not change.
			got := filepath.Join("/downloads", local)
			if rest, ok := strings.CutPrefix(got, "/downloads/"); !ok || rest != local || strings.ContainsAny(local, "/\x00") {
				t.Fatalf("%q is saved as %q", name, got)
			}
		}
		// A local file can have any name without a slash.
		onDisk := strings.NewReplacer("/", ":", "\x00", "").Replace(string(name))
		if onDisk == "" || onDisk == "." || onDisk == ".." {
			return
		}
		for _, encoding := range []textEncoding{sendMacRoman, sendUTF8} {
			sent := decodeHotlineText(encoding.encode(toServerName(onDisk)))
			if trimmed := strings.TrimSpace(sent); sent == "" || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, `\`) {
				t.Fatalf("%q is uploaded as %q", onDisk, sent)
			}
			for _, part := range pathParts.Split(sent, -1) {
				if dotsOnly.MatchString(part) {
					t.Fatalf("%q is uploaded as %q", onDisk, sent)
				}
			}
		}
	})
}

func TestLocalNamesOnWindows(t *testing.T) {
	for _, name := range hostileNames {
		if got := newLocalNameReplacer("windows").Replace(name); validLocalName("windows", got) && (strings.ContainsAny(got, `/\:`) || strings.TrimRight(got, " .") == "") {
			t.Errorf("%q is saved as %q", name, got)
		}
	}
	for _, name := range []string{"..", ".. ", "... ", ". .", `a\b`, "C:", "a:$DATA", "a/b", ""} {
		if validLocalName("windows", name) {
			t.Errorf("%q is a valid name", name)
		}
	}
}

// snapshot returns the content of every file, and every folder, under root.
func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		found[name] = entry.Type().String()
		if entry.Type().IsRegular() {
			data, err := os.ReadFile(name)
			found[name] += string(data)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// A server must not be able to write outside the download folder, whatever it
// calls its files.
func TestServersCannotWriteOutsideTheDownloadFolder(t *testing.T) {
	m := newTestModel(t)
	for _, bad := range hostileNames {
		base := t.TempDir()
		downloads := filepath.Join(base, "outer", "downloads")
		root := filepath.Join(downloads, "folder")
		if err := os.MkdirAll(filepath.Join(root, "dir"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{"secret.txt", "outer/secret.txt", "outer/downloads/secret.txt"} {
			if err := os.WriteFile(filepath.Join(base, file), []byte("CANARY"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		before := snapshot(t, base)
		if path, err := resolveDownloadPath(downloads, bad, true); err == nil {
			t.Errorf("file %q is saved as %q", bad, path)
		}
		for _, segments := range [][]string{{bad}, {bad, "x.txt"}, {"dir", bad}, {"dir", bad, bad, "secret.txt"}} {
			for _, itemType := range []uint16{folderItemTypeFile, folderItemTypeFolder} {
				conn := newScriptedTransferConn(testItemHeader(itemType, segments...))
				if err := m.receiveFolderItems(conn, root, "task", 1, downloadFormat{}, openDownloadOutput); err == nil || !strings.Contains(err.Error(), "unsafe name") {
					t.Errorf("folder item %q: %v", segments, err)
				}
			}
		}
		if after := snapshot(t, base); !maps.Equal(before, after) {
			t.Errorf("%q changed files: %v", bad, after)
		}
	}
}
