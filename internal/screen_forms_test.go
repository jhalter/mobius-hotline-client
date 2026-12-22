package internal

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/jhalter/hotline"
)

func TestAccountItemPresentation(t *testing.T) {
	plain := accountItem{login: "guest", name: "Guest User"}
	if plain.FilterValue() != "guest" || plain.Title() != "guest" {
		t.Fatalf("account labels = %q, %q", plain.FilterValue(), plain.Title())
	}
	if got := plain.Description(); got != "Guest User" {
		t.Fatalf("Description() = %q, want Guest User", got)
	}

	protected := accountItem{login: "admin", name: "Administrator", hasPass: true}
	if got := protected.Description(); got != "Administrator [password set]" {
		t.Fatalf("password-protected Description() = %q", got)
	}
}

func TestAccountEditScreenConstructorsAndPermissions(t *testing.T) {
	m := newTestModel(t)

	t.Run("new account", func(t *testing.T) {
		screen, cmd := NewAccountEditScreen(nil, hotline.AccessBitmap{}, m)
		if screen == nil || screen.form == nil || cmd == nil {
			t.Fatal("new account screen was not fully initialized")
		}
		if !screen.isNewAccount || screen.originalLogin != "" {
			t.Fatalf("new-account state = new %v, original login %q", screen.isNewAccount, screen.originalLogin)
		}
		if !screen.keys.Enter.Enabled() || screen.keys.Delete.Enabled() {
			t.Fatalf("new-account keys = enter %v, delete %v", screen.keys.Enter.Enabled(), screen.keys.Delete.Enabled())
		}
		if got := ansi.Strip(screen.View().Content); !strings.Contains(got, "New Account") {
			t.Fatalf("new account view omitted title: %q", got)
		}
	})

	t.Run("editable existing account", func(t *testing.T) {
		accountAccess := hotline.AccessBitmap{}
		accountAccess.Set(hotline.AccessDownloadFile)
		accountAccess.Set(hotline.AccessReadChat)
		userAccess := hotline.AccessBitmap{}
		userAccess.Set(hotline.AccessModifyUser)
		userAccess.Set(hotline.AccessDeleteUser)
		account := accountItem{login: "alice", name: "Alice", access: accountAccess}

		screen, _ := NewAccountEditScreen(&account, userAccess, m)
		if screen.isNewAccount || screen.originalLogin != "alice" || screen.editedLogin != "alice" || screen.editedName != "Alice" {
			t.Fatalf("existing account state = %#v", screen)
		}
		if !screen.keys.Enter.Enabled() || !screen.keys.Delete.Enabled() {
			t.Fatalf("editable account keys = enter %v, delete %v", screen.keys.Enter.Enabled(), screen.keys.Delete.Enabled())
		}
		selected := screen.selectedAccessBits()
		for _, want := range []hotline.Access{hotline.AccessDownloadFile, hotline.AccessReadChat} {
			if !selected.IsSet(want) {
				t.Fatalf("selected permissions %v omitted %d", screen.selectedPerms, want)
			}
		}
		if got := ansi.Strip(screen.View().Content); !strings.Contains(got, "Edit Account: alice") {
			t.Fatalf("edit account view omitted title: %q", got)
		}
	})

	t.Run("read only existing account", func(t *testing.T) {
		account := accountItem{login: "readonly", name: "Read Only"}
		screen, _ := NewAccountEditScreen(&account, hotline.AccessBitmap{}, m)
		if screen.keys.Enter.Enabled() || screen.keys.Delete.Enabled() {
			t.Fatalf("read-only keys = enter %v, delete %v", screen.keys.Enter.Enabled(), screen.keys.Delete.Enabled())
		}
		_, cmd := screen.handleKeys(specialKey(tea.KeyEnter))
		if cmd != nil {
			t.Fatal("read-only account allowed save")
		}
		_, cmd = screen.handleKeys(ctrlKey('d'))
		if cmd != nil {
			t.Fatal("read-only account allowed delete")
		}
	})
}

func TestAccountEditScreenActionsAndUpdates(t *testing.T) {
	m := newTestModel(t)
	userAccess := hotline.AccessBitmap{}
	userAccess.Set(hotline.AccessModifyUser)
	userAccess.Set(hotline.AccessDeleteUser)
	account := accountItem{login: "old-login", name: "Old Name"}
	screen, _ := NewAccountEditScreen(&account, userAccess, m)
	screen.editedLogin = "new-login"
	screen.editedName = "New Name"
	screen.editedPassword = "secret"
	screen.selectedPerms[0] = []hotline.Access{hotline.AccessReadChat, hotline.AccessDownloadFile}

	_, cmd := screen.handleKeys(specialKey(tea.KeyEnter))
	saved := runCommandAs[AccountsSaveMsg](t, cmd)
	// The form owns the focused login input's current value and commits it on
	// Enter; the other bound values can be set directly for this reducer test.
	if saved.Login != "old-login" || saved.Name != "New Name" || saved.Password != "secret" {
		t.Fatalf("save message = %#v", saved)
	}
	if !saved.PasswordChanged || saved.IsNew {
		t.Fatalf("save flags = password changed %v, new %v", saved.PasswordChanged, saved.IsNew)
	}
	if !saved.AccessBits.IsSet(hotline.AccessReadChat) || !saved.AccessBits.IsSet(hotline.AccessDownloadFile) {
		t.Fatalf("save access bits = %v", saved.AccessBits)
	}

	screen.editedPassword = ""
	_, cmd = screen.handleKeys(specialKey(tea.KeyEnter))
	saved = runCommandAs[AccountsSaveMsg](t, cmd)
	if saved.PasswordChanged {
		t.Fatal("empty password was marked changed for existing account")
	}

	_, cmd = screen.handleKeys(ctrlKey('d'))
	deleted := runCommandAs[AccountsDeleteMsg](t, cmd)
	if deleted.Login != "old-login" {
		t.Fatalf("delete login = %q", deleted.Login)
	}

	_, cmd = screen.handleKeys(specialKey(tea.KeyEscape))
	_ = runCommandAs[AccountEditCancelledMsg](t, cmd)

	updated, _ := screen.Update(tea.WindowSizeMsg{Width: 77, Height: 29})
	if updated != screen || screen.width != 77 || screen.height != 29 {
		t.Fatalf("window update = screen %T, size %dx%d", updated, screen.width, screen.height)
	}
	screen.SetSize(66, 22)
	if screen.width != 66 || screen.height != 22 {
		t.Fatalf("SetSize = %dx%d", screen.width, screen.height)
	}
	if screen.Init() == nil {
		t.Fatal("Init returned nil form command")
	}
	_, _ = screen.Update(keyPress("x"))
	_, cancelCmd := screen.Update(specialKey(tea.KeyEscape))
	_ = runCommandAs[AccountEditCancelledMsg](t, cancelCmd)
}

func TestAccountScreenHelpAndFormBuilders(t *testing.T) {
	editKeys := accountEditScreenKeyMap{}
	if len(editKeys.ShortHelp()) != 3 || len(editKeys.FullHelp()) != 1 || len(editKeys.FullHelp()[0]) != 3 {
		t.Fatalf("account edit help shape = %d short, %#v full", len(editKeys.ShortHelp()), editKeys.FullHelp())
	}
	listKeys := accountsScreenKeyMap{}
	if len(listKeys.ShortHelp()) != 4 || len(listKeys.FullHelp()) != 2 || len(listKeys.FullHelp()[1]) != 4 {
		t.Fatalf("accounts help shape = %d short, %#v full", len(listKeys.ShortHelp()), listKeys.FullHelp())
	}

	login, name, password := "login", "name", "password"
	selected := make([][]hotline.Access, len(accessBitsByCategory))
	access := hotline.AccessBitmap{}
	access.Set(hotline.AccessUploadFile)
	form := buildAccountForm(&login, &name, &password, selected, access)
	if form == nil || form.Init() == nil || form.View() == "" {
		t.Fatal("account form was not fully initialized")
	}
}

func TestAccountsScreenSortingRefreshAndActions(t *testing.T) {
	m := newTestModel(t)
	access := hotline.AccessBitmap{}
	access.Set(hotline.AccessCreateUser)
	accounts := []accountItem{
		{login: "z-login", name: "zeta"},
		{login: "a-login", name: "Alpha", hasPass: true},
	}
	screen := NewAccountsScreen(accounts, access, m)
	if screen.Init() != nil {
		t.Fatal("accounts screen Init unexpectedly returned a command")
	}
	if !screen.keys.New.Enabled() {
		t.Fatal("new-account key disabled despite create permission")
	}
	if screen.allAccounts[0].login != "a-login" || screen.list.Items()[0].(accountItem).login != "a-login" {
		t.Fatalf("initial accounts were not sorted: %#v", screen.allAccounts)
	}
	if got := ansi.Strip(screen.View().Content); !strings.Contains(got, "Accounts") || !strings.Contains(got, "a-login") {
		t.Fatalf("accounts view omitted content: %q", got)
	}

	_, cmd := screen.handleKeys(keyPress("n"))
	_ = runCommandAs[AccountNewRequestMsg](t, cmd)
	_, cmd = screen.handleKeys(specialKey(tea.KeyEnter))
	request := runCommandAs[AccountEditRequestMsg](t, cmd)
	if request.Account.login != "a-login" {
		t.Fatalf("selected account = %#v", request.Account)
	}
	_, cmd = screen.handleKeys(specialKey(tea.KeyEscape))
	_ = runCommandAs[AccountsCancelledMsg](t, cmd)

	replacement := []accountItem{
		{login: "b", name: "Beta"},
		{login: "a", name: "alpha"},
	}
	screen.UpdateAccounts(replacement)
	if screen.allAccounts[0].login != "a" || screen.list.Items()[0].(accountItem).login != "a" {
		t.Fatalf("updated accounts were not sorted: %#v", screen.allAccounts)
	}
	screen.SetSize(75, 31)
	if screen.width != 75 || screen.height != 31 {
		t.Fatalf("SetSize = %dx%d", screen.width, screen.height)
	}
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 81, Height: 35})
	if screen.width != 81 || screen.height != 35 {
		t.Fatalf("window update = %dx%d", screen.width, screen.height)
	}
}

func TestAccountsScreenPermissionAndCancellationBehavior(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionNewsActionHandlers()
	screen := NewAccountsScreen(nil, hotline.AccessBitmap{}, m)
	if screen.keys.New.Enabled() {
		t.Fatal("new-account key enabled without create permission")
	}
	_, cmd := screen.handleKeys(keyPress("n"))
	if cmd != nil {
		t.Fatal("new-account command emitted without permission")
	}
	_, cmd = screen.handleKeys(specialKey(tea.KeyEnter))
	if cmd != nil {
		t.Fatal("edit command emitted without an account")
	}

	activateTestSessionScreen(m, "accounts-cancel", ScreenAccounts)
	before := len(m.screenHistory)
	_, cmd = m.Update(AccountsCancelledMsg{})
	if cmd != nil || len(m.screenHistory) != before-1 {
		t.Fatalf("cancel update = cmd %v, history %v", cmd != nil, m.screenHistory)
	}
	_, _ = screen.Update(keyPress("down"))
	_ = newAccountDelegate()
}

func TestAccountCommandsSerializeTransactions(t *testing.T) {
	tests := []struct {
		name             string
		message          AccountsSaveMsg
		wantPasswordData []byte
		wantPassword     bool
	}{
		{
			name: "changed password",
			message: AccountsSaveMsg{
				Login:           "alice",
				Name:            "Alice",
				Password:        "secret",
				PasswordChanged: true,
			},
			wantPasswordData: []byte("secret"),
			wantPassword:     true,
		},
		{
			name: "preserve password",
			message: AccountsSaveMsg{
				Login:           "bob",
				Name:            "Bob",
				PasswordChanged: false,
			},
			wantPasswordData: []byte{0},
			wantPassword:     true,
		},
		{
			name: "remove password",
			message: AccountsSaveMsg{
				Login:           "carol",
				Name:            "Carol",
				PasswordChanged: true,
			},
			wantPassword: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel(t)
			session := newTestSession("account-save")
			conn := attachRecordingClient(m, session)

			_ = runOutboxAs[accountSaveSuccessMsg](t, m, session, m.submitAccountChanges(session, tc.message))
			transactions := conn.transactions(t)
			if len(transactions) != 1 || transactions[0].Type != hotline.TranUpdateUser {
				t.Fatalf("transactions = %#v", transactions)
			}
			data := transactions[0].Field(hotline.FieldData).Data
			if !bytes.Contains(data, hotline.Obfuscate([]byte(tc.message.Login))) || !bytes.Contains(data, []byte(tc.message.Name)) {
				t.Fatalf("account payload omitted login or name: %x", data)
			}
			containsPassword := bytes.Contains(data, tc.wantPasswordData)
			if tc.wantPassword && !containsPassword {
				t.Fatalf("account payload omitted password marker %x: %x", tc.wantPasswordData, data)
			}
			if !tc.wantPassword && bytes.Contains(data, []byte("secret")) {
				t.Fatalf("password unexpectedly serialized: %x", data)
			}
		})
	}

	m := newTestModel(t)
	session := newTestSession("account-delete")
	conn := attachRecordingClient(m, session)
	_ = runOutboxAs[accountDeleteSuccessMsg](t, m, session, m.deleteAccount(session, "obsolete"))
	transactions := conn.transactions(t)
	if len(transactions) != 1 || transactions[0].Type != hotline.TranDeleteUser {
		t.Fatalf("delete transactions = %#v", transactions)
	}
	if got := string(hotline.Obfuscate(transactions[0].Field(hotline.FieldUserLogin).Data)); got != "obsolete" {
		t.Fatalf("delete login = %q", got)
	}
}

func TestJoinServerConstructorsAndViews(t *testing.T) {
	m := newTestModel(t)
	bm := Bookmark{Name: "Saved", Addr: "saved.example:5500", Login: "alice", Password: "pw", TLS: true}
	tests := []struct {
		name      string
		newScreen func() (*JoinServerScreen, tea.Cmd)
		mode      JoinServerMode
		back      Screen
		title     string
		index     int
	}{
		{"default", func() (*JoinServerScreen, tea.Cmd) { return NewJoinServerScreen(m) }, JoinServerModeConnect, ScreenHome, "Connect to Server", -1},
		{"connect", func() (*JoinServerScreen, tea.Cmd) {
			return NewJoinServerScreenForConnect("Display", "host:5500", "guest", "pw", true, ScreenTracker, m)
		}, JoinServerModeConnect, ScreenTracker, "Connect to Server", -1},
		{"edit", func() (*JoinServerScreen, tea.Cmd) { return NewJoinServerScreenForEdit(bm, 3, m) }, JoinServerModeEditBookmark, ScreenBookmarks, "Edit Bookmark", 3},
		{"create", func() (*JoinServerScreen, tea.Cmd) { return NewJoinServerScreenForCreate(m) }, JoinServerModeCreateBookmark, ScreenBookmarks, "New Bookmark", -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			screen, cmd := tc.newScreen()
			if screen == nil || screen.form == nil || cmd == nil {
				t.Fatal("join screen was not fully initialized")
			}
			if screen.mode != tc.mode || screen.backPage != tc.back || screen.editingBookmarkIndex != tc.index {
				t.Fatalf("join state = mode %d, back %d, index %d", screen.mode, screen.backPage, screen.editingBookmarkIndex)
			}
			if !strings.Contains(ansi.Strip(screen.View().Content), tc.title) {
				t.Fatalf("view omitted title %q", tc.title)
			}
			if screen.Init() == nil {
				t.Fatal("Init returned nil form command")
			}
		})
	}
}

func TestJoinServerSubmitMessages(t *testing.T) {
	m := newTestModel(t)

	connect, _ := NewJoinServerScreenForConnect("Display", "host:5500", "", "pw", true, ScreenHome, m)
	connect.saveBookmark = true
	connectMsg := runCommandAs[JoinServerConnectMsg](t, connect.handleSubmit())
	if connectMsg.Name != "Display" || connectMsg.Addr != "host:5500" || connectMsg.Login != hotline.GuestAccount || connectMsg.Password != "pw" || !connectMsg.TLS || !connectMsg.Save {
		t.Fatalf("connect submission = %#v", connectMsg)
	}

	edit, _ := NewJoinServerScreenForEdit(Bookmark{Name: "Old"}, 4, m)
	edit.name, edit.server, edit.login, edit.password, edit.useTLS = "New", "new:5500", "bob", "secret", true
	saved := runCommandAs[JoinServerBookmarkSavedMsg](t, edit.handleSubmit())
	if saved.Name != "New" || saved.Addr != "new:5500" || saved.Login != "bob" || saved.Password != "secret" || !saved.TLS || saved.Index != 4 {
		t.Fatalf("bookmark save submission = %#v", saved)
	}

	create, _ := NewJoinServerScreenForCreate(m)
	create.name, create.server = "Created", "created:5500"
	created := runCommandAs[JoinServerBookmarkCreatedMsg](t, create.handleSubmit())
	if created.Name != "Created" || created.Addr != "created:5500" || created.Login != hotline.GuestAccount {
		t.Fatalf("bookmark create submission = %#v", created)
	}
}

func TestJoinServerScreenUpdatesAndHelp(t *testing.T) {
	m := newTestModel(t)
	screen, _ := NewJoinServerScreenForConnect("", "host:5500", "guest", "", false, ScreenTracker, m)
	keys := newJoinServerKeyMap()
	if len(keys.ShortHelp()) != 3 || len(keys.FullHelp()) != 1 || len(keys.FullHelp()[0]) != 3 {
		t.Fatalf("join help shape = %d short, %#v full", len(keys.ShortHelp()), keys.FullHelp())
	}
	if keys.Tab.Help().Key != "tab" || keys.Enter.Help().Key != "enter" || keys.Escape.Help().Key != "esc" {
		t.Fatalf("join key help = %#v, %#v, %#v", keys.Tab.Help(), keys.Enter.Help(), keys.Escape.Help())
	}

	_, cmd := screen.Update(specialKey(tea.KeyEscape))
	cancelled := runCommandAs[JoinServerCancelledMsg](t, cmd)
	if cancelled.BackPage != ScreenTracker {
		t.Fatalf("cancel back page = %v", cancelled.BackPage)
	}
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 73, Height: 27})
	if screen.width != 73 || screen.height != 27 {
		t.Fatalf("window update = %dx%d", screen.width, screen.height)
	}
	screen.SetSize(61, 23)
	if screen.width != 61 || screen.height != 23 {
		t.Fatalf("SetSize = %dx%d", screen.width, screen.height)
	}

	m.NavigateTo(ScreenJoinServer)
	_, cmd = m.Update(JoinServerConnectMsg{Addr: "host:5500", Login: "guest"})
	if cmd == nil || m.CurrentScreen() != ScreenLoading || m.loadingScreen == nil {
		t.Fatalf("connect update = cmd %v, screen %v, loading %v", cmd != nil, m.CurrentScreen(), m.loadingScreen != nil)
	}
}

func TestJoinServerFormUpdateSubmitsAndCancels(t *testing.T) {
	m := newTestModel(t)
	screen, _ := NewJoinServerScreenForCreate(m)
	screen.name = "Created"
	screen.server = "created:5500"
	_, cmd := screen.Update(specialKey(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("Enter did not complete the single-group join form")
	}
	created := runCommandAs[JoinServerBookmarkCreatedMsg](t, cmd)
	if created.Addr != "created:5500" {
		t.Fatalf("created bookmark address = %q", created.Addr)
	}

	_, _ = screen.Update(keyPress("x"))
	m.NavigateTo(ScreenJoinServer)
	_, cmd = m.Update(JoinServerCancelledMsg{BackPage: ScreenHome})
	if cmd != nil || m.CurrentScreen() != ScreenHome {
		t.Fatalf("cancel message = cmd %v, screen %v", cmd != nil, m.CurrentScreen())
	}
}

func TestJoinServerFormBuilders(t *testing.T) {
	for _, mode := range []JoinServerMode{JoinServerModeConnect, JoinServerModeEditBookmark, JoinServerModeCreateBookmark} {
		name, server, login, password := "name", "server", "login", "password"
		useTLS, save := true, true
		form := buildJoinServerForm(mode, &name, &server, &login, &password, &useTLS, &save)
		if form == nil || form.Init() == nil || form.View() == "" {
			t.Fatalf("mode %d form was not fully initialized", mode)
		}
	}
	keyMap := enterSubmitsKeyMap()
	if keyMap.Input.Next.Help().Key != "tab" || keyMap.Input.Submit.Help().Key != "enter" || keyMap.Confirm.Next.Help().Key != "tab" {
		t.Fatalf("custom form key map = %#v", keyMap)
	}
}

func TestSettingsScreenConstructionSubmissionAndUpdates(t *testing.T) {
	m := newTestModel(t)
	prefs := &Settings{
		Username:     "Alice",
		IconID:       777,
		Tracker:      "tracker.example:5498",
		DownloadDir:  "/tmp/downloads",
		EnableBell:   true,
		EnableSounds: true,
	}
	screen, cmd := NewSettingsScreen(prefs, m)
	if screen == nil || screen.form == nil || cmd == nil {
		t.Fatal("settings screen was not fully initialized")
	}
	if screen.username != "Alice" || screen.iconID != "777" || screen.tracker != "tracker.example:5498" || screen.downloadDir != "/tmp/downloads" || !screen.enableBell || !screen.enableSounds {
		t.Fatalf("settings fields = %#v", screen)
	}
	if got := ansi.Strip(screen.View().Content); !strings.Contains(got, "Settings") || !strings.Contains(got, "Alice") {
		t.Fatalf("settings view omitted content: %q", got)
	}
	if screen.Init() == nil {
		t.Fatal("Init returned nil form command")
	}

	screen.username = "Bob"
	screen.iconID = "123"
	screen.tracker = "new-tracker:5498"
	screen.downloadDir = "/tmp/new"
	screen.enableBell = false
	screen.enableSounds = true
	saved := runCommandAs[SettingsSavedMsg](t, screen.handleSubmit())
	if saved.Username != "Bob" || saved.IconID != 123 || saved.Tracker != "new-tracker:5498" || saved.DownloadDir != "/tmp/new" || saved.EnableBell || !saved.EnableSounds {
		t.Fatalf("settings submission = %#v", saved)
	}
	screen.iconID = "not-a-number"
	saved = runCommandAs[SettingsSavedMsg](t, screen.handleSubmit())
	if saved.IconID != 0 {
		t.Fatalf("invalid icon ID parsed as %d", saved.IconID)
	}

	_, cancelCmd := screen.Update(specialKey(tea.KeyEscape))
	_ = runCommandAs[SettingsCancelledMsg](t, cancelCmd)
	_, _ = screen.Update(tea.WindowSizeMsg{Width: 82, Height: 32})
	if screen.width != 82 || screen.height != 32 {
		t.Fatalf("window update = %dx%d", screen.width, screen.height)
	}
	screen.SetSize(64, 24)
	if screen.width != 64 || screen.height != 24 {
		t.Fatalf("SetSize = %dx%d", screen.width, screen.height)
	}

	enterScreen, _ := NewSettingsScreen(prefs, m)
	_, submitCmd := enterScreen.Update(specialKey(tea.KeyEnter))
	if submitCmd == nil {
		t.Fatal("Enter did not complete the single-group settings form")
	}
	_ = runCommandAs[SettingsSavedMsg](t, submitCmd)
	_, _ = enterScreen.Update(keyPress("x"))
}

func TestSettingsScreenHelpAndFormBuilder(t *testing.T) {
	keys := newSettingsKeyMap()
	if len(keys.ShortHelp()) != 3 || len(keys.FullHelp()) != 1 || len(keys.FullHelp()[0]) != 3 {
		t.Fatalf("settings help shape = %d short, %#v full", len(keys.ShortHelp()), keys.FullHelp())
	}
	if keys.Tab.Help().Key != "tab" || keys.Enter.Help().Key != "enter" || keys.Escape.Help().Key != "esc" {
		t.Fatalf("settings key help = %#v, %#v, %#v", keys.Tab.Help(), keys.Enter.Help(), keys.Escape.Help())
	}
	username, iconID, tracker, downloadDir := "name", "414", "tracker", "/tmp"
	bell, sounds, mouse, updates, refuseChat := true, false, true, true, false
	theme := "Hotline"
	form := buildSettingsForm(&username, newIconField(&iconID, func() bool { return false }), &tracker, &downloadDir, "", &theme, &bell, &sounds, &mouse, &updates, &refuseChat)
	if form == nil || form.Init() == nil || form.View() == "" {
		t.Fatal("settings form was not fully initialized")
	}
}

// TestAccountEditScreenKeepsPermissionsOfUnvisitedCategories guards against
// the permission MultiSelects sharing one bound slice: huh rewrites a
// MultiSelect's value with only its own selections whenever it gains or loses
// focus, which used to drop every other category's permissions on save.
func TestAccountEditScreenKeepsPermissionsOfUnvisitedCategories(t *testing.T) {
	m := newTestModel(t)
	want := []hotline.Access{hotline.AccessDownloadFile, hotline.AccessReadChat, hotline.AccessCreateUser, hotline.AccessNewsReadArt}
	accountAccess := hotline.AccessBitmap{}
	for _, bit := range want {
		accountAccess.Set(bit)
	}
	userAccess := hotline.AccessBitmap{}
	userAccess.Set(hotline.AccessModifyUser)
	account := accountItem{login: "admin", name: "Admin", access: accountAccess}
	screen, _ := NewAccountEditScreen(&account, userAccess, m)

	// Move focus from the login input through name and password and across
	// the first two permission groups, as Tab does.
	for range 5 {
		screen.Update(huh.NextField())
	}

	_, cmd := screen.handleKeys(specialKey(tea.KeyEnter))
	saved := runCommandAs[AccountsSaveMsg](t, cmd)
	for _, bit := range want {
		if !saved.AccessBits.IsSet(bit) {
			t.Errorf("saved access bits %v dropped permission %d", saved.AccessBits, bit)
		}
	}
}
