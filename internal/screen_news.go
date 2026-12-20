package internal

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	ltree "charm.land/lipgloss/v2/tree"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius/hotline"
)

// Messages sent from NewsScreen to parent
type NewsCancelledMsg struct{}

type NewsNavigateToCategoryMsg struct {
	Path []string
}

type NewsNavigateToBundleMsg struct {
	Path []string
}

type NewsRequestArticleMsg struct {
	Path      []string
	ArticleID uint32
}

type NewsPostArticleMsg struct {
	Subject  string
	ParentID uint32
}

type NewsCreateBundleMsg struct{}

type NewsCreateCategoryMsg struct{}

// newsItem represents a category or bundle in the news hierarchy
type newsItem struct {
	name     string
	isBundle bool // true = bundle (container), false = category (contains articles)
}

func (i newsItem) FilterValue() string { return i.name }
func (i newsItem) Title() string {
	if i.name == "<- Back" {
		return i.name
	}
	if i.isBundle {
		return "📦 " + i.name
	}
	return "📰 " + i.name
}
func (i newsItem) Description() string {
	if i.name == "<- Back" {
		return ""
	}
	if i.isBundle {
		return "Bundle"
	}
	return "Category"
}

// newsArticleItem represents an article in a category
type newsArticleItem struct {
	id          uint32
	title       string
	poster      string
	date        [8]byte
	parentID    uint32 // Parent article ID (0 = root)
	depth       int    // Nesting level
	isExpanded  bool   // Are children shown?
	hasChildren bool   // Has replies?
	branch      string // Thread connector drawn before the title
	trunk       string // Thread continuation drawn before the description
}

func (i newsArticleItem) FilterValue() string { return i.title }
func (i newsArticleItem) Title() string {
	var indicator string
	switch {
	case i.hasChildren && i.isExpanded:
		indicator = "▾ "
	case i.hasChildren:
		indicator = "▸ "
	default:
		indicator = "  "
	}

	return i.branch + indicator + i.title
}

// threadTrunk draws the vertical thread lines that continue past an
// article, for the line below its title.
func threadTrunk(ancestorsLast []bool) string {
	var b strings.Builder
	for _, last := range ancestorsLast {
		idx := 0
		if last {
			idx = 1
		}
		b.WriteString(ltree.DefaultIndenter(ltree.NewStringData("", ""), idx))
	}
	b.WriteString(" ")
	return b.String()
}

// threadBranch draws the tree connector for an article using lipgloss/tree's
// rounded enumerator and indenter. ancestorsLast records, for each ancestor
// below the root, whether it was the last of its siblings.
func threadBranch(ancestorsLast []bool, siblings, index int) string {
	if len(ancestorsLast) == 0 && siblings == 0 {
		return ""
	}
	var b strings.Builder
	for _, last := range ancestorsLast {
		idx := 0
		if last {
			idx = 1
		}
		b.WriteString(ltree.DefaultIndenter(ltree.NewStringData("", ""), idx))
	}
	b.WriteString(ltree.RoundedEnumerator(ltree.NewStringData(make([]string, siblings)...), index))
	b.WriteString(" ")
	return b.String()
}

func (i newsArticleItem) Description() string {
	// Convert and format timestamp
	timestamp := hotline.Time(i.date).Format("Jan 2, 2006 · 3:04 PM")

	return i.trunk + "  " + i.poster + "   " + timestamp
}

// NewsScreen is a self-contained BubbleTea model for browsing threaded news
type NewsScreen struct {
	list          list.Model
	width, height int

	// News state
	newsPath          []string          // Track current location in news hierarchy
	isViewingCategory bool              // true = viewing category (articles), false = viewing bundle/root
	pendingArticleID  uint32            // Article ID of pending request for tracking
	allArticles       []newsArticleItem // Complete article set
	expandedArticles  map[uint32]bool   // Track expanded state
}

// NewNewsScreen creates a new news screen
func NewNewsScreen(m *Model) *NewsScreen {
	listWidth, listHeight := subscreenListSize(m.width, m.sessionScreenHeight())
	l := list.New([]list.Item{}, newNewsBundleDelegate(), listWidth, listHeight)
	style.StyleList(&l)
	l.SetShowTitle(false)
	l.SetFilteringEnabled(true)
	showStatusBarWhenFilled(&l)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()

	return &NewsScreen{
		list:             l,
		width:            m.width,
		height:           m.sessionScreenHeight(),
		newsPath:         []string{},
		expandedArticles: make(map[uint32]bool),
		allArticles:      []newsArticleItem{},
	}
}

// SetCategories initializes the screen with news categories
func (s *NewsScreen) SetCategories(categories []newsItem) {
	var items []list.Item
	for _, cat := range categories {
		items = append(items, cat)
	}

	listWidth, listHeight := subscreenListSize(s.width, s.height)
	s.list = list.New(items, newNewsBundleDelegate(), listWidth, listHeight)
	style.StyleList(&s.list)
	s.list.SetShowTitle(false)
	s.list.SetFilteringEnabled(true)
	showStatusBarWhenFilled(&s.list)
	s.list.SetShowHelp(true)
	s.list.DisableQuitKeybindings()
	s.isViewingCategory = false
}

// SetArticles initializes the screen with news articles
func (s *NewsScreen) SetArticles(articles []newsArticleItem) {
	// Build thread tree and store articles
	articles = buildThreadTree(articles)
	s.allArticles = articles

	// Filter for visible articles
	visibleArticles := s.filterVisibleArticles(articles)

	var items []list.Item
	for _, art := range visibleArticles {
		art.isExpanded = s.expandedArticles[art.id]
		items = append(items, art)
	}

	listWidth, listHeight := subscreenListSize(s.width, s.height)
	s.list = list.New(items, newNewsArticleDelegate(), listWidth, listHeight)
	style.StyleList(&s.list)

	// Build title with category name
	title := "Articles"
	if len(s.newsPath) > 0 {
		title += " - " + s.newsPath[len(s.newsPath)-1]
	}
	s.list.Title = title

	s.list.SetFilteringEnabled(false)
	s.list.SetShowStatusBar(false)
	s.list.SetShowHelp(true)
	s.list.DisableQuitKeybindings()
	s.isViewingCategory = true
}

// GetPendingArticleID returns the pending article ID
func (s *NewsScreen) GetPendingArticleID() uint32 {
	return s.pendingArticleID
}

// ClearPendingArticleID clears the pending article ID
func (s *NewsScreen) ClearPendingArticleID() {
	s.pendingArticleID = 0
}

// Init implements tea.Model
func (s *NewsScreen) Init() tea.Cmd {
	return nil
}

// Update implements ScreenModel
func (s *NewsScreen) Update(msg tea.Msg) (ScreenModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		s.SetSize(msg.Width, msg.Height)
		return s, nil

	case tea.KeyPressMsg:
		return s.handleKeys(msg)
	}

	// Delegate all other messages to the list
	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	return s, cmd
}

func (s *NewsScreen) handleKeys(msg tea.KeyPressMsg) (ScreenModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		// If we have a path, go back one level in the hierarchy
		if len(s.newsPath) > 0 {
			// Go up one level
			s.newsPath = s.newsPath[:len(s.newsPath)-1]
			pathCopy := make([]string, len(s.newsPath))
			copy(pathCopy, s.newsPath)
			return s, func() tea.Msg {
				return NewsNavigateToBundleMsg{Path: pathCopy}
			}
		}

		// At root - close the news modal
		s.isViewingCategory = false
		return s, func() tea.Msg { return NewsCancelledMsg{} }

	case "ctrl+p":
		// Only allow posting when viewing a category (not bundles/root)
		if s.isViewingCategory {
			parentID := uint32(0)
			return s, func() tea.Msg {
				return NewsPostArticleMsg{Subject: "", ParentID: parentID}
			}
		}
		return s, nil

	case "ctrl+b":
		// Only allow creating bundles when viewing bundle/root (not categories)
		if !s.isViewingCategory {
			return s, func() tea.Msg { return NewsCreateBundleMsg{} }
		}
		return s, nil

	case "ctrl+c":
		// Only allow creating categories when viewing bundle/root (not articles)
		if !s.isViewingCategory {
			return s, func() tea.Msg { return NewsCreateCategoryMsg{} }
		}
		return s, nil

	case "space":
		// Toggle expand/collapse for articles with children
		selectedItem := s.list.SelectedItem()

		if article, ok := selectedItem.(newsArticleItem); ok {
			if article.hasChildren {
				if s.expandedArticles[article.id] {
					delete(s.expandedArticles, article.id)
				} else {
					s.expandedArticles[article.id] = true
				}

				s.refreshArticleList()
			}
		}
		return s, nil

	case "enter":
		// Get selected item
		selectedItem := s.list.SelectedItem()

		// Handle newsItem (category/bundle)
		if item, ok := selectedItem.(newsItem); ok {
			// Handle "<- Back" option
			if item.name == "<- Back" {
				// Go up one level
				if len(s.newsPath) > 0 {
					s.newsPath = s.newsPath[:len(s.newsPath)-1]
				}

				pathCopy := make([]string, len(s.newsPath))
				copy(pathCopy, s.newsPath)
				return s, func() tea.Msg {
					return NewsNavigateToBundleMsg{Path: pathCopy}
				}
			}

			// Navigate into bundle or category
			s.newsPath = append(s.newsPath, item.name)

			pathCopy := make([]string, len(s.newsPath))
			copy(pathCopy, s.newsPath)

			if item.isBundle {
				return s, func() tea.Msg {
					return NewsNavigateToBundleMsg{Path: pathCopy}
				}
			}
			return s, func() tea.Msg {
				return NewsNavigateToCategoryMsg{Path: pathCopy}
			}
		}

		// Handle newsArticleItem (article)
		if item, ok := selectedItem.(newsArticleItem); ok {
			// Auto-expand parent chain if this is a child article
			if item.parentID != 0 {
				// Walk up parent chain and expand all parents
				parentMap := make(map[uint32]uint32)
				for _, art := range s.allArticles {
					parentMap[art.id] = art.parentID
				}

				currentID := item.parentID
				for currentID != 0 {
					s.expandedArticles[currentID] = true
					currentID = parentMap[currentID]
				}

				// Refresh the list to show the expanded chain
				s.refreshArticleList()
			}

			// Store pending article ID and request full article data
			s.pendingArticleID = item.id

			pathCopy := make([]string, len(s.newsPath))
			copy(pathCopy, s.newsPath)
			articleID := item.id

			return s, func() tea.Msg {
				return NewsRequestArticleMsg{Path: pathCopy, ArticleID: articleID}
			}
		}

		return s, nil
	}

	// Pass other keys to the list
	var cmd tea.Cmd
	s.list, cmd = s.list.Update(msg)
	return s, cmd
}

// View implements ScreenModel
func (s *NewsScreen) View() tea.View {
	return tea.NewView(style.RenderSubscreen(s.width, s.height, "News", s.list.View()))
}

// SetSize updates the screen dimensions
func (s *NewsScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.list.SetSize(subscreenListSize(width, height))
}

// GetPath returns the current news path
func (s *NewsScreen) GetPath() []string {
	return s.newsPath
}

// SetPath sets the current news path
func (s *NewsScreen) SetPath(path []string) {
	s.newsPath = path
}

// IsViewingCategory returns true if viewing articles in a category
func (s *NewsScreen) IsViewingCategory() bool {
	return s.isViewingCategory
}

// Helper functions

// buildThreadTree calculates depth and hasChildren for each article.
//
// The list comes from the server, so it is first made into a forest that
// every walk over it can finish: an article whose ID appeared earlier in the
// list is dropped, and an article whose parent is missing, or whose parent
// chain leads back to itself, becomes a root. Without that, a list such as
// {id 1, parent 0}, {id 1, parent 1} recursed until the stack overflowed.
func buildThreadTree(articles []newsArticleItem) []newsArticleItem {
	articles = uniqueArticles(articles)

	// Build article ID set
	validIDs := make(map[uint32]bool)
	for _, art := range articles {
		validIDs[art.id] = true
	}

	// Orphaned articles become roots
	for i, art := range articles {
		if art.parentID != 0 && !validIDs[art.parentID] {
			articles[i].parentID = 0
		}
	}
	breakThreadCycles(articles)

	// Build parent -> children map
	childrenMap := make(map[uint32][]int)

	for i, art := range articles {
		if art.parentID != 0 {
			childrenMap[art.parentID] = append(childrenMap[art.parentID], i)
		}
	}

	// Set hasChildren flag
	for i := range articles {
		articles[i].hasChildren = len(childrenMap[articles[i].id]) > 0
	}

	// Calculate depths recursively
	var calculateDepth func(articleID uint32, currentDepth int)
	calculateDepth = func(articleID uint32, currentDepth int) {
		for _, childIdx := range childrenMap[articleID] {
			articles[childIdx].depth = currentDepth
			calculateDepth(articles[childIdx].id, currentDepth+1)
		}
	}

	// Start from roots
	for i := range articles {
		if articles[i].parentID == 0 {
			articles[i].depth = 0
			calculateDepth(articles[i].id, 1)
		}
	}

	// Reverse the slice of articles so that newest are ordered first.
	slices.Reverse(articles)

	return articles
}

// uniqueArticles returns articles without any whose ID appeared earlier in
// the list, keeping the order of the rest.
func uniqueArticles(articles []newsArticleItem) []newsArticleItem {
	seen := make(map[uint32]bool, len(articles))
	unique := make([]newsArticleItem, 0, len(articles))
	for _, art := range articles {
		if seen[art.id] {
			continue
		}
		seen[art.id] = true
		unique = append(unique, art)
	}
	return unique
}

// breakThreadCycles turns every cycle of parents into a thread: where
// following parents leads back to an article already passed, the article
// that closes the loop becomes a root. That includes an article that is its
// own parent. Article IDs must be unique and every non-zero parent must be in
// the list.
func breakThreadCycles(articles []newsArticleItem) {
	parentOf := make(map[uint32]uint32, len(articles))
	indexOf := make(map[uint32]int, len(articles))
	for i, art := range articles {
		parentOf[art.id] = art.parentID
		indexOf[art.id] = i
	}
	// visitedBy[id] holds 1 + the index of the last article whose walk
	// passed id, so the map is not cleared between walks.
	visitedBy := make(map[uint32]int, len(articles))
	for i := range articles {
		walk := i + 1
		current := articles[i].id
		visitedBy[current] = walk
		for parent := parentOf[current]; parent != 0; current, parent = parent, parentOf[parent] {
			if visitedBy[parent] == walk {
				parentOf[current] = 0
				articles[indexOf[current]].parentID = 0
				break
			}
			visitedBy[parent] = walk
		}
	}
}

// filterVisibleArticles returns articles that should be shown based on expansion state
func (s *NewsScreen) filterVisibleArticles(articles []newsArticleItem) []newsArticleItem {
	var visible []newsArticleItem

	// Build article lookup and children map
	articleMap := make(map[uint32]newsArticleItem)
	childrenMap := make(map[uint32][]newsArticleItem)

	for _, art := range articles {
		articleMap[art.id] = art
		if art.parentID != 0 {
			childrenMap[art.parentID] = append(childrenMap[art.parentID], art)
		}
	}

	// Recursively add article and its visible children, drawing thread
	// connectors for replies.
	var addArticleAndChildren func(art newsArticleItem, ancestorsLast []bool, siblings, index int)
	addArticleAndChildren = func(art newsArticleItem, ancestorsLast []bool, siblings, index int) {
		if art.parentID != 0 {
			art.branch = threadBranch(ancestorsLast, siblings, index)
			art.trunk = threadTrunk(append(append([]bool{}, ancestorsLast...), index == siblings-1))
		}
		visible = append(visible, art)

		// If this article is expanded, add its children
		if s.expandedArticles[art.id] {
			children := childrenMap[art.id]
			var childAncestors []bool
			if art.parentID != 0 {
				childAncestors = append(append([]bool{}, ancestorsLast...), index == siblings-1)
			}
			for i, child := range children {
				addArticleAndChildren(child, childAncestors, len(children), i)
			}
		}
	}

	// Start with root articles (in original order)
	for _, art := range articles {
		if art.parentID == 0 {
			addArticleAndChildren(art, nil, 0, 0)
		}
	}

	return visible
}

// refreshArticleList rebuilds the news list with current visibility state
func (s *NewsScreen) refreshArticleList() {
	visibleArticles := s.filterVisibleArticles(s.allArticles)

	var items []list.Item

	for _, art := range visibleArticles {
		art.isExpanded = s.expandedArticles[art.id]
		items = append(items, art)
	}

	currentIndex := s.list.Index()
	s.list.SetItems(items)

	if currentIndex >= len(items) {
		currentIndex = len(items) - 1
	}
	if currentIndex >= 0 {
		s.list.Select(currentIndex)
	}
}

// newNewsBundleDelegate creates a delegate for browsing bundles/categories
func newNewsBundleDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.Styles = style.ListItemStyles

	d.ShortHelpFunc = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(
				key.WithKeys("enter"),
				key.WithHelp("enter", "select"),
			),
			key.NewBinding(
				key.WithKeys("ctrl+b"),
				key.WithHelp("ctrl+b", "new bundle"),
			),
			key.NewBinding(
				key.WithKeys("ctrl+c"),
				key.WithHelp("ctrl+c", "new category"),
			),
			key.NewBinding(
				key.WithKeys("esc"),
				key.WithHelp("esc", "back"),
			),
		}
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{
			{
				key.NewBinding(
					key.WithKeys("enter"),
					key.WithHelp("enter", "select"),
				),
				key.NewBinding(
					key.WithKeys("^B"),
					key.WithHelp("^B", "new bundle"),
				),
				key.NewBinding(
					key.WithKeys("^C"),
					key.WithHelp("^C", "new category"),
				),
				key.NewBinding(
					key.WithKeys("esc"),
					key.WithHelp("esc", "back"),
				),
			},
		}
	}

	return d
}

// newNewsArticleDelegate creates a delegate for viewing articles in a category
func newNewsArticleDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.Styles = style.ListItemStyles

	d.ShortHelpFunc = func() []key.Binding {
		return []key.Binding{
			key.NewBinding(
				key.WithKeys("enter"),
				key.WithHelp("enter", "select"),
			),
			key.NewBinding(
				key.WithKeys("space"),
				key.WithHelp("space", "expand/collapse"),
			),
			key.NewBinding(
				key.WithKeys("ctrl+p"),
				key.WithHelp("ctrl+p", "new article"),
			),
			key.NewBinding(
				key.WithKeys("ctrl+r"),
				key.WithHelp("ctrl+r", "reply"),
			),
			key.NewBinding(
				key.WithKeys("esc"),
				key.WithHelp("esc", "back"),
			),
		}
	}

	d.FullHelpFunc = func() [][]key.Binding {
		return [][]key.Binding{
			{
				key.NewBinding(
					key.WithKeys("enter"),
					key.WithHelp("enter", "select"),
				),
				key.NewBinding(
					key.WithKeys("space"),
					key.WithHelp("space", "expand/collapse"),
				),
				key.NewBinding(
					key.WithKeys("^P"),
					key.WithHelp("^P", "new article"),
				),
				key.NewBinding(
					key.WithKeys("^R"),
					key.WithHelp("^R", "reply"),
				),
				key.NewBinding(
					key.WithKeys("esc"),
					key.WithHelp("esc", "back"),
				),
			},
		}
	}

	return d
}

// restyle takes on the current theme after it changes.
func (s *NewsScreen) restyle() {
	if s.isViewingCategory {
		s.list.SetDelegate(newNewsArticleDelegate())
	} else {
		s.list.SetDelegate(newNewsBundleDelegate())
	}
	style.StyleList(&s.list)
}
