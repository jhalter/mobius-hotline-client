package internal

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/go-hotline"
)

type sessionCoreActionCase struct {
	owner  Screen
	action tea.Msg
}

func sessionCoreActionCases() []sessionCoreActionCase {
	return []sessionCoreActionCase{
		{owner: ScreenServerUI, action: ServerDisconnectRequestedMsg{}},
		{owner: ScreenServerUI, action: ServerSendChatMsg{}},
		{owner: ScreenServerUI, action: ServerOpenNewsMsg{}},
		{owner: ScreenServerUI, action: ServerOpenMessageBoardMsg{}},
		{owner: ScreenServerUI, action: ServerOpenFilesMsg{}},
		{owner: ScreenServerUI, action: ServerOpenAccountsMsg{}},
		{owner: ScreenServerUI, action: ServerOpenTasksMsg{}},
		{owner: ScreenServerUI, action: ServerComposeMessageMsg{}},
		{owner: ScreenServerUI, action: ServerGetUserInfoMsg{}},
		{owner: ScreenFiles, action: FilesCancelledMsg{}},
		{owner: ScreenFiles, action: FilesDownloadMsg{}},
		{owner: ScreenFiles, action: FilesGetInfoMsg{}},
		{owner: ScreenFiles, action: FilesUploadMsg{}},
		{owner: ScreenFiles, action: FilesNavigateMsg{}},
		{owner: ScreenComposeMessage, action: ComposeMessageSentMsg{}},
		{owner: ScreenComposeMessage, action: ComposeMessageCancelledMsg{}},
		{owner: ScreenMessageBoard, action: MessageBoardCancelledMsg{}},
		{owner: ScreenMessageBoard, action: MessageBoardPostRequestedMsg{}},
		{owner: ScreenTasks, action: TasksCancelledMsg{}},
	}
}

func TestSessionCoreActionMessagesAreRootRegistered(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionCoreActionHandlers()

	for _, test := range sessionCoreActionCases() {
		actionType := reflect.TypeOf(test.action)
		if handler, ok := m.msgHandlers[actionType]; !ok || handler == nil {
			t.Errorf("%v is not registered with the root model", actionType)
		}
	}
}

func TestSessionCoreActionsIgnoreEveryStaleSource(t *testing.T) {
	for _, test := range sessionCoreActionCases() {
		actionType := reflect.TypeOf(test.action)
		t.Run(actionType.Name(), func(t *testing.T) {
			m := newTestModel(t)
			m.registerSessionCoreActionHandlers()
			m.NavigateTo(ScreenHome)
			beforeHistory := append([]Screen(nil), m.screenHistory...)

			_, cmd := m.Update(test.action)

			if cmd != nil {
				t.Fatalf("stale %v action returned a command", test.owner)
			}
			if !reflect.DeepEqual(m.screenHistory, beforeHistory) {
				t.Fatalf("stale %v action changed history from %v to %v", test.owner, beforeHistory, m.screenHistory)
			}
			if m.modalScreen != nil || m.tasksScreen != nil || m.filePickerScreen != nil || len(m.sessions) != 0 {
				t.Fatalf("stale %v action mutated root state", test.owner)
			}
		})
	}
}

func TestSessionCoreActionsOnlyMutateActiveSession(t *testing.T) {
	m := newTestModel(t)
	m.registerSessionCoreActionHandlers()

	inactive := newTestSession("inactive")
	active := newTestSession("active")
	inactiveConn := attachRecordingClient(m, inactive)
	activeConn := attachRecordingClient(m, active)
	inactive.filesScreen = NewFilesScreen(m)
	active.filesScreen = NewFilesScreen(m)
	inactive.filesScreen.SetFilePath([]string{"inactive"})
	active.filesScreen.SetFilePath([]string{"active"})
	targetID := hotline.ClientID(7)
	active.userList = []hotline.User{{ID: targetID, Name: "Active User"}}

	m.sessions = []*ServerSession{inactive, active}
	m.activeSessionIndex = 1
	m.NavigateTo(ScreenServerUI)

	_, cmd := m.Update(ServerSendChatMsg{Text: "active only"})
	if results := runOutbox(t, m, active, cmd); len(results) != 0 {
		t.Fatalf("sending chat produced unexpected results %#v", results)
	}
	if got := transactionTypes(inactiveConn.transactions(t)); len(got) != 0 {
		t.Fatalf("inactive session received transactions %v", got)
	}
	if got := transactionTypes(activeConn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{hotline.TranChatSend}) {
		t.Fatalf("active session transactions = %v", got)
	}

	_, cmd = m.Update(ServerComposeMessageMsg{TargetUserID: targetID})
	if cmd == nil || active.composeMessageScreen == nil {
		t.Fatal("active session did not open its compose screen")
	}
	if inactive.composeMessageScreen != nil {
		t.Fatal("inactive session received the compose screen")
	}

	m.NavigateTo(ScreenFiles)
	_, cmd = m.Update(FilesNavigateMsg{Path: []string{"active", "only"}})
	if results := runOutbox(t, m, active, cmd); len(results) != 0 {
		t.Fatalf("file navigation produced unexpected results %#v", results)
	}
	if got := inactive.filesScreen.GetFilePath(); !reflect.DeepEqual(got, []string{"inactive"}) {
		t.Fatalf("inactive file path changed to %v", got)
	}
	// The active session waits for the folder's list before moving to it.
	var pending [][]string
	for _, path := range active.pendingFileLists {
		pending = append(pending, path)
	}
	if !reflect.DeepEqual(pending, [][]string{{"active", "only"}}) || len(inactive.pendingFileLists) != 0 {
		t.Fatalf("pending file lists: active %v, inactive %v", active.pendingFileLists, inactive.pendingFileLists)
	}
	if got := transactionTypes(inactiveConn.transactions(t)); len(got) != 0 {
		t.Fatalf("inactive session received transactions %v", got)
	}
	if got := transactionTypes(activeConn.transactions(t)); !reflect.DeepEqual(got, []hotline.TranType{
		hotline.TranChatSend,
		hotline.TranGetFileNameList,
	}) {
		t.Fatalf("active session transactions = %v", got)
	}
}
