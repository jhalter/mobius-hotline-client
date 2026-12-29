package internal

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/jhalter/hotline"
)

func TestNameReplacers(t *testing.T) {
	const name = `AC/DC \ live`
	for goos, want := range map[string]struct{ local, server string }{
		"linux":   {`AC:DC \ live`, name},
		"darwin":  {`AC:DC \ live`, name},
		"windows": {"AC_DC _ live", "AC_DC _ live"},
	} {
		local := newLocalNameReplacer(goos).Replace(name)
		if server := newServerNameReplacer(goos).Replace(local); local != want.local || server != want.server {
			t.Errorf("%s: saved as %q and sent back as %q, want %q and %q", goos, local, server, want.local, want.server)
		}
	}
	if got := newLocalNameReplacer("windows").Replace(`C:\x`); got != "C__x" {
		t.Errorf("a drive on Windows is saved as %q", got)
	}
}

func TestDownloadsWithSlashesInTheirNames(t *testing.T) {
	dir := t.TempDir()
	const name = `AC/DC \ live`
	local := localNames.Replace(name)
	if got, err := resolveDownloadPath(dir, name, true); err != nil || got != filepath.Join(dir, local) {
		t.Errorf("a file is saved as %q, %v", got, err)
	}
	header := testItemHeader(0, name, name)
	conn := newScriptedTransferConn(header)
	if item, err := readFolderItemHeader(conn); err != nil || !slices.Equal(item.segments, []string{local, local}) {
		t.Errorf("a folder item is saved as %q, %v", item.segments, err)
	}
}

func TestUploadsWithSlashesInTheirNames(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("local names can't have a stand-in for a slash")
	}
	dir := filepath.Join(t.TempDir(), "AC:DC")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "a:b.txt")
	if err := os.WriteFile(file, []byte("data"), 0o600); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{dir: "AC/DC", file: "a/b.txt"} {
		m, session, conn := connectTestSession(t)
		_, cmd := m.handleFileUploadPreparedMsg(m.prepareUpload(session.ID, path, nil, "", false, sendMacRoman)())
		runOutbox(t, m, session, cmd)
		kind := hotline.TranUploadFile
		if path == dir {
			kind = hotline.TranUploadFldr
		}
		sent := lastOfType(t, conn, kind)
		if got := string(sent.Field(hotline.FieldFileName).Data); got != want {
			t.Errorf("uploads %q as %q, want %q", path, got, want)
		}
	}
}
