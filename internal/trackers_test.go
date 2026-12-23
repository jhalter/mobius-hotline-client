package internal

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
)

func record(addr, name string, users, tlsPort uint16) hotline.ServerRecord {
	a := netip.MustParseAddrPort(addr)
	return hotline.ServerRecord{IP: a.Addr(), Port: a.Port(), Name: name, NumUsers: users, TLSPort: tlsPort}
}

func TestMergeServersListsEachServerOnce(t *testing.T) {
	first := []hotline.ServerRecord{
		record("10.0.0.1:5500", "Alpha", 2, 0),
		record("10.0.0.2:5500", "Beta", 5, 5502),
		record("10.0.0.2:5600", "Beta's other server", 0, 0),
	}
	// The first lines are as tracker.preterhuman.net lists them.
	second := []hotline.ServerRecord{
		record("66.209.184.244:5500", "Higher Intellect Tracker", 0, 0),
		record("66.209.184.244:5500", "------------------------", 0, 0),
		record("10.0.0.2:5500", "Beta (old name)", 1, 0),
		record("10.0.0.1:5500", "Alpha!", 4, 5501),
		record("66.209.184.244:5500", "higher intellect", 3, 0),
		record("10.0.0.3:5500", "Gamma", 0, 0),
	}
	want := []hotline.ServerRecord{
		record("10.0.0.1:5500", "Alpha!", 4, 5501),
		record("10.0.0.2:5500", "Beta", 5, 5502),
		record("10.0.0.2:5600", "Beta's other server", 0, 0),
		record("66.209.184.244:5500", "higher intellect", 3, 0),
		record("10.0.0.3:5500", "Gamma", 0, 0),
	}
	if got := mergeServers([][]hotline.ServerRecord{first, second}); !slices.Equal(got, want) {
		t.Fatalf("merged = %+v\nwant %+v", got, want)
	}
}

func TestMergeServersBetweenEqualEntries(t *testing.T) {
	const addr = "10.0.0.1:5500"
	merge := func(listings ...[]hotline.ServerRecord) string {
		t.Helper()
		merged := mergeServers(listings)
		if len(merged) != 1 {
			t.Fatalf("merged = %+v", merged)
		}
		return merged[0].Name
	}
	title, dashes, server := record(addr, "The Tracker", 0, 0), record(addr, "-----", 0, 0), record(addr, "The Server", 0, 0)
	if got := merge([]hotline.ServerRecord{title, dashes, server}); got != "The Server" {
		t.Errorf("an empty server lost to its tracker's title: %q", got)
	}
	if got := merge([]hotline.ServerRecord{server, dashes}); got != "The Server" {
		t.Errorf("a server lost to a row of dashes: %q", got)
	}
	if got := merge([]hotline.ServerRecord{server}, []hotline.ServerRecord{title}); got != "The Server" {
		t.Errorf("the first tracker did not win: %q", got)
	}
	if got := merge([]hotline.ServerRecord{dashes}, []hotline.ServerRecord{server}); got != "The Server" {
		t.Errorf("a row of dashes hid a server on another tracker: %q", got)
	}
}

// trackerDials answers dials to some trackers and fails or ignores others.
func trackerDials(answers map[string]error) dialContextFunc {
	return func(ctx context.Context, _, addr string) (net.Conn, error) {
		err, ok := answers[addr]
		switch {
		case !ok: // never answers
			<-ctx.Done()
			return nil, ctx.Err()
		case err != nil:
			return nil, err
		}
		return newTrackerEffectsConn(trackerEffectsListingResponse()), nil
	}
}

func TestFetchTrackersMergesAndToleratesFailures(t *testing.T) {
	dial := trackerDials(map[string]error{"one:5498": nil, "two:5498": nil, "down:5498": errors.New("refused")})

	list, ok := fetchTrackers(context.Background(), []string{"one:5498", "two:5498"}, dial, time.Minute)().(trackerListMsg)
	if !ok || len(list.servers) != 1 || len(list.failures) != 0 {
		t.Fatalf("two trackers with the same server: %+v", list)
	}
	list, ok = fetchTrackers(context.Background(), []string{"down:5498", "one:5498"}, dial, time.Minute)().(trackerListMsg)
	if !ok || len(list.servers) != 1 || len(list.failures) != 1 || list.failures[0].addr != "down:5498" {
		t.Fatalf("one tracker down: %+v", list)
	}
}

func TestFetchTrackersDoesNotWaitLongForASilentTracker(t *testing.T) {
	dial := trackerDials(map[string]error{"one:5498": nil})
	start := time.Now()
	list, ok := fetchTrackers(context.Background(), []string{"silent:5498", "one:5498"}, dial, 10*time.Millisecond)().(trackerListMsg)
	if took := time.Since(start); took > trackerDialTimeout/2 {
		t.Errorf("took %v", took)
	}
	if !ok || len(list.servers) != 1 || len(list.failures) != 1 || !strings.Contains(list.failures[0].text, "silent:5498 is not responding") {
		t.Fatalf("list = %+v", list)
	}
}

func TestFetchTrackersWithNoneToShow(t *testing.T) {
	dial := trackerDials(map[string]error{"one:5498": errors.New("cause one"), "two:5498": errors.New("cause two")})
	both, ok := fetchTrackers(context.Background(), []string{"one:5498", "two:5498"}, dial, time.Minute)().(errorMsg)
	if !ok || !strings.Contains(both.text, "one:5498") || !strings.Contains(both.text, "two:5498") || !strings.Contains(both.text, "Settings") ||
		!strings.Contains(both.err.Error(), "cause one") || !strings.Contains(both.err.Error(), "cause two") {
		t.Fatalf("both down: %+v", both)
	}
	only, ok := fetchTrackers(context.Background(), []string{"one:5498"}, dial, time.Minute)().(errorMsg)
	if !ok || !strings.HasPrefix(only.text, "Could not connect to one:5498") {
		t.Fatalf("the only tracker down: %+v", only)
	}
	none, ok := fetchTrackers(context.Background(), nil, dial, time.Minute)().(errorMsg)
	if !ok || !strings.HasPrefix(none.text, "No tracker is set.") {
		t.Fatalf("no trackers: %+v", none)
	}
}

func TestAMissingTrackerIsReportedOverTheList(t *testing.T) {
	m := newTestModel(t)
	var logged bytes.Buffer
	m.logger = slog.New(slog.NewTextHandler(&logged, nil))
	m.prefs.Trackers = []string{"one:5498", "down:5498"}
	m.networkDial = trackerDials(map[string]error{"one:5498": nil, "down:5498": errors.New("the cause")})
	batch := m.handleHomeTrackerMsg()().(tea.BatchMsg)
	if text := ansi.Strip(m.loadingScreen.View().Content); !strings.Contains(text, "Connecting to trackers") {
		t.Errorf("loading screen: %s", text)
	}
	_, _ = m.Update(batch[1]())
	if m.CurrentScreen() != ScreenTracker || len(m.trackerScreen.list.Items()) != 1 {
		t.Fatalf("on screen %v", m.CurrentScreen())
	}
	if len(m.toasts) != 1 || m.toasts[0].text != "No list from down:5498" || !strings.Contains(logged.String(), "the cause") {
		t.Fatalf("toasts %+v, log %s", m.toasts, logged.String())
	}
}

func TestReadConfigTrackers(t *testing.T) {
	tests := map[string]struct {
		config string
		want   []string
	}{
		"several":                 {"Trackers: [a:1, b:2]\n", []string{"a:1", "b:2"}},
		"none":                    {"Trackers: []\n", nil},
		"the one default of old":  {"Tracker: hltracker.com:5498\n", defaultTrackers},
		"another one from before": {"Tracker: mine.example:5498\n", []string{"mine.example:5498"}},
		"several over one":        {"Tracker: old:1\nTrackers: [new:2]\n", []string{"new:2"}},
		"none over one":           {"Tracker: hltracker.com:5498\nTrackers: []\n", nil},
		"neither":                 {"Username: me\n", nil},
	}
	for name, test := range tests {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(test.config), 0o600); err != nil {
			t.Fatal(err)
		}
		settings, err := readConfig(path)
		if err != nil || !slices.Equal(settings.Trackers, test.want) {
			t.Errorf("%s: trackers %q, %v; want %q", name, settings.Trackers, err, test.want)
			continue
		}
		// Saved, they stay as they are.
		if err := SaveSettingsAtomic(path, *settings); err != nil {
			t.Fatal(err)
		}
		if again, err := readConfig(path); err != nil || !slices.Equal(again.Trackers, test.want) {
			t.Errorf("%s: saved and read back: %+v, %v", name, again, err)
		}
	}
}
