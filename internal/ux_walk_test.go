package internal

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/hotline"
)

// The screens, dialogs and tabs can be open in many combinations, and most of
// the bugs in them have been in combinations nobody thought to try. This test
// takes random walks through them, of keys and of what servers do, and after
// every step checks what must always hold. The clock is synctest's, so timers
// cost nothing. UX_WALKS sets how many walks to take, for a longer search.

const walkTracker = "tracker.example:5498"

// walkDial is a connection the model is waiting for.
type walkDial struct {
	addr      string
	attemptID uint64
	result    chan net.Conn // nil refuses
	done      bool
}

type walker struct {
	t     *testing.T
	m     *Model
	rng   *rand.Rand
	later chan tea.Msg // from commands that took their time
	steps []string

	mu    sync.Mutex
	dials []*walkDial
	conns []net.Conn
}

func newWalker(t *testing.T, seed uint64) *walker {
	m := newTestModel(t)
	m.width, m.height = 100, 30
	m.preferencesWriter = func(string, Settings) error { return nil }
	m.prefs.Trackers = []string{walkTracker}
	m.prefs.AutoReconnect = seed%2 == 0
	m.prefs.Bookmarks = []Bookmark{{Name: "Spot", Addr: "spot.example:5500"}, {Name: "Rex", Addr: "rex.example:5500"}}
	m.prefs.LastServers = []Bookmark{{Name: "Old", Addr: "old.example:5500"}}
	w := &walker{t: t, m: m, rng: rand.New(rand.NewPCG(seed, 1)), later: make(chan tea.Msg, 10000)}
	m.networkDial = w.dial
	m.messageSink = func(msg tea.Msg) { w.later <- msg }
	for i := range w.rng.IntN(3) {
		session := newTestSession(fmt.Sprintf("start-%d", i))
		session.DisplayName, session.Address = fmt.Sprintf("Start %d", i), fmt.Sprintf("start%d.example:5500", i)
		session.serverVersion = 190
		session.userAccess = allAccess()
		session.serverScreen = NewServerScreen(m)
		session.userList = []hotline.User{{ID: 4, Name: "alice"}, {ID: 5, Name: "bob"}}
		session.hlClient = loggedInClient(m, w.conn())
		m.sessions = append(m.sessions, session)
	}
	if len(m.sessions) > 0 {
		m.activeSessionIndex = 0
		m.NavigateTo(ScreenServerUI)
	}
	w.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	return w
}

func (w *walker) conn() net.Conn {
	conn := newQuietConn()
	w.conns = append(w.conns, conn)
	return conn
}

func (w *walker) dial(ctx context.Context, _, addr string) (net.Conn, error) {
	d := &walkDial{addr: addr, attemptID: w.m.lastConnectAttemptID, result: make(chan net.Conn, 1)}
	w.mu.Lock()
	w.dials = append(w.dials, d)
	w.mu.Unlock()
	defer func() {
		w.mu.Lock()
		d.done = true
		w.mu.Unlock()
	}()
	select {
	case conn := <-d.result:
		if conn == nil {
			return nil, errors.New("refused")
		}
		return newLoginConn(conn), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// waiting returns the dials still waiting, to the tracker or to servers.
func (w *walker) waiting(tracker bool) []*walkDial {
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []*walkDial
	for _, d := range w.dials {
		if !d.done && (d.addr == walkTracker) == tracker {
			out = append(out, d)
		}
	}
	return out
}

// send gives the model a message and carries out the commands that follow.
// Those that wait for the clock or a server report in later.
func (w *walker) send(msg tea.Msg) {
	cmd, given := msg.(walkCmd)
	if !given {
		_, next := w.m.Update(msg)
		cmd = walkCmd(next)
	}
	pending := []tea.Cmd{tea.Cmd(cmd)}
	for len(pending) > 0 {
		next := pending[0]
		pending = pending[1:]
		if next == nil {
			continue
		}
		result := make(chan tea.Msg, 1)
		go func() { result <- next() }()
		synctest.Wait()
		select {
		case msg := <-result:
			switch msg := msg.(type) {
			case nil, tea.QuitMsg:
			case tea.BatchMsg:
				pending = append(pending, msg...)
			default:
				_, cmd := w.m.Update(msg)
				pending = append(pending, cmd)
			}
		default:
			go func() { w.later <- <-result }()
		}
	}
}

// catchUp delivers what the slower commands have reported so far.
func (w *walker) catchUp() {
	synctest.Wait()
	for range len(w.later) {
		if msg := <-w.later; msg != nil {
			w.send(msg)
		}
	}
}

func (w *walker) pass(d time.Duration) {
	time.Sleep(d)
	w.catchUp()
}

// walkCmd has send carry out a command as if a message had led to it.
type walkCmd tea.Cmd

func pick[T any](w *walker, from []T) (item T, ok bool) {
	if len(from) == 0 {
		return item, false
	}
	return from[w.rng.IntN(len(from))], true
}

// toSession sends a message as if from a random session's server.
func (w *walker) toSession(msg tea.Msg) {
	online := slices.DeleteFunc(slices.Clone(w.m.sessions), func(s *ServerSession) bool { return s.offline })
	if session, ok := pick(w, online); ok {
		w.steps[len(w.steps)-1] += " " + session.ID
		w.send(SessionMsg{SessionID: session.ID, Msg: msg})
	}
}

var walkKeys = map[string]tea.KeyPressMsg{
	"ctrl+l": ctrlKey('l'), "ctrl+k": ctrlKey('k'), "ctrl+r": ctrlKey('r'), "ctrl+n": ctrlKey('n'),
	"ctrl+f": ctrlKey('f'), "ctrl+b": ctrlKey('b'), "ctrl+t": ctrlKey('t'),
	"ctrl+o": ctrlKey('o'), "ctrl+x": ctrlKey('x'), "ctrl+p": ctrlKey('p'),
	"f1": specialKey(tea.KeyF1), "f2": specialKey(tea.KeyF2), "f3": specialKey(tea.KeyF3),
	"esc": specialKey(tea.KeyEscape), "enter": specialKey(tea.KeyEnter), "left": specialKey(tea.KeyLeft),
	"tab": specialKey(tea.KeyTab), "down": specialKey(tea.KeyDown),
	"j": keyPress("j"), "b": keyPress("b"), "t": keyPress("t"), "s": keyPress("s"), "o": keyPress("o"),
	"e": keyPress("e"), "n": keyPress("n"), "r": keyPress("r"), "x": keyPress("x"), "z": keyPress("z"),
}

// step does one thing at random.
func (w *walker) step() {
	keys := make([]string, 0, len(walkKeys))
	for name := range walkKeys {
		keys = append(keys, name)
	}
	slices.Sort(keys)
	events := map[string]func(){
		"error":         func() { w.send(errorMsg{text: "something broke"}) },
		"session error": func() { w.toSession(errorMsg{text: "the server refused"}) },
		"message":       func() { w.toSession(serverMsgMsg{from: "alice", userID: 4, text: "hello", time: "now"}) },
		"invitation": func() {
			w.toSession(chatInviteMsg{chatID: hotline.ChatID(w.rng.IntN(5) + 1), fromName: "bob", fromID: 5})
		},
		"agreement": func() { w.toSession(agreementMsg{text: strings.Repeat("Rules. ", w.rng.IntN(300)+1)}) },
		"drop": func() {
			if session, ok := pick(w, w.m.sessions); ok {
				w.steps[len(w.steps)-1] += " " + session.ID
				w.send(disconnectSessionMsg{sessionID: session.ID})
			}
		},
		"agreed": func() {
			for _, session := range w.m.sessions {
				if session.agreementSubmitting {
					w.send(SessionMsg{SessionID: session.ID, Msg: agreedMsg{}})
					return
				}
			}
		},
		"connect": func() {
			if d, ok := pick(w, w.waiting(false)); ok {
				d.result <- w.conn()
				w.catchUp()
			}
		},
		"refuse": func() {
			if d, ok := pick(w, append(w.waiting(false), w.waiting(true)...)); ok {
				d.result <- nil
				w.catchUp()
			}
		},
		"tracker": func() {
			if d, ok := pick(w, w.waiting(true)); ok {
				server := hotline.ServerRecord{Name: "Tracked", IP: netip.AddrFrom4([4]byte{10, 0, 0, 1}), Port: 5500}
				w.send(trackerFetchResultMsg{attemptID: d.attemptID, msg: trackerListMsg{servers: []hotline.ServerRecord{server}}})
			}
		},
		"rejoin": func() {
			if len(w.waiting(false)) == 0 {
				_, cmd := w.m.handleHomeRejoinAction(nil)
				w.send(walkCmd(cmd))
			}
		},
		"fetch tracker": func() {
			if w.m.answerFirst() == "" && !w.m.writing() {
				w.send(walkCmd(w.m.handleHomeTrackerMsg()))
			}
		},
		"answer": func() {
			if dialog := w.m.modalScreen; w.m.CurrentScreen() == ScreenModal && len(dialog.buttons) > 0 {
				button, _ := pick(w, dialog.buttons)
				w.steps[len(w.steps)-1] += " " + button
				w.send(modalButtonMessage(w.m, dialog.modalType, button, dialog.sessionID))
			}
		},
		"compose": func() {
			if w.m.visibleScreen() == ScreenServerUI {
				w.send(ServerComposeMessageMsg{TargetUserID: 4})
			}
		},
		"resize": func() {
			size, _ := pick(w, fitSizes)
			w.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		},
		"wait": func() { w.pass(time.Duration(w.rng.IntN(3000)) * time.Millisecond) },
	}
	names := make([]string, 0, len(events))
	for name := range events {
		names = append(names, name)
	}
	slices.Sort(names)

	if w.rng.IntN(2) == 0 {
		name, _ := pick(w, keys)
		w.do(name, func() { w.send(walkKeys[name]) })
		return
	}
	name, _ := pick(w, names)
	w.do(name, events[name])
}

// do takes a step, then checks what must hold.
func (w *walker) do(name string, act func()) {
	w.steps = append(w.steps, name)
	before := w.written()
	top := w.m.visibleScreen()
	waited := slices.Contains(w.m.screenHistory, ScreenLoading)
	act()
	w.catchUp()

	after := w.written()
	for where, text := range before {
		if holds(after[where], text) {
			continue
		}
		session, _, _ := strings.Cut(where, "/")
		switch {
		case (name == "esc" || name == "enter") && isWritingScreen(top): // closed or sent
		case where == "join" && name == "connect" && waited: // the user chose to connect elsewhere
		case where != "join" && w.m.getSessionByID(session) == nil: // its server has gone
		default:
			w.fail("%q was lost from %s, over which was screen %v", text, where, top)
		}
	}
	w.check()
}

// holds reports whether every letter of text is still in now. Keys can move
// letters around, and more may have been typed among them.
func holds(now, text string) bool {
	for _, r := range text {
		if strings.Count(now, string(r)) < strings.Count(text, string(r)) {
			return false
		}
	}
	return true
}

// written returns the text in open forms.
func (w *walker) written() map[string]string {
	out := map[string]string{}
	if slices.Contains(w.m.screenHistory, ScreenJoinServer) && w.m.joinServerScreen.changed() {
		out["join"] = w.m.joinServerScreen.name + w.m.joinServerScreen.server
	}
	for _, session := range w.m.sessions {
		if slices.Contains(session.screenHistory, ScreenComposeMessage) {
			out[session.ID+"/message"] = session.composeMessageScreen.message
		}
	}
	return out
}

func (w *walker) fail(format string, args ...any) {
	w.t.Helper()
	steps := w.steps[max(0, len(w.steps)-25):]
	w.t.Fatalf("%s\nroot %v, active %d of %d\nafter: %s", fmt.Sprintf(format, args...),
		w.m.screenHistory, w.m.activeSessionIndex, len(w.m.sessions), strings.Join(steps, ", "))
}

func (w *walker) check() {
	w.t.Helper()
	m := w.m
	last := len(m.screenHistory) - 1
	if last < 0 {
		w.fail("no screen")
	}
	for i, screen := range m.screenHistory {
		switch {
		case screen == ScreenModal && i != last:
			w.fail("something is over a dialog")
		case screen == ScreenLoading && i != last && (i != last-1 || m.screenHistory[last] != ScreenModal):
			w.fail("something other than a dialog is over the connecting screen")
		case isServerScreen(screen) && m.activeSession() == nil:
			w.fail("a server's screen with no server")
		}
	}
	if base := m.screenHistory[0]; base != ScreenHome && !isServerScreen(base) {
		w.fail("esc can't get back from %v", base)
	}

	waited := slices.Contains(m.screenHistory, ScreenLoading)
	if waited && m.connectAttempts[m.loadingScreen.attemptID] == nil {
		w.fail("a connecting screen for nothing")
	}
	foreground := 0
	for _, attempt := range m.connectAttempts {
		if !attempt.background {
			foreground++
		}
	}
	if foreground > 1 || foreground == 1 != waited {
		w.fail("%d connections to wait for, connecting screen %v", foreground, waited)
	}

	if session := m.activeSession(); session != nil && (session.hasUnreadActivity || session.calledFor) {
		w.fail("the tab on screen is marked as unread")
	}
	if m.CurrentScreen() == ScreenModal {
		if id := m.modalScreen.sessionID; id != "" {
			session := m.getSessionByID(id)
			if session == nil {
				w.fail("the dialog %q is about a server that has gone", m.modalScreen.title)
			}
			if m.modalScreen.modalType == ModalTypeAgreement && !session.hasPendingAgreement {
				w.fail("the agreement has been answered already")
			}
		}
	} else if (len(m.deferredModals) > 0 || m.nextPendingAgreement() != nil) && !m.writing() {
		w.fail("a dialog waits with none on screen")
	}
	if problem := overflow(screenText(m), m.width, m.height); problem != "" {
		w.fail("%s", problem)
	}
}

// leave gets back to a server or the home screen, as a user would.
func (w *walker) leave() {
	for range 60 {
		w.pass(2 * modalSettleTime) // a dialog takes no keys at first
		switch top := w.m.visibleScreen(); {
		case top == ScreenServerUI, top == ScreenHome:
			return
		case w.m.isShowingAgreementModal():
			if !w.m.modalScreen.joining {
				w.do("enter", func() { w.send(walkKeys["enter"]) }) // agree
			} else {
				w.do("esc", func() { w.send(walkKeys["esc"]) })
			}
		default:
			w.do("esc", func() { w.send(walkKeys["esc"]) })
		}
	}
	w.fail("stuck on screen %v", w.m.visibleScreen())
}

// finish ends everything the walk started, so its goroutines end.
func (w *walker) finish() {
	for _, attempt := range w.m.connectAttempts {
		attempt.cancel()
	}
	for _, session := range w.m.sessions {
		session.Disconnect()
	}
	for _, conn := range w.conns {
		_ = conn.Close()
	}
	time.Sleep(time.Hour) // the clock stops with the test, so let timers run out
	synctest.Wait()
}

func TestWalksThroughScreensAndDialogs(t *testing.T) {
	walks := 120
	if n, err := strconv.Atoi(os.Getenv("UX_WALKS")); err == nil {
		walks = n
	}
	for seed := range walks {
		t.Run(strconv.Itoa(seed), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				w := newWalker(t, uint64(seed))
				defer w.finish()
				for range 40 {
					w.step()
				}
				w.leave()
			})
		})
	}
}
