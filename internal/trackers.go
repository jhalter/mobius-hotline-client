package internal

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// defaultTrackers are the trackers used until the user picks others.
var defaultTrackers = []string{defaultTracker, "tracker.preterhuman.net:5498"}

// trackerGrace is how much longer to wait for the other trackers once one has
// answered, so that one that is down doesn't hold up the list.
const trackerGrace = 3 * time.Second

// parseTrackers reads the trackers of the settings form, separated by commas
// or spaces, leaving out repeats.
func parseTrackers(text string) []string {
	var trackers []string
	for _, addr := range strings.FieldsFunc(text, func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
		if !slices.Contains(trackers, addr) {
			trackers = append(trackers, addr)
		}
	}
	return trackers
}

// migrateTracker returns the trackers for a config file from when there was
// only one. The default of the time was rarely a choice, so it becomes
// today's defaults; any other tracker stays the only one.
func migrateTracker(tracker string) []string {
	if tracker == defaultTracker {
		return slices.Clone(defaultTrackers)
	}
	return parseTrackers(tracker)
}

// trackerFailure is a tracker whose servers could not be listed.
type trackerFailure struct {
	addr string
	errorMsg
}

// fetchTrackers asks all the trackers for their servers at once and merges
// what they answer. The result is a trackerListMsg if any of them answered,
// and an errorMsg if none did. Once one has, the others get only grace more.
func fetchTrackers(parent context.Context, trackers []string, dial dialContextFunc, grace time.Duration) tea.Cmd {
	return func() tea.Msg {
		if len(trackers) == 0 {
			return trackerDialError("", errors.New("no tracker is set"))
		}
		ctx, cancel := context.WithCancel(parent)
		defer cancel() // hangs up on those not waited for

		type answer struct {
			tracker int
			msg     tea.Msg
		}
		answers := make(chan answer, len(trackers))
		for i, addr := range trackers {
			go func() { answers <- answer{i, fetchTrackerListWithContext(ctx, addr, dial)()} }()
		}

		results := make([]tea.Msg, len(trackers))
		var graceOver <-chan time.Time
	waiting:
		for range trackers {
			select {
			case a := <-answers:
				results[a.tracker] = a.msg
				if _, ok := a.msg.(trackerListMsg); ok && graceOver == nil {
					graceOver = time.After(grace)
				}
			case <-graceOver:
				break waiting
			}
		}

		var listings [][]hotline.ServerRecord
		var failures []trackerFailure
		for i, result := range results {
			switch result := result.(type) {
			case trackerListMsg:
				listings = append(listings, result.servers)
			case errorMsg:
				failures = append(failures, trackerFailure{trackers[i], result})
			default: // still waiting
				failures = append(failures, trackerFailure{trackers[i], trackerDialError(trackers[i], context.DeadlineExceeded)})
			}
		}
		if len(listings) == 0 {
			return trackersError(failures)
		}
		return trackerListMsg{servers: mergeServers(listings), failures: failures}
	}
}

// trackersError describes a failure to list the servers of every tracker.
func trackersError(failures []trackerFailure) errorMsg {
	if len(failures) == 1 {
		return failures[0].errorMsg
	}
	text := "None of your trackers could list their servers.\n"
	var errs []error
	for _, failure := range failures {
		reason, _, _ := strings.Cut(failure.text, "\n")
		text += "\n• " + reason
		errs = append(errs, fmt.Errorf("%s: %w", failure.addr, failure.err))
	}
	return errorMsg{text: text + "\n\nCheck your internet connection, or choose other trackers in Settings.", err: errors.Join(errs...)}
}

// mergeServers joins the listings of several trackers, in order, with each
// server in it once. A server is its address and port: its name can differ
// from one tracker to the next.
//
// Trackers also list lines of their own, such as a title and a row of dashes,
// under the address of a server they list further down. So of the entries for
// an address, the one with the most users stands for it, and among equals the
// last one of the first tracker that has it, unless its name is only dashes
// or the like.
func mergeServers(listings [][]hotline.ServerRecord) []hotline.ServerRecord {
	type entry struct {
		at      int // where it is in merged
		listing int // which listing it came from
	}
	seen := make(map[netip.AddrPort]entry)
	merged := []hotline.ServerRecord{}
	for listing, servers := range listings {
		for _, server := range servers {
			addr := netip.AddrPortFrom(server.IP, server.Port)
			known, ok := seen[addr]
			if !ok {
				seen[addr] = entry{len(merged), listing}
				merged = append(merged, server)
				continue
			}
			kept := &merged[known.at]
			// Not every tracker passes on the TLS port.
			tlsPort := kept.TLSPort
			if tlsPort == 0 {
				tlsPort = server.TLSPort
			}
			if betterServer(server, *kept, known.listing == listing) {
				*kept = server
				seen[addr] = entry{known.at, listing}
			}
			kept.TLSPort = tlsPort
		}
	}
	return merged
}

// betterServer reports whether server says more about its address than kept,
// an earlier entry for it; sameTracker says that both are from one tracker.
func betterServer(server, kept hotline.ServerRecord, sameTracker bool) bool {
	named, keptNamed := hasWords(server.Name), hasWords(kept.Name)
	switch {
	case named != keptNamed:
		return named
	case server.NumUsers != kept.NumUsers:
		return server.NumUsers > kept.NumUsers
	default:
		return sameTracker
	}
}

// hasWords reports whether a name has any letters or digits in it.
func hasWords(name string) bool {
	return strings.ContainsFunc(hotlineText([]byte(name)), func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

// reportTrackerFailures logs why trackers are missing from the list on
// screen, and says so.
func (m *Model) reportTrackerFailures(failures []trackerFailure) tea.Cmd {
	for _, failure := range failures {
		m.logger.Error("Could not list a tracker's servers", "tracker", failure.addr, "err", failure.err)
	}
	switch len(failures) {
	case 0:
		return nil
	case 1:
		return m.pushToast(toastError, "No list from "+singleLineText(failures[0].addr))
	default:
		return m.pushToast(toastError, fmt.Sprintf("No list from %d trackers", len(failures)))
	}
}
