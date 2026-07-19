package internal

import (
	"reflect"
	"testing"
	"time"

	"github.com/jhalter/mobius/hotline"
)

func TestEncodeNewsPathRoundTrip(t *testing.T) {
	tests := [][]string{
		nil,
		{"General"},
		{"Top Level", "Nested Category"},
	}

	for _, path := range tests {
		field := hotline.NewField(hotline.FieldNewsPath, encodeNewsPath(path))
		got, err := field.DecodeNewsPath()
		if err != nil {
			t.Fatalf("DecodeNewsPath(%q) error = %v", path, err)
		}
		if !reflect.DeepEqual(got, path) && !(len(got) == 0 && len(path) == 0) {
			t.Fatalf("news path round trip = %q, want %q", got, path)
		}
	}
}

func TestFormatBytes(t *testing.T) {
	tests := []struct {
		bytes int64
		want  string
	}{
		{bytes: 0, want: "0 B"},
		{bytes: 1023, want: "1023 B"},
		{bytes: 1024, want: "1.0 KB"},
		{bytes: 1536, want: "1.5 KB"},
		{bytes: 1024 * 1024, want: "1.0 MB"},
	}

	for _, tt := range tests {
		if got := formatBytes(tt.bytes); got != tt.want {
			t.Errorf("formatBytes(%d) = %q, want %q", tt.bytes, got, tt.want)
		}
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		duration time.Duration
		want     string
	}{
		{duration: 59*time.Second + 400*time.Millisecond, want: "0:59"},
		{duration: 59*time.Second + 600*time.Millisecond, want: "1:00"},
		{duration: 2*time.Minute + 3*time.Second, want: "2:03"},
		{duration: time.Hour + 2*time.Minute + 3*time.Second, want: "1:02:03"},
	}

	for _, tt := range tests {
		if got := formatDuration(tt.duration); got != tt.want {
			t.Errorf("formatDuration(%v) = %q, want %q", tt.duration, got, tt.want)
		}
	}
}
