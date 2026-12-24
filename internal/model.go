package internal

import (
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Screen types
type Screen int

// ScreenModel is the interface that all screens must implement
type ScreenModel interface {
	Update(tea.Msg) (ScreenModel, tea.Cmd)
	View() tea.View
	SetSize(int, int)
}

const (
	ScreenHome Screen = iota
	ScreenJoinServer
	ScreenBookmarks
	ScreenTracker
	ScreenSettings
	ScreenServerUI
	ScreenNews
	ScreenNewsArticlePost
	ScreenNewsArticleView
	ScreenNewsBundleForm
	ScreenNewsCategoryForm
	ScreenLegacyNewsPost
	ScreenMessageBoard
	ScreenFiles
	ScreenLogs
	ScreenModal
	ScreenTasks
	ScreenAccounts
	ScreenAccountEdit
	ScreenComposeMessage
	ScreenFilePicker
	ScreenLoading
	ScreenQuickMenu
	ScreenQuickview
	ScreenChatInvite
	ScreenChatSubject
	screenCount
)

// Model
type Model struct {
	program     *tea.Program
	messageSink func(tea.Msg)

	// Configuration
	cfgPath           string
	prefs             *Settings
	preferencesWriter func(string, Settings) error
	logger            *slog.Logger
	debugBuffer       *DebugBuffer
	soundPlayer       soundOutput
	bell              func() tea.Cmd
	bannerPicker      bannerPickerFunc
	networkDial       dialContextFunc

	msgHandlers        map[reflect.Type]msgHandler
	screenActionOwners map[reflect.Type]Screen

	// Screen state (for pre-connection/global screens)
	screenHistory []Screen // Stack of screens, current screen is last element

	width         int
	height        int
	welcomeBanner string // Randomly selected banner, loaded once at startup

	latestRelease latestReleaseFunc // looks up the newest release; nil skips the check
	latestVersion string            // a newer release than this one, once found

	// Multi-server support
	sessions           []*ServerSession // Active server sessions (max 10)
	activeSessionIndex int              // Index of currently active session (-1 = no session)
	agreementQueue     []string         // Session IDs in agreement arrival order
	nextAgreementToken uint64           // Monotonic identity for stale modal actions
	dialogHeld         bool             // a dialog waits for the user to finish writing
	quitWarned         bool             // ctrl+q was just pressed during a transfer
	nextModalToken     uint64           // Monotonic identity for every modal presentation
	deferredModals     []deferredGlobalModal

	// Global/pre-connection screens
	homeScreen        *HomeScreen
	joinServerScreen  *JoinServerScreen
	bookmarkScreen    *BookmarkScreen
	trackerScreen     *TrackerScreen
	settingsScreen    *SettingsScreen
	tasksScreen       *TasksScreen
	logsScreen        *LogsScreen
	filePickerScreen  *FilePickerScreen
	filePickerSession string // the ID of the session it picks an upload for
	modalScreen       *ModalScreen
	loadingScreen     *LoadingScreen
	quickMenuScreen   *QuickMenuScreen

	// File picker state
	lastPickerLocation string // Remember last location

	// Task management for file downloads and uploads (global - spans all sessions)
	taskManager *TaskManager
	downloadDir string
	// nativeResourceForks stores a download's resource fork on the file itself
	// (macOS) instead of in an AppleDouble sidecar, and uploads it from there.
	nativeResourceForks bool
	// connectAttempts are the connection attempts and tracker fetches loading
	// screens are waiting on, by ID; see startConnectAttempt.
	connectAttempts      map[uint64]*connectAttempt
	lastReconnectWait    uint64 // see ServerSession.reconnectWait
	lastConnectAttemptID uint64
	// rejoinQueue are the servers the home screen's rejoin has yet to
	// connect to; see continueRejoin.
	rejoinQueue []Bookmark
	// connectionsToClose are the clients of sessions removed during the
	// current update; Update closes them from a command.
	connectionsToClose []*hotline.Client
	// preferencesQueue holds preference changes waiting to be written, and
	// preferencesSaving the one being written, with the settings it writes;
	// see savePreferencesThen.
	preferencesQueue          []preferencesSaveRequest
	preferencesSaving         *preferencesSaveRequest
	preferencesSavingSettings Settings
	// sessionWriteTimeout overrides defaultSessionWriteTimeout when positive.
	sessionWriteTimeout time.Duration
	// defaultDownloadDir is used when the settings leave DownloadDir blank.
	defaultDownloadDir string
	taskProgress       map[string]progress.Model // task ID -> progress model

	// Application chrome
	now                time.Time // advanced by clockTickMsg
	toasts             []toast
	nextToastID        uint64
	toastsAnimating    bool                // a toast slide frame is scheduled
	focusReported      bool                // the terminal has reported focus at least once
	blurred            bool                // the terminal window is in the background
	unreadWhileBlurred int                 // chat messages received while in the background
	bannerAnimating    bool                // a home banner frame tick is scheduled
	imageCells         tea.ImageSupportMsg // how the terminal draws images
	imageCellsKnown    bool                // imageCells came from the terminal
	icons              iconPictures        // drawings of user icons
	roundedTabs        bool                // the terminal draws Powerline glyphs, so tabs get rounded ends
}

func NewModel(cfgPath string, logger *slog.Logger, db *DebugBuffer) (*Model, error) {
	return newModelWithDependencies(cfgPath, logger, db, defaultModelDependencies())
}

func newModelWithDependencies(
	cfgPath string,
	logger *slog.Logger,
	db *DebugBuffer,
	dependencies modelDependencies,
) (*Model, error) {
	if err := validateModelDependencies(dependencies); err != nil {
		return nil, err
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if db == nil {
		db = &DebugBuffer{}
	}

	prefs, err := dependencies.loadConfig(cfgPath)
	if err != nil {
		return nil, fmt.Errorf("load config %q: %w", cfgPath, err)
	}
	if prefs == nil {
		return nil, fmt.Errorf("load config %q: no settings returned", cfgPath)
	}
	// Apply the theme before any screen copies its styles.
	style.SetTheme(prefs.Theme)

	home, err := dependencies.homeDirectory()
	if err != nil {
		return nil, fmt.Errorf("determine home directory: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return nil, fmt.Errorf("determine home directory: empty path")
	}

	welcomeBanner, err := dependencies.pickBanner()
	if err != nil {
		return nil, fmt.Errorf("pick welcome banner: %w", err)
	}

	defaultDownloadDir := filepath.Join(home, "Downloads", "Hotline")
	downloadDir := resolveDownloadDir(prefs.DownloadDir, defaultDownloadDir)

	soundPlayer, soundErr := dependencies.newSound(prefs.EnableSounds)
	if soundErr != nil {
		logger.Warn("Failed to initialize sound player", "err", soundErr)
	} else if soundPlayer == nil {
		return nil, fmt.Errorf("initialize sound player: no output or error returned")
	}

	return &Model{
		msgHandlers:         make(map[reflect.Type]msgHandler),
		screenActionOwners:  make(map[reflect.Type]Screen),
		cfgPath:             cfgPath,
		prefs:               prefs,
		logger:              logger,
		debugBuffer:         db,
		soundPlayer:         soundPlayer,
		bell:                dependencies.bell,
		bannerPicker:        dependencies.pickBanner,
		latestRelease:       dependencies.latestRelease,
		welcomeBanner:       welcomeBanner,
		sessions:            make([]*ServerSession, 0, MaxSessions),
		activeSessionIndex:  -1,
		agreementQueue:      make([]string, 0, MaxSessions),
		taskManager:         NewTaskManager(),
		downloadDir:         downloadDir,
		nativeResourceForks: runtime.GOOS == "darwin",
		defaultDownloadDir:  defaultDownloadDir,
		lastPickerLocation:  home,
		taskProgress:        make(map[string]progress.Model),
		screenHistory:       []Screen{ScreenHome},
		now:                 time.Now(),
	}, nil
}

func validateModelDependencies(dependencies modelDependencies) error {
	switch {
	case dependencies.loadConfig == nil:
		return fmt.Errorf("model dependency loadConfig is required")
	case dependencies.homeDirectory == nil:
		return fmt.Errorf("model dependency homeDirectory is required")
	case dependencies.newSound == nil:
		return fmt.Errorf("model dependency newSound is required")
	case dependencies.pickBanner == nil:
		return fmt.Errorf("model dependency pickBanner is required")
	case dependencies.bell == nil:
		return fmt.Errorf("model dependency bell is required")
	case dependencies.latestRelease == nil:
		return fmt.Errorf("model dependency latestRelease is required")
	default:
		return nil
	}
}

// resolveDownloadDir returns the configured download directory, or
// defaultDir when the setting is blank.
func resolveDownloadDir(configured, defaultDir string) string {
	if strings.TrimSpace(configured) == "" {
		return defaultDir
	}
	return configured
}
