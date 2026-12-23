package internal

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

func typedFile(name string, kind hotline.FourCC) hotline.FileNameWithInfo {
	return hotline.FileNameWithInfo{Name: []byte(name), Type: kind}
}

// filesModel is a model showing the folder "Music" of a server's files.
func filesModel(t *testing.T) (*Model, *ServerSession, *recordingConn) {
	t.Helper()
	m, session := newServerUITestModel(t)
	conn := attachRecordingClient(m, session)
	play(t, m, ServerOpenFilesMsg{})
	play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{
		txID:  lastTransaction(t, conn).ID,
		files: []hotline.FileNameWithInfo{typedFile("Music", "fldr")},
	}})
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{
		txID:  lastTransaction(t, conn).ID,
		files: []hotline.FileNameWithInfo{typedFile("one.mp3", "MP3 "), typedFile("two.mp3", "MP3 ")},
	}})
	if m.visibleScreen() != ScreenFiles || !slices.Equal(session.filesScreen.GetFilePath(), []string{"Music"}) {
		t.Fatalf("screen %v at %v, want the files in Music", m.visibleScreen(), session.filesScreen.GetFilePath())
	}
	return m, session, conn
}

func TestDownloadingKeepsTheFilesOpen(t *testing.T) {
	m, session, conn := filesModel(t)
	play(t, m, specialKey(tea.KeyDown))
	play(t, m, specialKey(tea.KeyEnter))
	if got := lastTransaction(t, conn).Type; got != hotline.TranDownloadFile {
		t.Fatalf("enter sent %v, want a download", got)
	}
	if m.visibleScreen() != ScreenFiles || !strings.Contains(screenText(m), "one.mp3") {
		t.Fatalf("downloading left the files for %v", m.visibleScreen())
	}
	if !toasted(m, "two.mp3") {
		t.Fatalf("toasts = %q, want the download named", toastTexts(m))
	}
	play(t, m, ctrlKey('t'))
	if m.CurrentScreen() != ScreenTasks {
		t.Fatalf("ctrl+t opened %v, want the transfers", m.CurrentScreen())
	}
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenFiles || !slices.Equal(session.filesScreen.GetFilePath(), []string{"Music"}) {
		t.Fatalf("esc from the transfers went to %v", m.visibleScreen())
	}
}

func TestFilesRefreshAfterAnUpload(t *testing.T) {
	for _, stillThere := range []bool{true, false} {
		m, session, conn := filesModel(t)
		path := filepath.Join(t.TempDir(), "new.txt")
		if err := os.WriteFile(path, []byte("hi"), 0o600); err != nil {
			t.Fatal(err)
		}
		play(t, m, FilesUploadMsg{})
		play(t, m, FilePickerFileSelectedMsg{Path: path})
		task := m.taskManager.GetActive()[0]
		if !stillThere {
			play(t, m, specialKey(tea.KeyEscape))
		}
		lists := countOfType(t, conn, hotline.TranGetFileNameList)
		play(t, m, taskStatusMsg{taskID: task.ID, status: TaskCompleted, path: path})
		want := lists
		if stillThere {
			want++
		}
		if got := countOfType(t, conn, hotline.TranGetFileNameList); got != want {
			t.Fatalf("files open %v: %d list requests after the upload, want %d", stillThere, got, want)
		}
		if stillThere {
			play(t, m, specialKey(tea.KeyDown))
			play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{
				txID: lastTransaction(t, conn).ID,
				files: []hotline.FileNameWithInfo{
					typedFile("new.txt", "TEXT"), typedFile("one.mp3", "MP3 "), typedFile("two.mp3", "MP3 "),
				},
			}})
			if item := session.filesScreen.list.SelectedItem().(fileItem); item.name != "two.mp3" {
				t.Fatalf("the refresh moved the cursor to %s", item.name)
			}
		}
	}
}

func TestOpeningAFolderFromAFilter(t *testing.T) {
	m, session, conn := filesModel(t)
	play(t, m, specialKey(tea.KeyBackspace))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{
		txID:  lastTransaction(t, conn).ID,
		files: []hotline.FileNameWithInfo{typedFile("Music", "fldr"), typedFile("Pictures", "fldr")},
	}})
	for _, key := range []tea.Msg{keyPress("/"), keyPress("p"), keyPress("i"), specialKey(tea.KeyEnter), specialKey(tea.KeyEnter)} {
		play(t, m, key)
	}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{
		txID:  lastTransaction(t, conn).ID,
		files: []hotline.FileNameWithInfo{typedFile("cat.jpg", "JPEG")},
	}})
	if !strings.Contains(screenText(m), "cat.jpg") {
		t.Fatalf("a folder opened from a filter shows none of its files:\n%s", screenText(m))
	}
}

// slowPanels are the screens that wait for the server.
func slowPanels() map[string]struct {
	open   tea.Msg
	screen Screen
	reply  func(txID uint32) tea.Msg
	shows  string
} {
	type panel = struct {
		open   tea.Msg
		screen Screen
		reply  func(txID uint32) tea.Msg
		shows  string
	}
	return map[string]panel{
		"files": {ServerOpenFilesMsg{}, ScreenFiles, func(id uint32) tea.Msg {
			return filesMsg{txID: id, files: []hotline.FileNameWithInfo{typedFile("readme", "TEXT")}}
		}, "readme"},
		"news": {ServerOpenNewsMsg{}, ScreenNews, func(id uint32) tea.Msg {
			return newsCategoriesMsg{txID: id, categories: []newsItem{{name: "General"}}}
		}, "General"},
		"message board": {ServerOpenMessageBoardMsg{}, ScreenMessageBoard, func(id uint32) tea.Msg {
			return messageBoardMsg{txID: id, text: "first post"}
		}, "first post"},
		"accounts": {ServerOpenAccountsMsg{}, ScreenAccounts, func(id uint32) tea.Msg {
			return accountListMsg{txID: id, accounts: []accountItem{{login: "nora", name: "Nora"}}}
		}, "nora"},
	}
}

func TestSlowServers(t *testing.T) {
	for name, panel := range slowPanels() {
		open := func(t *testing.T) (*Model, *ServerSession, hotline.Transaction) {
			m, session := newServerUITestModel(t)
			conn := attachRecordingClient(m, session)
			play(t, m, panel.open)
			if m.visibleScreen() != panel.screen || !strings.Contains(screenText(m), "Loading") {
				t.Fatalf("before the answer: screen %v\n%s", m.visibleScreen(), screenText(m))
			}
			return m, session, lastTransaction(t, conn)
		}
		t.Run(name+" fills in", func(t *testing.T) {
			m, session, request := open(t)
			play(t, m, SessionMsg{SessionID: session.ID, Msg: panel.reply(request.ID)})
			if text := screenText(m); !strings.Contains(text, panel.shows) || strings.Contains(text, "Loading") {
				t.Fatalf("after the answer:\n%s", text)
			}
			play(t, m, specialKey(tea.KeyEscape))
			if m.visibleScreen() != ScreenServerUI {
				t.Fatalf("esc went to %v", m.visibleScreen())
			}
		})
		t.Run(name+" closed first", func(t *testing.T) {
			m, session, request := open(t)
			play(t, m, specialKey(tea.KeyEscape))
			play(t, m, SessionMsg{SessionID: session.ID, Msg: panel.reply(request.ID)})
			if m.visibleScreen() != ScreenServerUI {
				t.Fatalf("a late answer opened %v", m.visibleScreen())
			}
		})
		t.Run(name+" refused", func(t *testing.T) {
			for _, refusal := range []string{"You are not allowed.", "Uh, no."} {
				m, session, request := open(t)
				answer(t, m, session, request, refusal)
				if m.CurrentScreen() != ScreenModal {
					t.Fatalf("a refusal shows %v, want an error", m.CurrentScreen())
				}
				if session.CurrentScreen() != ScreenServerUI {
					t.Fatalf("a refused screen stayed open: %v", session.screenHistory)
				}
			}
		})
	}
}

func TestLateListOfAnEarlierVisit(t *testing.T) {
	m, session, conn := filesModel(t)
	play(t, m, specialKey(tea.KeyBackspace)) // asks for the top folder
	late := lastTransaction(t, conn)
	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, ServerOpenFilesMsg{})
	play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{txID: late.ID, files: []hotline.FileNameWithInfo{typedFile("stale", "TEXT")}}})
	if strings.Contains(screenText(m), "stale") {
		t.Fatal("an answer to the closed screen filled the new one")
	}
}

func TestLateArticleStaysClosed(t *testing.T) {
	m, session, conn := newsModel(t)
	play(t, m, specialKey(tea.KeyDown))
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticlesMsg{
		txID: lastTransaction(t, conn).ID, articles: []newsArticleItem{{id: 1, title: "one"}, {id: 2, title: "two"}},
	}})
	play(t, m, specialKey(tea.KeyEnter)) // newest first: article 2
	first := lastTransaction(t, conn)
	play(t, m, specialKey(tea.KeyDown))
	play(t, m, specialKey(tea.KeyEnter))
	second := lastTransaction(t, conn)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticleDataMsg{txID: first.ID}})
	if m.visibleScreen() != ScreenNews {
		t.Fatal("the article opened first covered the one opened last")
	}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticleDataMsg{txID: second.ID}})
	if m.visibleScreen() != ScreenNewsArticleView {
		t.Fatalf("the article asked for last didn't open: %v", m.visibleScreen())
	}

	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, specialKey(tea.KeyEnter))
	late := lastTransaction(t, conn)
	session.NavigateTo(ScreenServerUI)
	m.NavigateTo(ScreenServerUI)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticleDataMsg{txID: late.ID}})
	if m.visibleScreen() != ScreenServerUI {
		t.Fatalf("a late article opened %v", m.visibleScreen())
	}
}

func TestTransferResultsSayWhereAndWhy(t *testing.T) {
	dir := t.TempDir()
	finish := func(task *Task, status taskStatusMsg) *Model {
		m, _ := newServerUITestModel(t)
		m.width = 160
		task.ID, task.Status, status.taskID = "t", TaskActive, "t"
		m.taskManager.Add(task)
		play(t, m, status)
		m.tasksScreen = NewTasksScreen(m)
		m.PushScreen(ScreenTasks)
		return m
	}
	m := finish(&Task{FileName: "song.mp3"}, taskStatusMsg{status: TaskCompleted, path: filepath.Join(dir, "song.mp3")})
	if !toasted(m, filepath.Base(dir)) || !strings.Contains(screenText(m), filepath.Base(dir)) {
		t.Fatalf("a finished download doesn't say where it is: %q\n%s", toastTexts(m), screenText(m))
	}
	m = finish(&Task{FileName: "song.mp3"}, taskStatusMsg{status: TaskFailed, err: errors.New("disk is full")})
	if !toasted(m, "disk is full") {
		t.Fatalf("a failed download doesn't say why: %q", toastTexts(m))
	}
}

func TestNewsHidesWhatIsNotAllowed(t *testing.T) {
	m, session, conn := newsModel(t)
	session.userAccess = hotline.AccessBitmap{}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: userAccessMsg{access: hotline.AccessBitmap{}}})
	if text := screenText(m); strings.Contains(text, "new bundle") || strings.Contains(text, "new category") {
		t.Fatalf("news offers what isn't allowed:\n%s", text)
	}
	play(t, m, ctrlKey('b'))
	play(t, m, ctrlKey('c'))
	if m.visibleScreen() != ScreenNews {
		t.Fatalf("a key that isn't allowed opened %v", m.visibleScreen())
	}
	play(t, m, specialKey(tea.KeyDown))
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticlesMsg{
		txID: lastTransaction(t, conn).ID, articles: []newsArticleItem{{id: 1, title: "one"}},
	}})
	play(t, m, ctrlKey('p'))
	play(t, m, ctrlKey('r'))
	if m.visibleScreen() != ScreenNews || strings.Contains(screenText(m), "new article") {
		t.Fatalf("posting isn't allowed, but screen %v:\n%s", m.visibleScreen(), screenText(m))
	}
}

// openCategory opens the first category of newsModel's news.
func openCategory(t *testing.T, m *Model, session *ServerSession, conn *recordingConn) {
	t.Helper()
	session.newsScreen.list.Select(1)
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticlesMsg{txID: lastTransaction(t, conn).ID}})
	if len(session.newsScreen.GetPath()) != 1 {
		t.Fatalf("news at %v, want a category", session.newsScreen.GetPath())
	}
}

func TestEscLeavesTheNewsWhenTheLevelAboveIsNotComing(t *testing.T) {
	t.Run("unanswered", func(t *testing.T) {
		m, session, conn := newsModel(t)
		openCategory(t, m, session, conn)
		play(t, m, specialKey(tea.KeyEscape))
		if m.visibleScreen() != ScreenNews {
			t.Fatal("the first esc should ask for the level above")
		}
		play(t, m, specialKey(tea.KeyEscape))
		if m.visibleScreen() != ScreenServerUI {
			t.Fatalf("on screen %v", m.visibleScreen())
		}
	})
	t.Run("refused", func(t *testing.T) {
		m, session, conn := newsModel(t)
		openCategory(t, m, session, conn)
		play(t, m, specialKey(tea.KeyEscape))
		play(t, m, SessionMsg{SessionID: session.ID, Msg: panelRefusedMsg{txID: lastTransaction(t, conn).ID, text: "no"}})
		if m.CurrentScreen() == ScreenModal {
			settleModal(m)
			play(t, m, specialKey(tea.KeyEscape))
		}
		if m.visibleScreen() != ScreenNews {
			t.Fatalf("a refusal closed the news, on screen %v", m.visibleScreen())
		}
		play(t, m, specialKey(tea.KeyEscape))
		if m.visibleScreen() != ScreenServerUI {
			t.Fatalf("on screen %v", m.visibleScreen())
		}
	})
}

func TestAFinishedUploadDoesNotUndoOpeningAFolder(t *testing.T) {
	m, session, conn := filesModel(t) // in Music
	m.taskManager.Add(&Task{ID: "u", FileName: "n", FilePath: []string{"Music"}, Upload: true, SessionID: session.ID, Status: TaskActive})
	play(t, m, FilesNavigateMsg{Path: []string{"Music", "Sub"}})
	opened := lastTransaction(t, conn).ID
	play(t, m, taskStatusMsg{taskID: "u", status: TaskCompleted})
	refresh := lastTransaction(t, conn).ID
	if refresh == opened {
		t.Fatal("the upload didn't refresh the folder")
	}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{txID: opened}})
	play(t, m, SessionMsg{SessionID: session.ID, Msg: filesMsg{txID: refresh}})
	if got := session.filesScreen.GetFilePath(); !slices.Equal(got, []string{"Music", "Sub"}) {
		t.Fatalf("ended at %v", got)
	}
}

func TestAPostAcceptedAfterLeavingItsCategoryRefreshesNothing(t *testing.T) {
	m, session, conn := newsModel(t)
	openCategory(t, m, session, conn)
	path := session.newsScreen.GetPath()
	play(t, m, NewsPostArticleMsg{})
	play(t, m, NewsArticlePostedMsg{Path: path, Subject: "s", Body: "b"})
	post := lastOfType(t, conn, hotline.TranPostNewsArt).ID
	play(t, m, NewsArticlePostCancelledMsg{})
	play(t, m, specialKey(tea.KeyEscape))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsCategoriesMsg{txID: lastTransaction(t, conn).ID, categories: []newsItem{{name: "General"}}}})
	before := countOfType(t, conn, hotline.TranGetNewsArtNameList)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: submissionAnsweredMsg{txID: post}})
	if after := countOfType(t, conn, hotline.TranGetNewsArtNameList); after != before || len(session.newsScreen.GetPath()) != 0 {
		t.Fatalf("asked for articles %d more times, news at %v", after-before, session.newsScreen.GetPath())
	}
}

// A refresh sent before opening a category isn't a request to go back up.
func TestEscGoesUpDespiteAnUnansweredRefresh(t *testing.T) {
	m, session, conn := newsModel(t)
	runOutbox(t, m, session, m.refreshNews(session, hotline.TranGetNewsCatNameList, nil)())
	openCategory(t, m, session, conn)
	before := countOfType(t, conn, hotline.TranGetNewsCatNameList)
	play(t, m, specialKey(tea.KeyEscape))
	if m.visibleScreen() != ScreenNews || countOfType(t, conn, hotline.TranGetNewsCatNameList) != before+1 {
		t.Fatalf("esc didn't ask for the level above, on screen %v", m.visibleScreen())
	}
}

func TestNewAccessForgetsARefusal(t *testing.T) {
	_, session, _ := newsModel(t)
	session.newsScreen.parentRefused = true
	session.newsScreen.SetUserAccess(allAccess())
	if session.newsScreen.parentRefused {
		t.Fatal("the refusal outlived the access it was for")
	}
}

// openArticle opens a category and asks for its article. It returns the
// request's ID.
func openArticle(t *testing.T, m *Model, session *ServerSession, conn *recordingConn) uint32 {
	t.Helper()
	session.newsScreen.list.Select(1)
	play(t, m, specialKey(tea.KeyEnter))
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticlesMsg{
		txID: lastTransaction(t, conn).ID, articles: []newsArticleItem{{id: 7, title: "Hello"}},
	}})
	return askForArticle(t, m, session, conn)
}

func askForArticle(t *testing.T, m *Model, session *ServerSession, conn *recordingConn) uint32 {
	t.Helper()
	at := slices.IndexFunc(session.newsScreen.list.Items(), func(item list.Item) bool {
		_, ok := item.(newsArticleItem)
		return ok
	})
	session.newsScreen.list.Select(at)
	play(t, m, specialKey(tea.KeyEnter))
	return lastOfType(t, conn, hotline.TranGetNewsArtData).ID
}

func TestALateArticleDoesNotOpenElsewhere(t *testing.T) {
	t.Run("going up", func(t *testing.T) {
		m, session, conn := newsModel(t)
		article := openArticle(t, m, session, conn)
		play(t, m, specialKey(tea.KeyEscape))
		if lastTransaction(t, conn).Type != hotline.TranGetNewsCatNameList {
			t.Fatal("esc didn't ask for the level above")
		}
		play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticleDataMsg{txID: article}})
		if m.visibleScreen() != ScreenNews {
			t.Fatalf("on screen %v", m.visibleScreen())
		}
	})
	t.Run("news opened again", func(t *testing.T) {
		m, session, conn := newsModel(t)
		article := openArticle(t, m, session, conn)
		play(t, m, specialKey(tea.KeyEscape))
		play(t, m, specialKey(tea.KeyEscape))
		play(t, m, ctrlKey('n'))
		if m.visibleScreen() != ScreenNews || session.newsScreen.isFilled() {
			t.Fatal("the news isn't open afresh")
		}
		play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticleDataMsg{txID: article}})
		if m.visibleScreen() != ScreenNews || !session.newsScreen.loading {
			t.Fatalf("on screen %v, loading %v", m.visibleScreen(), session.newsScreen.loading)
		}
	})
}

func TestARefreshDoesNotStopAnArticleOpening(t *testing.T) {
	m, session, conn := newsModel(t)
	openArticle(t, m, session, conn)
	runOutbox(t, m, session, m.refreshNews(session, hotline.TranGetNewsArtNameList, session.newsScreen.GetPath())())
	refresh := lastOfType(t, conn, hotline.TranGetNewsArtNameList).ID
	article := askForArticle(t, m, session, conn)
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticlesMsg{txID: refresh, articles: []newsArticleItem{{id: 7, title: "Hello"}}}})
	if !session.newsScreen.loading {
		t.Fatal("nothing says the article is still coming")
	}
	play(t, m, SessionMsg{SessionID: session.ID, Msg: newsArticleDataMsg{txID: article}})
	if m.visibleScreen() != ScreenNewsArticleView {
		t.Fatalf("on screen %v, want the article", m.visibleScreen())
	}
}
