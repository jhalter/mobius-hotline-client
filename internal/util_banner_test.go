package internal

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/charmbracelet/x/ansi"
)

func TestSelectBannerFiltersFilesAndPreservesFormatting(t *testing.T) {
	source := fstest.MapFS{
		"banners/one.txt":      &fstest.MapFile{Data: []byte("ONE")},
		"banners/two.txt":      &fstest.MapFile{Data: []byte("TWO")},
		"banners/upper.TXT":    &fstest.MapFile{Data: []byte("ignore")},
		"banners/readme.md":    &fstest.MapFile{Data: []byte("ignore")},
		"banners/archive.txt~": &fstest.MapFile{Data: []byte("ignore")},
		"banners/folder.txt":   &fstest.MapFile{Mode: fs.ModeDir},
	}
	selectorCalls := 0
	banner, err := selectBanner(source, func(count int) int {
		selectorCalls++
		if count != 2 {
			t.Fatalf("selector count = %d, want 2 usable banners", count)
		}
		return 1
	})
	if err != nil {
		t.Fatalf("selectBanner() error = %v", err)
	}
	if selectorCalls != 1 {
		t.Fatalf("selector calls = %d, want 1", selectorCalls)
	}
	if banner != "TWO" {
		t.Fatalf("banner = %q", banner)
	}
}

func TestSelectBannerRejectsReadDirFailure(t *testing.T) {
	wantErr := errors.New("injected read-dir failure")
	source := bannerReadDirFailureFS{MapFS: fstest.MapFS{}, err: wantErr}
	if banner, err := selectBanner(source, func(int) int { return 0 }); banner != "" || !errors.Is(err, wantErr) {
		t.Fatalf("selectBanner() = (%q, %v), want read-dir failure", banner, err)
	}
}

func TestSelectBannerRejectsNilSource(t *testing.T) {
	if banner, err := selectBanner(nil, func(int) int { return 0 }); banner != "" || err == nil || !strings.Contains(err.Error(), "source") {
		t.Fatalf("selectBanner() = (%q, %v), want source error", banner, err)
	}
}

func TestSelectBannerRejectsEmptyAndUnusableDirectories(t *testing.T) {
	tests := []struct {
		name   string
		source fstest.MapFS
	}{
		{
			name: "empty",
			source: fstest.MapFS{
				"banners": &fstest.MapFile{Mode: fs.ModeDir},
			},
		},
		{
			name: "no usable files",
			source: fstest.MapFS{
				"banners/readme.md":  &fstest.MapFile{Data: []byte("not a banner")},
				"banners/folder.txt": &fstest.MapFile{Mode: fs.ModeDir},
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			selectorCalled := false
			banner, err := selectBanner(test.source, func(int) int {
				selectorCalled = true
				return 0
			})
			if banner != "" || err == nil || !strings.Contains(err.Error(), "no usable banner") {
				t.Fatalf("selectBanner() = (%q, %v), want no usable banner error", banner, err)
			}
			if selectorCalled {
				t.Fatal("selector ran without usable files")
			}
		})
	}
}

func TestSelectBannerRejectsInvalidSelectors(t *testing.T) {
	source := fstest.MapFS{
		"banners/banner.txt": &fstest.MapFile{Data: []byte("banner")},
	}
	tests := []struct {
		name     string
		selector bannerIndexSelector
	}{
		{name: "nil", selector: nil},
		{name: "negative", selector: func(int) int { return -1 }},
		{name: "past end", selector: func(count int) int { return count }},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if banner, err := selectBanner(source, test.selector); banner != "" || err == nil || !strings.Contains(err.Error(), "selector") {
				t.Fatalf("selectBanner() = (%q, %v), want selector error", banner, err)
			}
		})
	}
}

func TestSelectBannerRejectsReadFileFailure(t *testing.T) {
	wantErr := errors.New("injected read-file failure")
	source := bannerReadFileFailureFS{
		MapFS: fstest.MapFS{
			"banners/banner.txt": &fstest.MapFile{Data: []byte("unread")},
		},
		err: wantErr,
	}
	if banner, err := selectBanner(source, func(int) int { return 0 }); banner != "" || !errors.Is(err, wantErr) {
		t.Fatalf("selectBanner() = (%q, %v), want read-file failure", banner, err)
	}
}

func TestRandomBannerUsesEmbeddedAssetsWithoutPanicking(t *testing.T) {
	banner, err := randomBanner()
	if err != nil {
		t.Fatalf("randomBanner() error = %v", err)
	}
	if banner == "" || banner != tidyBanner(banner) {
		t.Fatalf("randomBanner() = %q", banner)
	}
}

func TestTidyBannerTrimsEdgesAndKeepsIndentation(t *testing.T) {
	got := tidyBanner("\r\n  \n /\\  \r\n/__\\\t\n\n   \n")
	if want := " /\\\n/__\\"; got != want {
		t.Fatalf("tidyBanner() = %q, want %q", got, want)
	}
}

func TestEmbeddedBannersAreDistinctAndTidy(t *testing.T) {
	entries, err := bannerDir.ReadDir("banners")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, entry := range entries {
		data, err := bannerDir.ReadFile("banners/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		art := tidyBanner(string(data))
		if string(data) != art+"\n" {
			t.Errorf("%s has trailing spaces or blank lines", entry.Name())
		}
		if other, ok := seen[art]; ok {
			t.Errorf("%s repeats %s", entry.Name(), other)
		}
		seen[art] = entry.Name()
	}
}

func TestHomeFitsEveryBannerInTheWindow(t *testing.T) {
	entries, err := bannerDir.ReadDir("banners")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		data, err := bannerDir.ReadFile("banners/" + entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, size := range fitSizes {
			screen := &HomeScreen{welcomeBanner: tidyBanner(string(data))}
			screen.SetSize(size[0], size[1])
			view := screen.View().Content
			if problem := overflow(view, size[0], size[1]); problem != "" {
				t.Errorf("%s at %dx%d: %s", entry.Name(), size[0], size[1], problem)
			}
			plain := ansi.Strip(view)
			if size[0] >= 100 && !strings.Contains(plain, homeWelcome) {
				t.Errorf("%s at %dx%d lost the welcome line", entry.Name(), size[0], size[1])
			}
		}
	}
}

func TestHomeFallsBackToTheCompactBanner(t *testing.T) {
	screen := &HomeScreen{welcomeBanner: strings.Repeat("█", 120)}
	screen.SetSize(80, 24)
	plain := ansi.Strip(screen.View().Content)
	if !strings.Contains(plain, strings.Split(compactBanner, "\n")[0]) || strings.Contains(plain, "█████") {
		t.Fatalf("an oversized banner did not give way to the compact one:\n%s", plain)
	}
}

func TestHomeRefreshBannerAvoidsTheCurrentBanner(t *testing.T) {
	m := newTestModel(t)
	m.welcomeBanner = "same"
	picks := []string{"same", "same", "other"}
	m.bannerPicker = func() (string, error) {
		pick := picks[0]
		picks = picks[1:]
		return pick, nil
	}
	_, _ = m.Update(HomeRefreshBannerMsg{})
	if m.welcomeBanner != "other" {
		t.Fatalf("refresh kept %q", m.welcomeBanner)
	}
}

func TestHomeRefreshBannerIsAtomic(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		m := newTestModel(t)
		m.welcomeBanner = "old model banner"
		m.homeScreen.welcomeBanner = "old screen banner"
		pickerCalls := 0
		m.bannerPicker = func() (string, error) {
			pickerCalls++
			return "new banner", nil
		}

		_, cmd := m.Update(HomeRefreshBannerMsg{})
		if cmd != nil {
			t.Fatalf("successful refresh returned command %T", cmd())
		}
		if pickerCalls != 1 || m.welcomeBanner != "new banner" || m.homeScreen.welcomeBanner != "new banner" {
			t.Fatalf("refresh state = calls %d, model %q, screen %q", pickerCalls, m.welcomeBanner, m.homeScreen.welcomeBanner)
		}
	})

	t.Run("failure preserves both banners", func(t *testing.T) {
		m := newTestModel(t)
		m.welcomeBanner = "old model banner"
		m.homeScreen.welcomeBanner = "old screen banner"
		wantErr := errors.New("injected banner failure")
		m.bannerPicker = func() (string, error) { return "partial banner", wantErr }

		_, cmd := m.Update(HomeRefreshBannerMsg{})
		if cmd == nil {
			t.Fatal("failed refresh returned no error command")
		}
		msg, ok := cmd().(errorMsg)
		if !ok || !strings.Contains(msg.text, wantErr.Error()) {
			t.Fatalf("failed refresh command = %#v", msg)
		}
		if m.welcomeBanner != "old model banner" || m.homeScreen.welcomeBanner != "old screen banner" {
			t.Fatalf("failed refresh mutated banners: model %q, screen %q", m.welcomeBanner, m.homeScreen.welcomeBanner)
		}
	})

	t.Run("missing picker preserves both banners", func(t *testing.T) {
		m := newTestModel(t)
		m.welcomeBanner = "old model banner"
		m.homeScreen.welcomeBanner = "old screen banner"
		m.bannerPicker = nil

		_, cmd := m.Update(HomeRefreshBannerMsg{})
		if cmd == nil {
			t.Fatal("refresh without a picker returned no error command")
		}
		msg, ok := cmd().(errorMsg)
		if !ok || !strings.Contains(msg.text, "banner picker") {
			t.Fatalf("missing picker command = %#v", msg)
		}
		if m.welcomeBanner != "old model banner" || m.homeScreen.welcomeBanner != "old screen banner" {
			t.Fatalf("missing picker mutated banners: model %q, screen %q", m.welcomeBanner, m.homeScreen.welcomeBanner)
		}
	})

	t.Run("success without initialized home screen", func(t *testing.T) {
		m := newTestModel(t)
		m.homeScreen = nil
		m.bannerPicker = func() (string, error) { return "new banner", nil }

		_, cmd := m.handleHomeRefreshBannerAction(HomeRefreshBannerMsg{})
		if cmd != nil || m.welcomeBanner != "new banner" || m.homeScreen != nil {
			t.Fatalf("refresh without home screen = model %q, screen %#v, cmd %v", m.welcomeBanner, m.homeScreen, cmd)
		}
	})
}

type bannerReadDirFailureFS struct {
	fstest.MapFS
	err error
}

func (f bannerReadDirFailureFS) ReadDir(string) ([]fs.DirEntry, error) {
	return nil, f.err
}

type bannerReadFileFailureFS struct {
	fstest.MapFS
	err error
}

func (f bannerReadFileFailureFS) ReadFile(string) ([]byte, error) {
	return nil, f.err
}

var _ bannerSource = bannerReadDirFailureFS{}
var _ bannerSource = bannerReadFileFailureFS{}
