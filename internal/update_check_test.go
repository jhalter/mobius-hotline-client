package internal

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseReleaseVersionAndCompare(t *testing.T) {
	tests := []struct {
		latest, current string
		newer           bool
	}{
		{"v0.5.0", "0.4.1", true},
		{"v0.4.2", "v0.4.1", true},
		{"v1.0.0", "0.9.9", true},
		{"v0.4.1", "0.4.1", false},
		{"v0.4.0", "0.4.1", false},
		{"v0.4.10", "0.4.9", true},
		{"v0.5.0", "0.5.0-rc1", true},
		{"v0.5.0-rc1", "0.5.0", false},
		{"v0.5", "0.4.9", true},
	}
	for _, test := range tests {
		latest, ok1 := parseReleaseVersion(test.latest)
		current, ok2 := parseReleaseVersion(test.current)
		if !ok1 || !ok2 {
			t.Fatalf("could not parse %q or %q", test.latest, test.current)
		}
		if got := latest.newerThan(current); got != test.newer {
			t.Errorf("%s newer than %s = %v, want %v", test.latest, test.current, got, test.newer)
		}
	}
	for _, bad := range []string{"", "dev", "v1.x.0", "1.2.3.4", "-1.0.0"} {
		if _, ok := parseReleaseVersion(bad); ok {
			t.Errorf("parseReleaseVersion(%q) succeeded", bad)
		}
	}
}

func TestFetchLatestRelease(t *testing.T) {
	tests := []struct {
		name    string
		status  int
		body    string
		want    string
		wantErr bool
	}{
		{"ok", http.StatusOK, `{"tag_name":"v0.5.0","name":"ignored"}`, "v0.5.0", false},
		{"not found", http.StatusNotFound, `{}`, "", true},
		{"no tag", http.StatusOK, `{"name":"x"}`, "", true},
		{"bad json", http.StatusOK, `nope`, "", true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("User-Agent") == "" {
					t.Error("request has no User-Agent; GitHub refuses those")
				}
				w.WriteHeader(test.status)
				_, _ = w.Write([]byte(test.body))
			}))
			defer server.Close()
			got, err := fetchLatestReleaseFrom(context.Background(), server.Client(), server.URL)
			if got != test.want || (err != nil) != test.wantErr {
				t.Fatalf("fetchLatestReleaseFrom() = (%q, %v)", got, err)
			}
		})
	}
}

func TestCheckForUpdate(t *testing.T) {
	old := Version
	t.Cleanup(func() { Version = old })
	release := func(tag string, err error) latestReleaseFunc {
		return func(context.Context) (string, error) { return tag, err }
	}
	tests := []struct {
		name     string
		version  string
		disabled bool
		fetch    latestReleaseFunc
		want     string // "" for no message; "-" for no command at all
	}{
		{"newer release", "0.4.1", false, release("v0.5.0", nil), "v0.5.0"},
		{"up to date", "0.4.1", false, release("v0.4.1", nil), ""},
		{"lookup failed", "0.4.1", false, release("", errors.New("offline")), ""},
		{"turned off", "0.4.1", true, release("v0.5.0", nil), "-"},
		{"dev build", "dev", false, release("v0.5.0", nil), "-"},
		{"no lookup", "0.4.1", false, nil, "-"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			Version = test.version
			m := newTestModel(t)
			m.prefs.DisableUpdateCheck = test.disabled
			m.latestRelease = test.fetch
			cmd := m.checkForUpdate()
			if test.want == "-" {
				if cmd != nil {
					t.Fatal("checked for an update when it should not have")
				}
				return
			}
			msg := cmd()
			got := ""
			if update, ok := msg.(updateAvailableMsg); ok {
				got = update.version
			} else if msg != nil {
				t.Fatalf("check returned %#v", msg)
			}
			if got != test.want {
				t.Fatalf("update = %q, want %q", got, test.want)
			}
		})
	}
}

func TestUpdateAvailableReachesTheHomeScreen(t *testing.T) {
	m := newTestModel(t)
	_, _ = m.Update(updateAvailableMsg{version: "v0.5.0"})
	if m.latestVersion != "v0.5.0" || m.homeScreen.latestVersion != "v0.5.0" {
		t.Fatalf("update = model %q, screen %q", m.latestVersion, m.homeScreen.latestVersion)
	}
	// A home screen built later still shows it.
	if NewHomeScreen(m).latestVersion != "v0.5.0" {
		t.Fatal("a new home screen lost the update")
	}
}
