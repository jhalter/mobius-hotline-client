package internal

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	ltree "charm.land/lipgloss/v2/tree"
	"github.com/charmbracelet/x/ansi"
	"github.com/jhalter/hotline"
	"github.com/jhalter/mobius-hotline-client/internal/style"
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
	name     string // in the server's own bytes, which it is asked for by
	isBundle bool   // true = bundle (container), false = category (contains articles)
}

func (i newsItem) FilterValue() string { return i.label() }

// label is the name as text to show.
func (i newsItem) label() string { return hotlineText([]byte(i.name)) }

// Cells renders the item as a row of the news table: its name, after an
// emoji for its kind, and the kind. Bundle names are bold, like folders in
// the files table.
func (i newsItem) Cells() []string {
	switch {
	case i.name == "<- Back":
		return []string{i.name, ""}
	case i.isBundle:
		return []string{"📦 " + lipgloss.NewStyle().Bold(true).Render(i.label()), "Bundle"}
	}
	return []string{"📰 " + i.label(), "Category"}
}

// newsArticleItem represents an article in a category
type newsArticleItem struct {
	id          uint32
	title       string
	poster      string
	date        hotline.NewsTime
	parentID    uint32 // Parent article ID (0 = root)
	depth       int    // Nesting level
	isExpanded  bool   // Are children shown?
	hasChildren bool   // Has replies?
	branch      string // Thread connector drawn before the title
}

func (i newsArticleItem) FilterValue() string { return i.title }

// subject is the article's title after its thread connector and an
// indicator of whether its replies are shown.
func (i newsArticleItem) subject() string {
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

// Cells renders the article as a row of the articles table: its subject,
// poster and date.
func (i newsArticleItem) Cells() []string {
	return []string{i.subject(), i.poster, i.date.Time().Format(newsDateLayout)}
}

// newsDateLayout is how the articles table shows when an article was posted.
const newsDateLayout = "Jan 2, 2006 15:04"

// NewsScreen is a self-contained BubbleTea model for browsing threaded news
type NewsScreen struct {
	panelState
	parentRefused bool // the server refused to list the level above

	list          list.Model
	width, height int

	// News state
	newsPath          []string             // Track current location in news hierarchy
	isViewingCategory bool                 // true = viewing category (articles), false = viewing bundle/root
	access            hotline.AccessBitmap // what the account may do
	allArticles       []newsArticleItem    // Complete article set
	expandedArticles  map[uint32]bool      // Track expanded state
}

// NewNewsScreen creates a new news screen
func NewNewsScreen(m *Model) *NewsScreen {
	screen := &NewsScreen{
		width:            m.width,
		height:           m.sessionScreenHeight(),
		newsPath:         []string{},
		expandedArticles: make(map[uint32]bool),
		allArticles:      []newsArticleItem{},
	}
	screen.list = screen.newList(nil)
	return screen
}

// newList makes the list for the screen's current view: the bundles and
// categories, or a category's articles. Like the files table, its column
// header takes the place of the title and status bar.
func (s *NewsScreen) newList(items []list.Item) list.Model {
	listWidth, listHeight := s.listSize(s.width, s.height)
	l := list.New(items, s.delegate(), listWidth, listHeight)
	style.StyleList(&l)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetFilteringEnabled(!s.isViewingCategory)
	l.SetShowHelp(true)
	l.DisableQuitKeybindings()
	return l
}

// listSize is the size of the list on a screen of the given size. A list
// that can be filtered keeps a row under the column header for the filter;
// the articles, which can't be, leave that row blank instead, so both tables
// line up with the files table.
func (s *NewsScreen) listSize(width, height int) (int, int) {
	w, h := tableListSize(width, height)
	if s.isViewingCategory {
		h = max(h-1, 0)
	}
	return w, h
}

// delegate draws the table for the screen's current view.
func (s *NewsScreen) delegate() columnDelegate {
	if s.isViewingCategory {
		return newNewsArticleDelegate(s.access)
	}
	return newNewsBundleDelegate(s.access)
}

// SetUserAccess offers only what the account may do.
func (s *NewsScreen) SetUserAccess(access hotline.AccessBitmap) {
	s.access = access
	s.parentRefused = false // the server may allow it now
	s.list.SetDelegate(s.delegate())
}

// SetCategories initializes the screen with news categories
func (s *NewsScreen) SetCategories(categories []newsItem) {
	var items []list.Item
	for _, cat := range categories {
		items = append(items, cat)
	}

	s.isViewingCategory = false
	s.list = s.newList(items)
	s.fill()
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

	s.isViewingCategory = true
	s.list = s.newList(items)
	s.fill()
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
	if listOwnsKey(s.list, msg) {
		var cmd tea.Cmd
		s.list, cmd = s.list.Update(msg)
		return s, cmd
	}
	switch msg.String() {
	case "esc":
		// If we have a path, go back one level in the hierarchy
		if len(s.newsPath) > 0 {
			return s, s.openParent()
		}

		// At root - close the news modal
		s.isViewingCategory = false
		return s, func() tea.Msg { return NewsCancelledMsg{} }

	case "ctrl+p":
		// Only allow posting when viewing a category (not bundles/root)
		if s.isViewingCategory && s.access.IsSet(hotline.AccessNewsPostArt) {
			parentID := uint32(0)
			return s, func() tea.Msg {
				return NewsPostArticleMsg{Subject: "", ParentID: parentID}
			}
		}
		return s, nil

	case "ctrl+r":
		if article, ok := s.list.SelectedItem().(newsArticleItem); ok && s.access.IsSet(hotline.AccessNewsPostArt) {
			return s, func() tea.Msg {
				return NewsPostArticleMsg{Subject: replySubject(article.title), ParentID: article.id}
			}
		}
		return s, nil

	case "ctrl+b":
		// Only allow creating bundles when viewing bundle/root (not categories)
		if !s.isViewingCategory && s.access.IsSet(hotline.AccessNewsCreateFldr) {
			return s, func() tea.Msg { return NewsCreateBundleMsg{} }
		}
		return s, nil

	case "ctrl+c":
		// Only allow creating categories when viewing bundle/root (not articles)
		if !s.isViewingCategory && s.access.IsSet(hotline.AccessNewsCreateCat) {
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
				return s, s.openParent()
			}

			// Ask for the bundle or category. The screen moves there when
			// the server answers, so a refusal leaves it where it is.
			pathCopy := append(slices.Clone(s.newsPath), item.name)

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

// openParent asks for the bundle above the current location.
func (s *NewsScreen) openParent() tea.Cmd {
	path := slices.Clone(s.newsPath[:max(len(s.newsPath)-1, 0)])
	return func() tea.Msg { return NewsNavigateToBundleMsg{Path: path} }
}

// View implements ScreenModel
func (s *NewsScreen) View() tea.View {
	parts := []string{s.delegate().Header(s.list.Width())}
	if s.isViewingCategory {
		parts = append(parts, "") // where a filter would go; see listSize
	}
	content := lipgloss.JoinVertical(lipgloss.Left, append(parts, s.body(s.list.View(), "esc back"))...)
	return tea.NewView(style.RenderSubscreen(s.width, s.height, s.loadingTitle(s.title()), content))
}

// title is the panel's title: where the user is in the news, as a
// breadcrumb. A path too long for the window keeps its end, which says
// where the user is, and loses its middle.
func (s *NewsScreen) title() string {
	title := "News"
	for _, name := range s.newsPath {
		title += " › " + hotlineText([]byte(name))
	}
	limit := max(s.width-12, 10)
	width := ansi.StringWidth(title)
	if width <= limit {
		return title
	}
	const head = "News › …"
	return head + ansi.TruncateLeft(title, width-(limit-ansi.StringWidth(head)), "")
}

// SetSize updates the screen dimensions
func (s *NewsScreen) SetSize(width, height int) {
	s.width = width
	s.height = height
	s.list.SetSize(s.listSize(width, height))
}

// GetPath returns the current news path
func (s *NewsScreen) GetPath() []string {
	return s.newsPath
}

// SetPath sets the current news path
func (s *NewsScreen) SetPath(path []string) {
	s.newsPath = path
	s.parentRefused = false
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

// newsBundleColumns are the columns of the bundles and categories table.
var newsBundleColumns = []listColumn{
	{Title: "Name"},
	{Title: "Kind", Width: 8},
}

// newNewsBundleDelegate draws the table of bundles and categories.
func newNewsBundleDelegate(access hotline.AccessBitmap) columnDelegate {
	return newColumnDelegate(newsBundleColumns, allowedKeys(
		allowedKey{"enter", "select", true},
		allowedKey{"ctrl+b", "new bundle", access.IsSet(hotline.AccessNewsCreateFldr)},
		allowedKey{"ctrl+c", "new category", access.IsSet(hotline.AccessNewsCreateCat)},
		allowedKey{"esc", "back", true},
	)...)
}

// allowedKey is a key for the help to list if the account may use it.
type allowedKey struct {
	key, help string
	allowed   bool
}

func allowedKeys(keys ...allowedKey) []key.Binding {
	var bindings []key.Binding
	for _, k := range keys {
		if k.allowed {
			bindings = append(bindings, key.NewBinding(key.WithKeys(k.key), key.WithHelp(k.key, k.help)))
		}
	}
	return bindings
}

// newsArticleColumns are the columns of a category's articles table.
var newsArticleColumns = []listColumn{
	{Title: "Subject"},
	{Title: "Poster", Width: 16},
	{Title: "Posted", Width: len(newsDateLayout) + 1},
}

// newNewsArticleDelegate draws the table of a category's articles.
func newNewsArticleDelegate(access hotline.AccessBitmap) columnDelegate {
	canPost := access.IsSet(hotline.AccessNewsPostArt)
	return newColumnDelegate(newsArticleColumns, allowedKeys(
		allowedKey{"enter", "select", true},
		allowedKey{"space", "expand/collapse", true},
		allowedKey{"ctrl+p", "new article", canPost},
		allowedKey{"ctrl+r", "reply", canPost},
		allowedKey{"esc", "back", true},
	)...)
}

// restyle takes on the current theme after it changes.
func (s *NewsScreen) restyle() {
	s.list.SetDelegate(s.delegate())
	style.StyleList(&s.list)
}
