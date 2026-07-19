package internal

import (
	"fmt"
	"log/slog"
	"os"
	"reflect"

	"charm.land/bubbles/v2/progress"
	tea "charm.land/bubbletea/v2"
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
	soundPlayer       *SoundPlayer
	networkDial       dialContextFunc

	msgHandlers        map[reflect.Type]msgHandler
	screenActionOwners map[reflect.Type]Screen

	// Screen state (for pre-connection/global screens)
	screenHistory []Screen // Stack of screens, current screen is last element

	width         int
	height        int
	welcomeBanner string // Randomly selected banner, loaded once at startup

	// Multi-server support
	sessions           []*ServerSession // Active server sessions (max 10)
	activeSessionIndex int              // Index of currently active session (-1 = no session)
	agreementQueue     []string         // Session IDs in agreement arrival order
	nextAgreementToken uint64           // Monotonic identity for stale modal actions

	// Global/pre-connection screens
	homeScreen       *HomeScreen
	joinServerScreen *JoinServerScreen
	bookmarkScreen   *BookmarkScreen
	trackerScreen    *TrackerScreen
	settingsScreen   *SettingsScreen
	tasksScreen      *TasksScreen
	logsScreen       *LogsScreen
	filePickerScreen *FilePickerScreen
	modalScreen      *ModalScreen
	loadingScreen    *LoadingScreen
	quickMenuScreen  *QuickMenuScreen

	// File picker state
	lastPickerLocation string // Remember last location

	// Task management for file downloads and uploads (global - spans all sessions)
	taskManager  *TaskManager
	downloadDir  string
	taskProgress map[string]progress.Model // task ID -> progress model
}

func NewModel(cfgPath string, logger *slog.Logger, db *DebugBuffer) *Model {
	prefs, err := readConfig(cfgPath)
	if err != nil {
		logger.Error(fmt.Sprintf("unable to read config file %s\n", cfgPath))
		os.Exit(1)
	}

	// Initialize download directory
	downloadDir := prefs.DownloadDir
	if downloadDir == "" {
		home, _ := os.UserHomeDir()
		downloadDir = home + "/Downloads/Hotline"
	}

	// Initialize last picker location
	startDir, _ := os.UserHomeDir()

	// Initialize sound player
	soundPlayer, err := NewSoundPlayer(prefs.EnableSounds)
	if err != nil {
		logger.Error("Failed to initialize sound player", "err", err)
	}

	return &Model{
		msgHandlers:        make(map[reflect.Type]msgHandler),
		screenActionOwners: make(map[reflect.Type]Screen),
		cfgPath:            cfgPath,
		prefs:              prefs,
		logger:             logger,
		debugBuffer:        db,
		soundPlayer:        soundPlayer,
		welcomeBanner:      randomBanner(), // Load banner once at startup
		sessions:           make([]*ServerSession, 0, MaxSessions),
		activeSessionIndex: -1, // No active session initially
		taskManager:        NewTaskManager(),
		downloadDir:        downloadDir,
		lastPickerLocation: startDir,
		taskProgress:       make(map[string]progress.Model),
		screenHistory:      []Screen{ScreenHome},
	}
}
