# Screen Architecture

Mobius uses Bubble Tea v2 (`charm.land/bubbletea/v2`) and the Elm
model-update-view pattern. Screen code lives in [`internal/`](../internal/).
Root declarations live in [`internal/model.go`](../internal/model.go), the
Bubble Tea lifecycle in
[`internal/model_runtime.go`](../internal/model_runtime.go), routing in
[`internal/model_routing.go`](../internal/model_routing.go), and per-server
state in [`internal/session.go`](../internal/session.go).

## Core screen interface

The root model routes screens through this small interface:

```go
type ScreenModel interface {
    Update(tea.Msg) (ScreenModel, tea.Cmd)
    View() tea.View
    SetSize(width, height int)
}
```

Some screens also define `Init() tea.Cmd`. Constructors that initialize a Huh
form or another component often return both the screen and its initial command.

A typical screen follows this shape:

```go
type ExampleScreen struct {
    list          list.Model
    width, height int
}

func (s *ExampleScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
    switch msg := msg.(type) {
    case tea.WindowSizeMsg:
        s.SetSize(msg.Width, msg.Height)
        return s, nil
    case tea.KeyPressMsg:
        if msg.String() == "esc" {
            return s, func() tea.Msg { return ExampleCancelledMsg{} }
        }
    }

    var cmd tea.Cmd
    s.list, cmd = s.list.Update(msg)
    return s, cmd
}

func (s *ExampleScreen) View() tea.View {
    return tea.NewView(s.list.View())
}
```

Screens are pointer-backed models. Their `Update` methods mutate screen-local
state, while root or session navigation replaces the active screen. The root
currently ignores the returned `ScreenModel` value after forwarding a message,
so a screen must not rely on returning a different screen instance.

## Screen ownership

There are two screen lifetimes.

### Global screens

Global and overlay screens are stored directly on `Model` and use the root
`screenHistory` stack.

| Screen | Implementation |
| --- | --- |
| Home | [`internal/screen_home.go`](../internal/screen_home.go) |
| Join server | [`internal/screen_join_server.go`](../internal/screen_join_server.go) |
| Bookmarks | [`internal/screen_bookmarks.go`](../internal/screen_bookmarks.go) |
| Tracker | [`internal/screen_tracker.go`](../internal/screen_tracker.go) |
| Settings | [`internal/screen_settings.go`](../internal/screen_settings.go) |
| Tasks | [`internal/screen_tasks.go`](../internal/screen_tasks.go) |
| Logs | [`internal/screen_logs.go`](../internal/screen_logs.go) |
| File picker | [`internal/screen_file_picker.go`](../internal/screen_file_picker.go) |
| Modal | [`internal/screen_modal.go`](../internal/screen_modal.go) |
| Loading | [`internal/screen_loading.go`](../internal/screen_loading.go) |
| Quick menu | [`internal/screen_quickmenu.go`](../internal/screen_quickmenu.go) |

Tasks are global because transfers may span multiple server sessions. Modal and
file-picker screens are also global overlays even when a session initiated them.
Session-bound overlays carry their originating session ID through their action
messages; for example, an agreement remains tied to the server that supplied it
even if the user switches tabs before accepting or declining it.

### Session screens

Each `ServerSession` owns its server UI state, screen instances, pending
transfers, and a separate `screenHistory` stack.

| Screen | Implementation |
| --- | --- |
| Server chat and users | [`internal/screen_server.go`](../internal/screen_server.go) |
| News browser | [`internal/screen_news.go`](../internal/screen_news.go) |
| News article post/reply | [`internal/screen_news_article.go`](../internal/screen_news_article.go) |
| News article view | [`internal/screen_news_article_view.go`](../internal/screen_news_article_view.go) |
| News bundle form | [`internal/screen_news_bundle_form.go`](../internal/screen_news_bundle_form.go) |
| News category form | [`internal/screen_news_category_form.go`](../internal/screen_news_category_form.go) |
| Legacy news post | [`internal/screen_news_legacy.go`](../internal/screen_news_legacy.go) |
| Message board | [`internal/screen_message_board.go`](../internal/screen_message_board.go) |
| Files | [`internal/screen_files.go`](../internal/screen_files.go) |
| Accounts | [`internal/screen_accounts.go`](../internal/screen_accounts.go) |
| Account editor | [`internal/screen_account_edit.go`](../internal/screen_account_edit.go) |
| Private-message composer | [`internal/screen_compose_message.go`](../internal/screen_compose_message.go) |
| Quickview (file preview) | [`internal/screen_quickview.go`](../internal/screen_quickview.go) |
| Private chat invite picker | [`internal/screen_chat_invite.go`](../internal/screen_chat_invite.go) |
| Private chat subject form | [`internal/screen_chat_subject.go`](../internal/screen_chat_subject.go) |

The descriptor tables in
[`internal/screen_registry.go`](../internal/screen_registry.go) are the source
of truth for global versus session ownership, screen lookup, and resizing.
`Model.PushScreen`, `PopScreen`, `ReplaceScreen`, and `NavigateTo` update the
root stack and mirror session-owned navigation into the active session.
`Model.currentScreen` then selects either a global screen or the active
session's current screen model.

Screens that belong to no server, such as Bookmarks, open with
`openGlobalScreen` and close with `PopScreen`, so `esc` goes back to where the
user was, server or home. There is one of each, so opening one that is already
in the history moves it to the top. `showSession` handles the tab keys: from a
global screen it goes to the server, and in a form it does nothing, so what
was typed is kept.

Forms start from `newFormKeyMap`, which turns off Huh's `ctrl+c`. A submitted
Huh form draws nothing, so a form the user can come back to, when connecting
or saving fails, is built again from its values as it is submitted.

### Panels the server fills in

Files, News, the message board and Accounts open at once and say they are
loading ([`internal/panels.go`](../internal/panels.go)). `requestPanel` sends
the request and remembers, by transaction ID, the panel instance that asked.
The answer fills that panel in only while it is still open, so a slow server
can't take the user away from what they went on to do. A refusal closes a
panel that has nothing to show yet and leaves a filled one as it was.

### Requests the server can refuse

A request that changes something, such as posting an article or saving an
account, goes through `submit`
([`internal/submissions.go`](../internal/submissions.go)). It waits in the
session's `submissions` by transaction ID until the server answers. Only then
does a toast say it worked, the form close (`closeSessionScreen`, wherever the
form is by then) and the list behind it refresh. If the server refuses, the
form is still open with its text. The forms embed `writingState`, which holds
the waiting state and asks for a second `esc` before unsent text is thrown
away. Private messages go through `submit` too but close at once, because a
server may never answer one; `logPrivateMessage` keeps both sides in the
public chat.

### Dropped connections

When the connection of a session that is logged in drops, `dropSession`
([`internal/reconnect.go`](../internal/reconnect.go)) takes it offline instead
of removing it: the tab, its screens and what was being written stay, and
whatever waited for the server is settled. `refuseOffline` lists the actions
that need the server; the screen action handlers check it first, so an action
is refused with a toast and a form keeps its text. A new action that sends
something belongs in that list.

With the `AutoReconnect` setting on, `reconnectLater` then waits to try again,
longer after each failure. The session's `reconnectWait` names the wait it is
in, so a timer left over from an earlier one does nothing. A server that
refuses the login isn't tried again.

Such a try, or `ctrl+r`, starts a connection attempt that `replaces` the
session. The new connection gets a new `ServerSession` with the same ID, and
`resume` moves over what the user sees. Fields it doesn't name start afresh, so a request
made on the old connection can't match an answer on the new one. User IDs
change with the connection too: anything that keeps one for later also keeps
the session's `connection` number, and `findUserAgain` looks the user up by
name if that has moved on.

### Dialogs

`Model.confirm` asks before something that can't be undone, with the harmless
button as the default. Dialogs that open by themselves (`opensUnasked`:
private messages, invitations, agreements and errors) ignore the keyboard
until no key has been pressed for `modalSettleTime`, so a word being typed
can't answer one; text typed meanwhile still reaches the chat line. No dialog
has letter shortcuts. While the user is in a form or waiting for a connection
(`Model.busy`), private messages and invitations wait, with a toast, and
`showHeldDialogs` shows them afterwards. Content scrolls when it is too long
for the window.

A dialog is always the top screen, and there is only ever one. Others queue
behind it, and `showNextDeferredModal` shows the next. The connecting screen
is on top too, or right under a dialog. Both stay until they are done with:
the keys for the logs, the quick menu and the tabs only say so
(`Model.answerFirst`). An agreement stays up after it is accepted, without its
buttons, until the server lets the user in, and `esc` then leaves the server.
Code that changes the active session without the user asking uses
`showActiveSessionBeneath`, which leaves whatever is open on top.
`TestWalksThroughScreensAndDialogs` takes random walks through screens,
dialogs, tabs and server events, and checks these rules after every step. Set
`UX_WALKS` to take more of them after changing any of this.

## Root update and view routing

`Model.Update` processes a message in this order:

1. Handle global key bindings such as quit, logs, quick menu, and session tabs,
   then hold any other key back from a dialog that has just opened by itself.
2. Route mouse input: clicks on the tab bar switch sessions, and other mouse
   events reach the visible server screen in its own coordinates.
3. Handle session disconnect messages.
4. Route `SessionMsg` to the session identified by `SessionID`.
5. Look up a root handler registered by concrete message type in `Model.Init`.
6. Forward an otherwise-unhandled message to the current `ScreenModel`.

Network results and cross-screen actions use registered handlers grouped by
domain in `internal/handlers_*.go`;
[`internal/handlers_msg.go`](../internal/handlers_msg.go) contains the small
handler registry. Screen action registrations are scoped to their owning screen
so delayed commands from a hidden screen cannot mutate the visible screen.
Commands emitted by session-owned screens are also tagged with their originating
session ID, preventing an action from crossing to another server after a tab
switch.
Unregistered component and input messages reach the active screen for local
state reduction.

`Model.View` obtains the current `tea.View`, adds the server tab bar when
appropriate, applies the global foreground/background colors, and enables the
alternate screen. Screen views should therefore return `tea.View` rather than a
plain string:

```go
func (s *ExampleScreen) View() tea.View {
    return tea.NewView(style.RenderSubscreen(
        s.width,
        s.height,
        "Example",
        s.list.View(),
    ))
}
```

Modal, Loading, and Quick menu are dialogs. Their `View` returns only the
dialog box, from `style.RenderDialog`; `Model.View` draws it centered over a
dimmed copy of the nearest full-window screen beneath it in history, and hides
any picture the dialog would cover. Dialogs have their title set into their top
border, as panels do.

Every other screen but Home and the server screen is a panel
(`isPanelScreen`). A panel's `View` returns only its frame, from
`style.RenderSubscreen`, and `Model.drawScreen` centers it over a dimmed copy
of the screen it was opened from (`underPanel`): the server screen for a
server's panels, which keep the live tab bar above them, otherwise the nearest
screen in history that is not a panel. The screen beneath is drawn as dimmed
text only; its pictures are left out. A panel's own pictures, such as a
Quickview picture, move with the panel; `imageScene` tracks them, like the
server banner, so the screen is repainted when one appears or goes.

Quickview ([`internal/quickview.go`](../internal/quickview.go),
[`internal/handlers_quickview.go`](../internal/handlers_quickview.go)) previews
a file without saving it: its download request carries the optional file
transfer options field, so the server sends the data fork alone. The request
waits in the session's `pendingQuickviews`, apart from the transfer tasks, and
the reply's download writes into memory, never the downloads folder. The data
decides what shows: a picture the client decodes, text, or a refusal for
binary data. Classic Mac PICT pictures are decoded by the standalone
[`pict`](../pict/) package, which registers itself with `image.Decode`.

[`internal/model_chrome.go`](../internal/model_chrome.go) holds the root-level
chrome that `Model.View` adds around screens: toasts (`pushToast`), which
slide in and out on a Harmonica spring driven by `toastFrameMsg` while any
toast is moving, the one-second clock tick that stamps chat lines (it also
redraws chat day dividers at midnight), terminal focus reports, the
window title, the terminal progress bar for transfers, and the animation tick
for the home banner, which only runs while the home screen is visible.
Messages that belong to components living outside the current screen, such as
transfer progress-bar frames, are
registered at the root and forwarded to every owner, so they keep updating
while another screen is in front.

Every screen must fit the window it is given, at any size; the
`TestEveryScreenFitsTheWindow` test opens each one, with long content, in
several window sizes. Server screens are given the window less the tab bar
(`Model.sessionScreenHeight`). `style.RenderSubscreen` draws a screen as a
solid panel, like the dialogs, so every panel should use it rather than
framing itself. The panel leaves a row clear above and below it
(`style.SubscreenMarginRows`, counted in `subscreenChromeRows`). It also cuts
a long title
short and clips content that would push its frame past the window, but that
is a safety net, and the test fails when it clips: lists size themselves with
`subscreenListSize`, and huh forms with `formFit`, which scrolls a form to its
focused field when the window is too short for all of them.

A screen may set `tea.View.Cursor` to use the terminal's own cursor, as the
chat input does. `renderScreen` shifts it below the tab bar and
`drawScreen` to where the panel sits; dialogs drop the cursor of the screen
beneath them.

Window-size messages are registered at the root. `resizeAllScreens` walks the
central registries to update every allocated global and session screen.

## User icons

[`internal/usericon`](../internal/usericon/usericon.go) embeds the original
client's icons, cut from its `cicn` resources, and draws them at any pixel
size. `Model.iconImage` turns one into a `tea.Image` for a box of cells,
caching the drawing: Bubble Tea sends a picture to the terminal again when its
value changes, so a view must return the same value each time. Icons on a
screen beneath a dialog or panel are swapped for dimmed ones by `dimIcons`.

A form can't say where it drew a field, so the settings screen's `iconField`
fills the cells for its preview with marker characters, and
`placeIconPreview` finds them in the rendered panel.

## Themes

Colors come from `style.CurrentTheme`; the themes are listed in
[`internal/style/theme.go`](../internal/style/theme.go) and chosen in
Settings. `style.SetTheme` rebuilds the package's styles. Most rendering reads
those styles when it draws, but Bubbles and Huh components copy them when
built, so screens that hold such components implement `restyle()`.
`Model.applyTheme` walks both screen registries and calls it on every
allocated screen. Build lists with `style.StyleList` so their chrome and help
follow the theme too.

## Typed messages and commands

User actions are represented by typed messages colocated with their screen. For
example, `FilesDownloadMsg`, `NewsRequestArticleMsg`, and
`ComposeMessageSentMsg` carry immutable action data. Internal protocol and worker
messages live in [`internal/messages.go`](../internal/messages.go).

Key handlers use Bubble Tea v2's `tea.KeyPressMsg` and return commands that emit
messages:

```go
func (s *ExampleScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
    switch msg.String() {
    case "esc":
        return s, func() tea.Msg { return ExampleCancelledMsg{} }
    case "enter":
        if item, ok := s.list.SelectedItem().(exampleItem); ok {
            selected := item.data
            return s, func() tea.Msg {
                return ExampleSelectedMsg{Item: selected}
            }
        }
    }

    var cmd tea.Cmd
    s.list, cmd = s.list.Update(msg)
    return s, cmd
}
```

Keep ownership boundaries clear:

- `Update` methods and root handlers own model, session, navigation, and task
  mutations.
- A `tea.Cmd` captures the immutable values and client reference it needs,
  performs I/O, and returns a typed result message for reduction.
- Transactions for a session's server go through its outbox
  ([`internal/session_outbox.go`](../internal/session_outbox.go)), never a
  direct `hlClient.Send`. `queueSend` appends to the outbox in `Update` and
  returns the command that writes it; only one write per session is in flight,
  so transactions leave in the order queued. Each write has a deadline, and a
  failed write closes the connection.
- Removing a session (`removeSession`) detaches it in `Update`: it marks the
  disconnect as the client's and cancels the session's context, and `Update`
  returns a command that closes the connection.
- Preference changes go through `savePreferencesThen`
  ([`internal/preferences_save.go`](../internal/preferences_save.go)). Each
  request says how to change the settings and what to do once they are saved;
  the change is made against the saved settings when its turn comes, a command
  writes the file, and `Update` applies the settings only after the write
  succeeds.
- Server connections and tracker fetches are connection attempts
  ([`internal/connect_attempts.go`](../internal/connect_attempts.go)). Each
  has an ID, recorded on its loading screen, and a context bounded by
  `connectTimeout`. The user waits for one at a time, and its loading screen
  closes where the attempt ends. An error from elsewhere opens over the
  loading screen and leaves the attempt running. Dismissing the loading
  screen cancels it, and a result for an attempt that is no longer tracked is
  dropped, closing any connection it made.
- Hotline transaction callbacks in
  [`internal/handlers_transaction.go`](../internal/handlers_transaction.go)
  parse protocol data and enqueue messages with `Model.send`; they do not edit
  screen state directly.
- `SessionMsg` is used when a background result must mutate the session named by
  its ID rather than whichever session is active when the result arrives. This
  includes protocol agreements and local send results as well as server data.
- File-transfer workers in
  [`internal/file_transfer.go`](../internal/file_transfer.go) report progress and
  completion through typed messages.

The test-only `messageSink` field behind `Model.send` permits deterministic
callback tests. Production sends through the running `tea.Program`.

## News screen composition

The news browser only owns category, bundle, thread, expansion, and selection
state. Editing and viewing use dedicated session screens:

- `NewsArticlePostScreen` handles both new articles and replies.
- `NewsArticleViewScreen` renders an article and emits reply requests.
- `NewsBundleFormScreen` creates bundles.
- `NewsCategoryFormScreen` creates categories.
- `LegacyNewsPostScreen` handles the classic message-board post transaction.

These screens carry their path and parent article context in typed messages.
Their instances live on `ServerSession`, so switching sessions preserves each
server's news workflow independently.

## Private chat rooms

The server screen shows one conversation at a time from a list of rooms
([`internal/screen_server_rooms.go`](../internal/screen_server_rooms.go)):
the public chat first, then each private chat the session is in. Each
`chatRoom` keeps its own log, unread count, unsent input and scroll position,
and the user pane lists the room's members instead of everyone online. A
one-row strip across the top of the screen names the rooms, and appears only
while there is a private chat, so a server without one looks as it always has.

The session owns the chats themselves (`privateChats` in
[`internal/private_chat.go`](../internal/private_chat.go)); reducers in
[`internal/handlers_private_chat.go`](../internal/handlers_private_chat.go)
keep the screen's rooms in step, and the transaction callbacks are in
[`internal/handlers_transaction_chat.go`](../internal/handlers_transaction_chat.go).
A line of chat goes to the room its chat ID names; one with no ID, or the
all-zero ID some clients use, is public chat. The reply to joining a chat
does not name it, so joins wait in `pendingChatJoins` by transaction ID.
Invitations queue on the session and take the shared modal slot after
private messages, so one arriving on a background tab waits for that tab.

Servers do not all tell a chat when a member leaves the server or changes
their name; mobius does neither. The public user list's notices are applied
to every private chat too, so members do not linger.

Private chats end with the connection. After a reconnect `EndPrivateRooms`
marks their rooms `ended` rather than removing them: the room on screen and
its unsent text stay put, so nothing typed there can land in public chat. An
ended room sends nothing, and `ctrl+x` closes it. Rooms are looked up by chat
ID without the ended ones, since the server may use an ID again.

## Adding a screen

1. Add `internal/screen_<name>.go` and define the screen's typed action messages.
2. Implement `Update(tea.Msg) (ScreenModel, tea.Cmd)`, `View() tea.View`, and
   `SetSize(width, height int)`.
3. Add `Init` when the components used by the screen require an initial command.
4. Add a `Screen` constant in `internal/model.go`.
5. Decide whether the screen is global or session-owned. Add its pointer to
   `Model` or `ServerSession`, then add one nil-safe descriptor to the matching
   registry in `internal/screen_registry.go`.
6. Route cross-screen messages through `Model.Init` in
   [`internal/model_runtime.go`](../internal/model_runtime.go) and a focused
   `internal/handlers_<domain>.go` module; leave purely screen-local messages
   with the screen.
7. Keep I/O in commands and reduce their typed results on the Bubble Tea update
   loop.
8. Add reducer, key-transition, sizing, view, and malformed-input tests where
   applicable.
