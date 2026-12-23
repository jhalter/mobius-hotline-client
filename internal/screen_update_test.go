package internal

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func TestFilesScreenUpdateRoutesMessages(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	m.PushScreen(ScreenFiles)
	screen := NewFilesScreen(m)
	session.filesScreen = screen

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	if screen.width != 120 || screen.height != 50 {
		t.Fatalf("files size = %dx%d", screen.width, screen.height)
	}
	var sends []tea.Cmd
	sends = append(sends, updateCmd(m.Update(FilesGetInfoMsg{FileName: "file.txt"})))
	sends = append(sends, updateCmd(m.Update(FilesNavigateMsg{Path: []string{"Folder"}})))
	runOutbox(t, m, session, tea.Batch(sends...))
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{hotline.TranGetFileInfo, hotline.TranGetFileNameList}) {
		t.Fatalf("file transaction types = %v", got)
	}

	_, cmd := m.Update(FilesDownloadMsg{FileName: "file.txt"})
	if cmd == nil || len(m.taskManager.GetActive()) != 1 {
		t.Fatal("download message did not create task and command")
	}
	_, cmd = m.Update(FilesUploadMsg{})
	if cmd == nil || m.CurrentScreen() != ScreenFilePicker {
		t.Fatal("upload message did not open picker")
	}
	m.PopScreen()
	_, _ = m.Update(FilesCancelledMsg{})
	if m.CurrentScreen() != ScreenServerUI {
		t.Fatalf("files cancel screen = %v, want server", m.CurrentScreen())
	}
	if screen.Init() != nil {
		t.Fatal("files Init() returned a command")
	}
}

func TestNewsScreenUpdateRoutesMessages(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionNewsActionHandlers()
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	m.PushScreen(ScreenNews)
	screen := NewNewsScreen(m)
	screen.SetPath([]string{"General"})
	session.newsScreen = screen

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	var sends []tea.Cmd
	sends = append(sends, updateCmd(m.Update(NewsNavigateToCategoryMsg{Path: []string{"General"}})))
	sends = append(sends, updateCmd(m.Update(NewsNavigateToBundleMsg{Path: []string{"Top"}})))
	sends = append(sends, updateCmd(m.Update(NewsRequestArticleMsg{Path: []string{"General"}, ArticleID: 7})))
	runOutbox(t, m, session, tea.Batch(sends...))
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{
		hotline.TranGetNewsArtNameList,
		hotline.TranGetNewsCatNameList,
		hotline.TranGetNewsArtData,
	}) {
		t.Fatalf("news transaction types = %v", got)
	}

	_, cmd := m.Update(NewsPostArticleMsg{Subject: "Subject", ParentID: 7})
	if cmd == nil || session.newsArticlePostScreen == nil || m.CurrentScreen() != ScreenNewsArticlePost {
		t.Fatal("post message did not open article form")
	}
	m.NavigateTo(ScreenNews)
	_, cmd = m.Update(NewsCreateBundleMsg{})
	if cmd == nil || session.newsBundleFormScreen == nil || m.CurrentScreen() != ScreenNewsBundleForm {
		t.Fatal("bundle message did not open bundle form")
	}
	m.NavigateTo(ScreenNews)
	_, cmd = m.Update(NewsCreateCategoryMsg{})
	if cmd == nil || session.newsCategoryFormScreen == nil || m.CurrentScreen() != ScreenNewsCategoryForm {
		t.Fatal("category message did not open category form")
	}
	m.NavigateTo(ScreenNews)
	_, _ = m.Update(NewsCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("news cancel screen = %v, want home", m.CurrentScreen())
	}
	if screen.Init() != nil {
		t.Fatal("news Init() returned a command")
	}
}

func TestServerScreenUpdateRoutesMessages(t *testing.T) {
	m := newTestModel(t)
	session := newTestSession("one")
	conn := attachRecordingClient(m, session)
	session.userList = []hotline.User{{ID: 1, Name: "Alice"}}
	m.sessions = []*ServerSession{session}
	m.activeSessionIndex = 0
	m.NavigateTo(ScreenServerUI)
	screen := NewServerScreen(m)
	session.serverScreen = screen

	_, _ = screen.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	var sends []tea.Cmd
	sends = append(sends, updateCmd(m.Update(ServerSendChatMsg{Text: "hello"})))
	sends = append(sends, updateCmd(m.Update(ServerOpenNewsMsg{})))
	m.NavigateTo(ScreenServerUI)
	sends = append(sends, updateCmd(m.Update(ServerOpenMessageBoardMsg{})))
	m.NavigateTo(ScreenServerUI)
	sends = append(sends, updateCmd(m.Update(ServerOpenFilesMsg{})))
	m.NavigateTo(ScreenServerUI)
	sends = append(sends, updateCmd(m.Update(ServerOpenAccountsMsg{})))
	m.NavigateTo(ScreenServerUI)
	runOutbox(t, m, session, tea.Batch(sends...))
	if got := transactionTypes(conn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{
		hotline.TranChatSend,
		hotline.TranGetNewsCatNameList,
		hotline.TranGetMsgs,
		hotline.TranGetFileNameList,
		hotline.TranListUsers,
	}) {
		t.Fatalf("server transaction types = %v", got)
	}

	_, cmd := m.Update(ServerComposeMessageMsg{TargetUserID: 1})
	if cmd == nil || session.composeMessageScreen == nil || m.CurrentScreen() != ScreenComposeMessage {
		t.Fatal("compose message did not open compose screen")
	}
	m.NavigateTo(ScreenServerUI)
	_, _ = m.Update(ServerOpenTasksMsg{})
	if m.tasksScreen == nil || m.CurrentScreen() != ScreenTasks {
		t.Fatal("tasks message did not open task screen")
	}
	m.NavigateTo(ScreenServerUI)
	_, cmd = m.Update(ServerDisconnectRequestedMsg{})
	if cmd == nil || m.modalScreen == nil || m.CurrentScreen() != ScreenModal {
		t.Fatal("disconnect message did not open modal")
	}
	if screen.Init() != nil {
		t.Fatal("server Init() returned a command")
	}
}

func TestServerScreenScrollAndBoundaryKeys(t *testing.T) {
	m := newTestModel(t)
	screen := NewServerScreen(m)
	screen.SetUserList([]hotline.User{{Name: "Alice", Flags: 0}})
	for i := 0; i < 30; i++ {
		screen.AddChatMessage("line")
	}

	for _, key := range []tea.KeyPressMsg{
		specialKey(tea.KeyUp),
		specialKey(tea.KeyDown),
		specialKey(tea.KeyPgUp),
		specialKey(tea.KeyPgDown),
		specialKey(tea.KeyHome),
		specialKey(tea.KeyEnd),
	} {
		_, _ = screen.handleKeys(key)
	}
	_, cmd := screen.handleKeys(keyPress("enter"))
	if cmd != nil {
		t.Fatal("empty chat input sent a message")
	}
	_, _ = screen.handleKeys(keyPress("tab"))
	_, _ = screen.handleKeys(specialKey(tea.KeyUp))
	_, _ = screen.handleKeys(specialKey(tea.KeyDown))
	if screen.selectedUserIdx != 0 {
		t.Fatalf("single-user boundary index = %d", screen.selectedUserIdx)
	}
}

func TestTasksScreenUpdateCancels(t *testing.T) {
	m := newTestModel(t)
	m.screenHistory = []Screen{ScreenHome, ScreenTasks}
	_, _ = m.Update(TasksCancelledMsg{})
	if m.CurrentScreen() != ScreenHome {
		t.Fatalf("task cancel screen = %v, want home", m.CurrentScreen())
	}
}

// updateCmd returns the command from a Model.Update result.
func updateCmd(_ tea.Model, cmd tea.Cmd) tea.Cmd {
	return cmd
}
