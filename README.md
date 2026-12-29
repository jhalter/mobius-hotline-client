# Mobius Hotline Client

A terminal client for [Hotline](https://en.wikipedia.org/wiki/Hotline_Communications), the late-90s chat, news, and file-sharing network that still has active servers today. Runs on macOS, Linux, BSD, and Windows.

![The Mobius Hotline Client home screen, with the HOTLINE banner and the join, bookmarks, tracker, settings, and quit menu](docs/images/home.png)

<p>
  <img src="docs/images/quickview-markdown.png" width="49%" alt="Quickview showing a Markdown file from a server, with its tables rendered">
  <img src="docs/images/quickview-pict.png" width="49%" alt="Quickview showing a classic Mac PICT splash image drawn inline in the terminal">
</p>

## Features

- **Full Hotline support.** Chat, private messages, private chats, threaded news and the message board, files and folders, user accounts, trackers, and bookmarks: everything the classic client does.
- **A fancy terminal UI.** Built with [Charm](https://charm.land)'s Bubble Tea, Lip Gloss, and Glamour: tabs for several servers at once, color themes, optional mouse support, a help bar on every screen, and Markdown and tables drawn in place.
- **Sound.** The classic Hotline sound effects for chat, joins, news, and finished transfers, on macOS and Windows.
- **Inline graphics.** Server banners, including animated ones and the web page they link to, and pictures in Quickview are drawn right in the terminal where it supports the Kitty, iTerm2, or Sixel image protocols (Ghostty, kitty, iTerm2, WezTerm, Windows Terminal, foot, and others).
- **User icons.** All 649 icons of the original Hotline client, shown beside names in the user list on the same terminals, with a searchable picker in settings.
- **File icons.** The file browser marks folders, archives, pictures, sounds and the rest with the original client's icons on those terminals, and with emoji on others.
- **TLS.** Connect to servers over TLS, file transfers included.
- **[File search](#file-search).** Find files and folders by name across a whole directory tree on compatible servers.
- **Large transfers.** Upload and download files of 4 GiB or more, individually or inside folders, with servers that confirm the [Large File extension](https://github.com/fogWraith/Hotline/blob/8c46c7ae48b802a79366255b19fecd63dcfe6ea5/Docs/Protocol/Capabilities-Large-File.md) at login. When resuming an individual upload, the client checks the end of the partial file and restarts if it cannot verify it. AppleDouble sidecars cannot store a resource fork of 4 GiB or more.
- **Classic Mac files.** Downloads keep their resource forks (natively on macOS, as AppleDouble files elsewhere), and Quickview reads PICT pictures and Hotline bookmark files, so a server another server offers is a keypress from your bookmarks or a new connection.

## Install

**Homebrew (macOS / Linux)**

```bash
brew install jhalter/mobius-hotline-client/mobius-hotline-client
```

**Prebuilt binaries**

Download an archive for your platform (Linux, macOS, or Windows; amd64 or arm64) from the [releases page](https://github.com/jhalter/mobius-hotline-client/releases).

**From source** (requires Go 1.27+)

```bash
go install github.com/jhalter/mobius-hotline-client@latest
```

## Quick start

```bash
mobius-hotline-client
```

On first launch the client creates a config file at `~/.mobius-client-config.yaml` with a default username and a bookmark for The Mobius Strip. From the home screen:

- `t` to browse the servers your trackers list (`hltracker.com:5498` and `tracker.preterhuman.net:5498` by default), each server once
- `b` to open your bookmarks
- `j` to join a server by address
- `s` to set your name, icon, sounds, and download folder
- `r` to rejoin the servers you were on when you last quit (shown once there are some)
- `ctrl+r` to show a different banner

Once connected, type to chat and press `enter` to send. Press `ctrl+l` to see the log, which is useful if a connection fails. A dialog has to be answered first, and `esc` stops a connection that is still being made.

## Keyboard shortcuts

Each screen shows the keys it accepts in a help bar at the bottom. These are the ones worth knowing up front:

**Anywhere**

| Key | Action |
|-----|--------|
| `ctrl+k` | Quick menu: join a server, bookmarks, tracker, transfers, logs, settings (a new name or icon shows right away on the servers you are on) |
| `F1`–`F10` | Switch to server tab 1–10, also from the home screen, bookmarks and tracker |
| `shift+→` / `shift+←` | Next / previous server tab (also `ctrl+tab` / `ctrl+shift+tab` where the terminal passes them through) |
| `ctrl+l` | Logs; press it again, or `esc`, to close them |
| `ctrl+q` | Quit, remembering the servers you are on so `r` on the home screen can rejoin them; it asks first if a transfer is running |

**Connected to a server**

| Key | Action |
|-----|--------|
| `enter` | Send chat message, or message the selected user |
| `/me waves` | Send an action, which servers show as `*** name waves` |
| `/nick name` | Change your name here and on the servers you are on, and save it to your settings |
| `tab` | Switch focus between chat and the user list |
| `i` | Get info for the selected user while the user list has focus (requires Get User Info permission) |
| `c` | Start a private chat with the selected user while the user list has focus (requires Initiate Private Chat permission) |
| `a` / `s` | In a private chat, with the member list focused: invite someone / set the chat's subject |
| `ctrl+o` | Switch between public chat and your private chats |
| `ctrl+x` | Leave the private chat on screen, or close one that has ended |
| `ctrl+f` | Files |
| `ctrl+n` | News |
| `ctrl+b` | Message board |
| `ctrl+a` | Accounts (if you have permission) |
| `ctrl+t` | Transfers |
| `↑` / `↓`, `pgup` / `pgdn`, `home` / `end` | Scroll back through chat |
| `esc` | Return to the latest chat message when scrolled back; otherwise disconnect |
| `ctrl+r` | Reconnect, once the connection has dropped |

A server's tab shows `●` when something new has happened there, and `@` when someone wants you: a mention, a private message or an invitation.

**Dropped connections:** the server's tab stays, marked `✕`, with its chat and anything you were writing. `ctrl+r` reconnects in place and `esc` closes the tab. Nothing reconnects by itself unless you turn on "Reconnect Automatically" in settings, or set `AutoReconnect: true`. The client then tries after a couple of seconds and less and less often after that, down to once every 10 minutes, until it is back or the server refuses the login. Private chats end with the connection; their rooms stay to read, with any unsent text, until you close them with `ctrl+x`.

**Bookmarks and tracker:** `enter` connects at once. `o` opens the join form filled in, to change the login or name first.

**Files:** `enter` opens a folder or downloads a file, `ctrl+d` downloads the selected file or folder, `space` previews a text file or picture without saving it (Quickview), or shows the server a Hotline bookmark file names, which `enter` joins and `s` saves to your bookmarks, `tab` shows file info, `ctrl+u` uploads, and `ctrl+t` opens the transfers. The files stay open while a download runs. In the upload picker, `enter` opens a folder or uploads a file, and `ctrl+u` uploads the highlighted file or folder.

**Private messages:** a message opens in a dialog and is also kept in the chat, as are the ones you send. While you are writing something else it waits until you are done. A dialog that opens by itself ignores the keyboard until you stop typing for a moment. `↑` / `↓` scroll a long one.

**Writing:** in a message, article or board post, `esc` asks for a second `esc` before discarding text. A post or account stays open until the server accepts it, so nothing is lost if it refuses.

**Accounts and bookmarks:** `ctrl+d` in an account and `x` on a bookmark ask before deleting.

**News:** `ctrl+p` posts a new article, `ctrl+r` replies to the article open or selected, and `space` expands or collapses a thread.

**Transfers:** `↑` / `↓` select a transfer and `x` cancels it, whether it is under way or waiting in the server's download queue.

**Settings:** with the icon field selected, `←` / `→` step through the icons, `space` opens a grid of all of them, and typing a number sets an icon ID directly. In the grid, type to search by name or ID.

## Configuration

Settings are stored in `~/.mobius-client-config.yaml`. Most of them can be changed from the settings screen (`s` on the home screen), and bookmarks from the bookmarks screen. To use a different file:

```bash
mobius-hotline-client -config ./my-config.yaml
```

Example:

```yaml
Username: unnamed
IconID: 414              # your icon in user lists, one of the original client's
Trackers:                # servers on more than one are listed once
  - hltracker.com:5498
  - tracker.preterhuman.net:5498
EnableBell: false        # ring the terminal bell on new chat messages
EnableSounds: true       # play classic Hotline sound effects
AutoReconnect: false     # keep trying to reconnect when a connection drops
DownloadDir: ""          # defaults to ~/Downloads/Hotline
DisableUpdateCheck: false # skip the startup check for a newer release
RefusePrivateChat: false # decline private chat invitations; servers tell whoever invites you
Bookmarks:
  - Name: The Mobius Strip
    Addr: mobius.trtphotl.com:5500
    Login: guest
    Password: ""
    TLS: false
  - Name: MacDomain
    Addr: hotline.system7today.com:5500
    Login: guest
    Password: ""
    TLS: false
```

Text you send, including file names, goes out in Mac Roman, which classic clients and servers read. Text with a character that Mac Roman lacks, such as an emoji, goes out as UTF-8. If everyone on a server uses a client that reads only UTF-8, set Text Encoding to UTF-8 in its bookmark, or add `UTF8: true` to it here. Text you receive is shown correctly either way.

Names on classic Macs can contain slashes. The client saves a file that a server calls `AC/DC` as `AC:DC`, which the Finder shows as `AC/DC`, and uploads it as `AC/DC` again. On Windows it is saved as `AC_DC`.

When you quit while connected, the client saves the servers you are on, with their logins and passwords, as `LastServers`, in the same form as bookmarks. Quitting with no servers open leaves the saved list as it is.

Bookmark passwords are stored in plain text. The client writes the file with owner-only (`0600`) permissions.

At startup the client asks GitHub for its latest release and, if it is newer, says so at the bottom of the home screen. Nothing about you or your servers is sent. Turn it off with "Check for Updates" in settings or `DisableUpdateCheck: true`.

### File search

The client offers [File Search](https://github.com/fogWraith/Hotline/pull/11) at every login.
The extension is a draft and its identifiers are provisional. No configuration is needed.

Open Files with `ctrl+f`. If the server confirmed search at login, press `s`, type part of
a name and press `enter` to search the current folder and its subfolders. On any server,
use `/` to filter just the current listing.

Results show the parent folder so you can tell identically named files apart. Press `enter`
to open a folder or download a file, `tab` for info, `space` for Quickview or `ctrl+d` to
download a file or folder. Press `s` to refine a partial result or `esc` to return to the
original listing. If you press `esc` during a search, the client ignores any late reply.

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `-config` | `~/.mobius-client-config.yaml` | Path to the config file (created if missing) |
| `-log-level` | `info` | `debug` or `info`. Logs appear in the in-app log screen (`ctrl+l`), not on stderr |

## Development

The UI is built with [Bubble Tea v2](https://github.com/charmbracelet/bubbletea) and follows the Elm architecture. See [docs/screen-architecture.md](docs/screen-architecture.md) for how screens, sessions, and routing fit together.

```bash
go build .
go test ./...
```

CI runs the race detector and vet, and requires at least 90% statement coverage. To run the same checks locally:

```bash
go test -race -covermode=atomic -coverprofile=coverage.out ./...
go tool cover -func=coverage.out
go vet ./...
```

## Related

- [Mobius](https://github.com/jhalter/mobius): the Hotline server and Go protocol library this client is built on. This client also serves as an example of using that library to build a client.
