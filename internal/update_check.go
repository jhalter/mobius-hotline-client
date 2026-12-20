package internal

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// latestReleaseURL is GitHub's API for the newest published, non-prerelease
// release of the client.
const latestReleaseURL = "https://api.github.com/repos/jhalter/mobius-hotline-client/releases/latest"

// updateCheckTimeout bounds the startup check so a slow network can't keep
// it running.
const updateCheckTimeout = 10 * time.Second

// latestReleaseFunc returns the tag of the newest release, such as "v0.5.0".
type latestReleaseFunc func(ctx context.Context) (string, error)

// updateAvailableMsg reports a release newer than the running client.
type updateAvailableMsg struct {
	version string
}

func fetchLatestRelease(ctx context.Context) (string, error) {
	return fetchLatestReleaseFrom(ctx, http.DefaultClient, latestReleaseURL)
}

func fetchLatestReleaseFrom(ctx context.Context, client *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("build release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "mobius-hotline-client")
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("fetch latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("fetch latest release: %s", resp.Status)
	}
	var release struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&release); err != nil {
		return "", fmt.Errorf("read latest release: %w", err)
	}
	if release.TagName == "" {
		return "", fmt.Errorf("read latest release: no tag name")
	}
	return release.TagName, nil
}

// checkForUpdate asks for the newest release in the background and reports
// it if it is newer than this build. Development builds have no version to
// compare, and the check can be turned off in settings.
func (m *Model) checkForUpdate() tea.Cmd {
	if m.latestRelease == nil || m.prefs == nil || m.prefs.DisableUpdateCheck {
		return nil
	}
	current, ok := parseReleaseVersion(Version)
	if !ok {
		return nil
	}
	fetch, logger := m.latestRelease, m.logger
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		tag, err := fetch(ctx)
		if err != nil {
			if logger != nil {
				logger.Debug("Update check failed", "err", err)
			}
			return nil
		}
		latest, ok := parseReleaseVersion(tag)
		if !ok || !latest.newerThan(current) {
			return nil
		}
		return updateAvailableMsg{version: tag}
	}
}

func (m *Model) handleUpdateAvailable(msg tea.Msg) (tea.Model, tea.Cmd) {
	update := msg.(updateAvailableMsg)
	m.latestVersion = update.version
	if m.homeScreen != nil {
		m.homeScreen.latestVersion = update.version
	}
	if m.logger != nil {
		m.logger.Info("A newer release is available", "Version", update.version)
	}
	return m, nil
}

// releaseVersion is a parsed major.minor.patch version.
type releaseVersion struct {
	parts      [3]int
	prerelease bool
}

// parseReleaseVersion reads versions such as "0.4.1", "v0.5.0" or
// "v0.5.0-rc1".
func parseReleaseVersion(s string) (releaseVersion, bool) {
	var v releaseVersion
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexAny(s, "+"); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexAny(s, "-"); i >= 0 {
		s, v.prerelease = s[:i], true
	}
	fields := strings.Split(s, ".")
	if len(fields) == 0 || len(fields) > 3 {
		return v, false
	}
	for i, field := range fields {
		n, err := strconv.Atoi(field)
		if err != nil || n < 0 {
			return v, false
		}
		v.parts[i] = n
	}
	return v, true
}

// newerThan reports whether v is a later release than other. A prerelease
// comes before the release of the same number.
func (v releaseVersion) newerThan(other releaseVersion) bool {
	for i := range v.parts {
		if v.parts[i] != other.parts[i] {
			return v.parts[i] > other.parts[i]
		}
	}
	return other.prerelease && !v.prerelease
}
