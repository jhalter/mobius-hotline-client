# Mobius Hotline Client

A terminal client for [Hotline](https://en.wikipedia.org/wiki/Hotline_Communications), the late-90s chat, news, and file-sharing network that still has active servers today. Runs on macOS, Linux, BSD, and Windows.

![Mobius Hotline Client connected to a server, showing public chat and the user list](https://github.com/user-attachments/assets/bdc71179-08ba-40fe-a521-7fb03ba11c51)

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

- `t` to browse servers listed on the tracker (`hltracker.com:5498` by default)
- `b` to open your bookmarks
- `j` to join a server by address
- `s` to set your name, icon, sounds, and download folder
- `ctrl+r` to show a different banner

Once connected, type to chat and press `enter` to send. Press `ctrl+l` at any time to see the log, which is useful if a connection fails.

## Features

- Browse trackers and connect with guest or account logins, including TLS
- Multiple simultaneous server connections in tabs
- Public chat, private messages, and the user list
- Private chats: start one with anyone online, invite others in, set its subject, and switch between it and public chat
- Threaded news and the classic message board, with reading and posting
- File browsing, file and folder downloads and uploads, file info, and file management, with a transfer queue
- Quickview: preview text files and pictures (PNG, JPEG, animated GIF, and classic Mac PICT) without downloading them
- User account administration
- Bookmarks, a custom name and icon, server agreements, and optional sounds

## Keyboard shortcuts

Each screen shows the keys it accepts in a help bar at the bottom. These are the ones worth knowing up front:

**Anywhere**

| Key | Action |
|-----|--------|
| `ctrl+k` | Quick menu: join a server, bookmarks, tracker |
| `F1`–`F10` | Switch to server tab 1–10 |
| `ctrl+tab` / `ctrl+shift+tab` | Next / previous server tab |
| `ctrl+l` | Logs |
| `ctrl+q` | Quit |

**Connected to a server**

| Key | Action |
|-----|--------|
| `enter` | Send chat message, or message the selected user |
| `tab` | Switch focus between chat and the user list |
| `i` | Get info for the selected user while the user list has focus (requires Get User Info permission) |
| `c` | Start a private chat with the selected user while the user list has focus (requires Initiate Private Chat permission) |
| `a` / `s` | In a private chat, with the member list focused: invite someone / set the chat's subject |
| `ctrl+o` | Switch between public chat and your private chats |
| `ctrl+x` | Leave the private chat on screen |
| `ctrl+f` | Files |
| `ctrl+n` | News |
| `ctrl+b` | Message board |
| `ctrl+a` | Accounts (if you have permission) |
| `ctrl+t` | Transfers |
| `↑` / `↓`, `pgup` / `pgdn`, `home` / `end` | Scroll back through chat |
| `esc` | Return to the latest chat message when scrolled back; otherwise disconnect |

**Files:** `enter` opens a folder or downloads a file, `ctrl+d` downloads the selected file or folder, `space` previews a text file or picture without saving it (Quickview), `tab` shows file info, and `ctrl+u` uploads. In the upload picker, `enter` opens a folder or uploads a file, and `ctrl+u` uploads the highlighted file or folder.
**News:** `ctrl+p` posts a new article, `ctrl+r` replies, and `space` expands or collapses a thread.

## Configuration

Settings are stored in `~/.mobius-client-config.yaml`. Most of them can be changed from the settings screen (`s` on the home screen), and bookmarks from the bookmarks screen. To use a different file:

```bash
mobius-hotline-client -config ./my-config.yaml
```

Example:

```yaml
Username: unnamed
IconID: 414
Tracker: hltracker.com:5498
EnableBell: false        # ring the terminal bell on new chat messages
EnableSounds: false      # play classic Hotline sound effects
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

Bookmark passwords are stored in plain text. The client writes the file with owner-only (`0600`) permissions.

At startup the client asks GitHub for its latest release and, if it is newer, says so at the bottom of the home screen. Nothing about you or your servers is sent. Turn it off with "Check for Updates" in settings or `DisableUpdateCheck: true`.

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
