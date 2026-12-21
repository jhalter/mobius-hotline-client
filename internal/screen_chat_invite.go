package internal

import (
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/go-hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
)

// Messages sent from ChatInviteScreen to parent

// ChatInviteSelectedMsg asks to invite a user into a private chat.
type ChatInviteSelectedMsg struct {
	ChatID hotline.ChatID
	UserID hotline.ClientID
	Name   string
}

// ChatInviteCancelledMsg closes the invitation picker.
type ChatInviteCancelledMsg struct{}

// ChatInviteScreen picks a user to invite into a private chat from those on
// the server who aren't in it.
type ChatInviteScreen struct {
	list          list.Model
	chatID        hotline.ChatID
	title         string
	width, height int
}

// chatInviteItem is a user who can be invited.
type chatInviteItem struct {
	user hotline.User
}

func (i chatInviteItem) FilterValue() string { return i.user.Name }
func (i chatInviteItem) Title() string       { return i.user.Name }
func (i chatInviteItem) Description() string { return "" }

// NewChatInviteScreen creates the picker for inviting one of users into the
// private chat named label.
func NewChatInviteScreen(chatID hotline.ChatID, label string, users []hotline.User, m *Model) *ChatInviteScreen {
	items := make([]list.Item, len(users))
	for i, user := range users {
		items[i] = chatInviteItem{user: user}
	}

	width, height := m.width, m.sessionScreenHeight()
	listWidth, listHeight := subscreenListSize(width, height)
	l := list.New(items, newChatInviteDelegate(), listWidth, listHeight)
	style.StyleList(&l)
	l.SetFilteringEnabled(true)
	l.SetShowStatusBar(false)
	l.SetShowTitle(false)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()
	l.SetStatusBarItemName("user", "users")

	return &ChatInviteScreen{
		list:   l,
		chatID: chatID,
		title:  "Invite to " + label,
		width:  width,
		height: height,
	}
}

func newChatInviteDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.Styles = style.ListItemStyles
	d.ShowDescription = false
	d.SetSpacing(0)
	invite := key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "invite"))
	d.ShortHelpFunc = func() []key.Binding { return []key.Binding{invite} }
	d.FullHelpFunc = func() [][]key.Binding { return [][]key.Binding{{invite}} }
	return d
}

// Init implements tea.Model
func (s *ChatInviteScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *ChatInviteScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		// While a filter is being typed, the list owns esc and enter.
		if s.list.FilterState() != list.Filtering {
			switch msg.String() {
			case "esc":
				if s.list.FilterState() == list.FilterApplied {
					s.list.ResetFilter()
					return s, nil
				}
				return s, func() tea.Msg { return ChatInviteCancelledMsg{} }
			case "enter":
				item, ok := s.list.SelectedItem().(chatInviteItem)
				if !ok {
					return s, nil
				}
				selected := ChatInviteSelectedMsg{ChatID: s.chatID, UserID: item.user.ID, Name: item.user.Name}
				return s, func() tea.Msg { return selected }
			}
		}
	}

	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	return s, cmd
}

// View implements ScreenModel
func (s *ChatInviteScreen) View() tea.View {
	content := s.list.View()
	if len(s.list.Items()) == 0 {
		content = style.SystemMessageStyle.Render("Everyone on the server is already in this chat.")
	}
	return tea.NewView(style.RenderSubscreen(s.width, s.height, s.title, content))
}

// SetSize updates the screen dimensions
func (s *ChatInviteScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.list.SetSize(subscreenListSize(width, height))
}

// restyle takes on the current theme after it changes.
func (s *ChatInviteScreen) restyle() {
	style.StyleList(&s.list)
	s.list.SetDelegate(newChatInviteDelegate())
}
