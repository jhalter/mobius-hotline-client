package internal

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"path"
	"sort"
	"strings"
)

//go:embed banners/*.txt
var bannerDir embed.FS

type bannerSource interface {
	fs.ReadDirFS
	fs.ReadFileFS
}

type bannerIndexSelector func(int) int

func selectBanner(source bannerSource, selector bannerIndexSelector) (string, error) {
	if source == nil {
		return "", errors.New("banner source is nil")
	}
	bannerFiles, err := source.ReadDir("banners")
	if err != nil {
		return "", fmt.Errorf("read banner directory: %w", err)
	}

	usableNames := make([]string, 0, len(bannerFiles))
	for _, entry := range bannerFiles {
		if entry.Type().IsRegular() && path.Ext(entry.Name()) == ".txt" {
			usableNames = append(usableNames, entry.Name())
		}
	}
	if len(usableNames) == 0 {
		return "", errors.New("no usable banner files found")
	}
	sort.Strings(usableNames)

	if selector == nil {
		return "", errors.New("banner selector is nil")
	}
	selected := selector(len(usableNames))
	if selected < 0 || selected >= len(usableNames) {
		return "", fmt.Errorf("banner selector returned index %d for %d files", selected, len(usableNames))
	}

	name := usableNames[selected]
	file, err := source.ReadFile(path.Join("banners", name))
	if err != nil {
		return "", fmt.Errorf("read banner %q: %w", name, err)
	}

	return tidyBanner(string(file)), nil
}

// tidyBanner drops trailing spaces and the blank lines above and below the
// art, so every banner sits in the home screen the same way however its
// file was saved.
func tidyBanner(art string) string {
	lines := strings.Split(strings.ReplaceAll(art, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	return strings.Join(lines, "\n")
}

func randomBanner() (string, error) {
	return selectBanner(bannerDir, rand.Intn)
}
