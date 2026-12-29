package internal

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// Search has its own list. The browser keeps its folder, cursor and local
// filter, even when a transfer refreshes the folder underneath the results.
type fileSearchPanel struct {
	input   textinput.Model
	list    list.Model
	editing bool
	cancel  context.CancelFunc
	status  string
}

type searchAnswered struct {
	encoding textEncoding
	panel    *fileSearchPanel
	results  hotline.FileSearchResults
	err      error
}

type searchRow struct {
	fileItem
	parent   hotline.FilePath
	encoding textEncoding
}

func (r searchRow) Cells() []string {
	cells := r.fileItem.Cells()
	var folder strings.Builder
	folder.WriteString("Files")
	for _, part := range r.parent {
		folder.WriteString(" › ")
		folder.WriteString(searchLabel([]byte(part), r.encoding))
	}
	return []string{cells[0], folder.String(), cells[1]}
}

func searchLabel(raw []byte, encoding textEncoding) string {
	// Some Mac Roman names also form valid UTF-8. Use the query's encoding
	// for display and retain the listing bytes for subsequent requests.
	text := string(raw)
	if encoding == sendMacRoman {
		text, _ = charmap.Macintosh.NewDecoder().String(text)
	} else {
		text = strings.ToValidUTF8(text, "�")
	}
	if label := singleLineText(terminalSafeText(text)); label != "" {
		return label
	}
	return "?"
}

func searchBindings() []key.Binding {
	return []key.Binding{key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "search"))}
}

func resultsDelegate(w int) columnDelegate {
	columns := []listColumn{fileColumns[0], {Title: "Folder", Width: max(8, w/3)}, fileColumns[1]}
	return newColumnDelegate(columns,
		key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "refine")),
		key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open/download")),
		key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "info")),
		key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "quickview")),
		key.NewBinding(key.WithKeys("ctrl+d"), key.WithHelp("ctrl+d", "download")))
}

func newFileSearchPanel(w, h int) *fileSearchPanel {
	p := &fileSearchPanel{editing: true, input: textinput.New(), list: list.New(nil, resultsDelegate(w), w, h)}
	p.input.Prompt = "Find › "
	p.input.Placeholder = "File or folder name"
	p.input.CharLimit = 255
	styleChatInput(&p.input)
	style.StyleList(&p.list)
	p.list.SetFilteringEnabled(false)
	p.list.SetShowTitle(false)
	p.list.SetShowStatusBar(false)
	p.list.SetShowHelp(true)
	p.list.DisableQuitKeybindings()
	p.resize(w, h)
	return p
}

func (p *fileSearchPanel) resize(width, height int) {
	w, h := tableListSize(width, height)
	p.list.SetSize(w, max(1, h-2))
	p.list.SetDelegate(resultsDelegate(w))
	// SetWidth leaves the old scroll offsets in place. Recompute the
	// visible range even when the cursor is in the middle of a long query.
	pos := p.input.Position()
	p.input.SetWidth(max(1, w-10))
	p.input.CursorEnd()
	p.input.SetCursor(pos)
}

func (p *fileSearchPanel) view(s *FilesScreen) tea.View {
	w := p.list.Width()
	status := p.status
	if p.editing && status == "" {
		status = "Enter to search this folder and its subfolders · Esc to return"
	}
	body := p.list.View()
	if p.editing || p.cancel != nil {
		body = lipgloss.NewStyle().Height(p.list.Height()).Render("")
	}
	content := lipgloss.JoinVertical(lipgloss.Left, p.input.View(), ansi.Truncate(status, w, "…"), resultsDelegate(w).Header(w), body)
	return tea.NewView(style.RenderSubscreen(s.width, s.height, s.title(), content))
}

func (s *FilesScreen) closeSearch() {
	if s.search != nil && s.search.cancel != nil {
		s.search.cancel()
	}
	s.search = nil
}

func (s *FilesScreen) bindSearch(session *ServerSession) {
	s.closeSearch()
	s.searchEnabled = session.hlClient != nil && session.hlClient.Capabilities().Has(hotline.CapabilityFileSearch)
	s.list.SetDelegate(s.delegate())
}

func (s *FilesScreen) updateSearch(msg tea.Msg) tea.Cmd {
	p := s.search
	press, ok := msg.(tea.KeyPressMsg)
	k := ""
	if ok {
		k = press.String()
	}
	if k == "esc" {
		s.closeSearch()
		return nil
	}
	if p.cancel != nil {
		return nil
	}
	if p.editing {
		if k == "enter" {
			return s.submitSearch()
		}
		var cmd tea.Cmd
		p.input, cmd = p.input.Update(msg)
		return cmd
	}
	if k == "s" {
		p.editing = true
		p.status = ""
		return p.input.Focus()
	}
	if row, ok := p.list.SelectedItem().(searchRow); ok {
		path := slices.Clone([]string(row.parent))
		switch k {
		case "enter":
			if row.isFolder {
				path = append(path, row.name)
				s.closeSearch()
				return func() tea.Msg { return FilesNavigateMsg{Path: path} }
			}
			fallthrough
		case "ctrl+d":
			return func() tea.Msg { return FilesDownloadMsg{FileName: row.name, FilePath: path, IsFolder: row.isFolder} }
		case "tab":
			return func() tea.Msg { return FilesGetInfoMsg{FileName: row.name, FilePath: path} }
		case "space":
			if !row.isFolder {
				return func() tea.Msg {
					return FilesQuickviewMsg{FileName: row.name, Label: row.label, FilePath: path, FileType: row.fileType, FileSize: row.size}
				}
			}
		}
	}
	var cmd tea.Cmd
	p.list, cmd = p.list.Update(msg)
	return cmd
}

func (s *FilesScreen) submitSearch() tea.Cmd {
	p := s.search
	session := s.model.activeSession()
	if session == nil || session.filesScreen != s || session.offline || session.holdUntilAgreed || session.connectionCtx == nil {
		p.status = "Wait for the connection before searching."
		return nil
	}
	text := p.input.Value()
	if strings.TrimSpace(text) == "" || strings.IndexByte(text, 0) >= 0 {
		p.status = "Enter a file or folder name."
		return nil
	}
	query := []byte(text)
	if session.encoding == sendMacRoman {
		encoded, err := charmap.Macintosh.NewEncoder().Bytes(norm.NFC.Bytes(query))
		if err != nil {
			p.status = "This search contains characters outside Mac Roman."
			return nil
		}
		query = encoded
	}
	if len(query) == 0 || len(query) > 255 {
		p.status = "Enter a name between 1 and 255 encoded bytes."
		return nil
	}
	req := hotline.FileSearch{Query: query, Path: slices.Clone(s.filePath)}
	client, id, encoding := session.hlClient, session.ID, session.encoding
	ctx, cancel := context.WithTimeout(session.connectionCtx, 10*time.Second)
	p.cancel = cancel
	p.editing = false
	p.input.Blur()
	p.status = "Searching… · Esc to return"
	return func() tea.Msg {
		defer cancel()
		results, err := client.SearchFiles(ctx, req)
		return SessionMsg{SessionID: id, Msg: searchAnswered{panel: p, encoding: encoding, results: results, err: err}}
	}
}

// Only the search reply code indicates whether retrying makes sense.
// The optional display text may be translated by the server.
func searchFailure(err error) string {
	var reply *hotline.ReplyError
	if errors.As(err, &reply) {
		switch reply.Code {
		case hotline.SearchInvalidRequest:
			return "Invalid search request · Edit the name or folder."
		case hotline.SearchFolderUnavailable:
			return "Folder unavailable · Esc to return."
		case hotline.SearchBusy:
			return "Server busy · Press Enter to retry later."
		case hotline.SearchDeclined:
			return "Search declined by the server · Esc to return."
		}
	}
	return "Search failed · " + singleLineText(hotlineText([]byte(err.Error())))
}

func (p *fileSearchPanel) accept(answer searchAnswered) {
	p.cancel = nil
	if answer.err != nil {
		p.status = searchFailure(answer.err)
		p.editing = true
		p.input.Focus()
		return
	}
	rows := make([]list.Item, 0, len(answer.results.Hits))
	for _, hit := range answer.results.Hits {
		if hit.Size() > math.MaxInt64 {
			p.status = "This result exceeds the supported file size."
			p.editing = true
			p.input.Focus()
			return
		}
		f := hit.Item
		rows = append(rows, searchRow{parent: hit.Parent, encoding: answer.encoding, fileItem: fileItem{
			name: string(f.Name), label: searchLabel(f.Name, answer.encoding), isFolder: f.Type == "fldr", size: int64(hit.Size()), fileType: f.Type, creator: f.Creator,
		}})
	}
	setListItems(&p.list, rows)
	p.list.Select(0)
	p.status = fmt.Sprintf("%d matches", len(rows))
	if len(rows) == 0 {
		p.status = "No matches"
	}
	if len(rows) == 1 {
		p.status = "1 match"
	}
	if answer.results.Incomplete {
		if len(rows) == 0 {
			p.status = "No matches yet"
		}
		p.status = "Partial results · " + p.status + " · Press s to refine"
	}
}
