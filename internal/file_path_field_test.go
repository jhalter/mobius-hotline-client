package internal

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jhalter/go-hotline"
)

// mustFilePath encodes a "/"-separated path as the client sends it in a FieldFilePath.
func mustFilePath(t *testing.T, path string) []byte {
	t.Helper()
	field, err := filePathField(strings.Split(path, "/"))
	if err != nil {
		t.Fatal(err)
	}
	return field.Data
}

func TestFilePathField(t *testing.T) {
	field, err := filePathField([]string{"Music", "a/b"})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0, 2, 0, 0, 5, 'M', 'u', 's', 'i', 'c', 0, 0, 3, 'a', '/', 'b'}
	if field.Type != hotline.FieldFilePath || !bytes.Equal(field.Data, want) {
		t.Fatalf("filePathField() = %v %x, want %x", field.Type, field.Data, want)
	}

	if _, err := filePathField([]string{strings.Repeat("x", 256)}); err == nil {
		t.Fatal("filePathField() accepted a name longer than 255 bytes")
	}
}
