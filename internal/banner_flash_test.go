package internal

import (
	"bytes"
	"image"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi/kitty"
	"github.com/jhalter/hotline"
)

// terminalOutput collects what a program writes to its terminal.
type terminalOutput struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (o *terminalOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.buf.Write(p)
}

// takeThrough waits for the output to hold want and then go quiet, and
// returns and forgets it.
func (o *terminalOutput) takeThrough(t *testing.T, want string) string {
	t.Helper()
	size := -1
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		o.mu.Lock()
		out := o.buf.String()
		if len(out) == size && strings.Contains(out, want) {
			o.buf.Reset()
			o.mu.Unlock()
			return out
		}
		size = len(out)
		o.mu.Unlock()
	}
	t.Fatalf("the program never wrote %q", want)
	return ""
}

// startedModel reports when a program has told its model the size of the
// window and how it draws pictures. Either redraws the whole screen.
type startedModel struct {
	*Model
	sized, pictures bool
	started         chan struct{}
}

func (s *startedModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	_, cmd := s.Model.Update(msg)
	was := s.sized && s.pictures
	switch msg.(type) {
	case tea.WindowSizeMsg:
		s.sized = true
	case tea.ImageSupportMsg:
		s.pictures = true
	}
	if !was && s.sized && s.pictures {
		close(s.started)
	}
	return s, cmd
}

// Bubble Tea's renderer rewrites the whole of a row that holds a wide
// character when anything in it changes. The user list is beside the banner,
// so an emoji in a name there made iTerm2 flash the placeholder characters
// beneath the banner whenever a dialog opened. Only the renderer's output
// shows this: the cells beneath the banner are the same either way.
func TestDialogsLeaveTheBannerAloneBesideWideNames(t *testing.T) {
	for _, name := range []string{"bob", "bob 🎩", "日本", "bob ❤️"} {
		t.Run(name, func(t *testing.T) {
			m, session := newServerUITestModel(t)
			users := []hotline.User{{ID: 1, Name: "alice"}, {ID: 2, Name: name}, {ID: 3, Name: "carol"}}
			session.serverScreen.SetUserList(users)
			session.serverScreen.SetBanner(session.ID, serverBanner{frames: []image.Image{image.NewRGBA(image.Rect(0, 0, 468, 60))}})
			_, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			banner := m.imageScene().banner
			if banner.Dy() < userListTop+len(users) {
				t.Fatalf("the users are not beside the banner %v", banner)
			}

			out := &terminalOutput{}
			model := &startedModel{Model: m, started: make(chan struct{})}
			program := tea.NewProgram(model, tea.WithInput(nil), tea.WithOutput(out), tea.WithWindowSize(120, 40),
				tea.WithColorProfile(colorprofile.TrueColor), tea.WithImageProtocol(tea.ImageProtocolKitty),
				tea.WithEnvironment([]string{"TERM=xterm-256color"}))
			done := make(chan struct{})
			go func() {
				defer close(done)
				_, _ = program.Run()
			}()
			defer func() {
				program.Kill()
				<-done
			}()

			select {
			case <-model.started:
			case <-time.After(10 * time.Second):
				t.Fatal("the program did not start")
			}
			// Anything drawn while starting is written by the time this is.
			program.Send(SessionMsg{SessionID: session.ID, Msg: chatMsg{text: "ready"}})
			out.takeThrough(t, "ready")

			placeholder := string(kitty.Placeholder)
			// The icons in the user list are dimmed and undimmed, so their
			// cells do change.
			icons := len(users) * iconCols
			for _, step := range []struct {
				name string
				msg  tea.Msg
			}{
				{"opening the menu", tea.KeyPressMsg(tea.Key{Code: 'k', Mod: tea.ModCtrl})},
				{"closing the menu", QuickMenuCancelledMsg{}},
			} {
				program.Send(step.msg)
				if n := strings.Count(out.takeThrough(t, "carol"), placeholder); n > icons {
					t.Errorf("%s wrote %d picture cells, want at most the icons' %d", step.name, n, icons)
				}
			}
		})
	}
}
