package internal

import (
	"image"
	"image/color"

	tea "charm.land/bubbletea/v2"
	"github.com/jhalter/mobius-hotline-client/internal/style"
	"github.com/jhalter/mobius-hotline-client/internal/usericon"
)

// The original client's icons are 16 pixels tall, which is about one row of
// text, and 16 or 32 wide. It kept the icons for users and for files in one
// set.
//
// Cells are often a little narrower than half their height, such as 7×16, so
// two columns are too narrow for an icon at its own size, and shrinking pixel
// art blurs it. These leave enough room to keep it at a whole multiple.
const (
	iconCols     = 3 // columns of an icon beside a line of text
	wideIconCols = 5 // columns of a wide one
)

const (
	awayIconOpacity     = 0.5  // the original client also dimmed those who are away
	backdropIconOpacity = 0.35 // icons on a screen beneath a dialog
)

// iconSpec is what sets one drawing of an icon apart from another.
type iconSpec struct {
	id         int
	size       image.Point // in pixels
	background color.Color // the theme's color behind it
	opacity    float64
}

// iconPicture is a drawing of an icon. It keeps its spec so that the same
// icon can be drawn another way, such as dimmed behind a dialog.
type iconPicture struct {
	*image.NRGBA
	spec iconSpec
}

// iconPictures caches drawings of icons. Bubble Tea sends a picture to the
// terminal again when its value changes, so the same drawing must stay the
// same value from one view to the next.
type iconPictures struct {
	cell     image.Point // the cell size the drawings were made for
	pictures map[iconSpec]*iconPicture
}

func (p *iconPictures) get(spec iconSpec) *iconPicture {
	if picture, ok := p.pictures[spec]; ok {
		return picture
	}
	picture := &iconPicture{
		NRGBA: userIcon(spec.id).Draw(spec.size, usericon.Style{Background: spec.background, Opacity: spec.opacity}),
		spec:  spec,
	}
	if p.pictures == nil {
		p.pictures = make(map[iconSpec]*iconPicture)
	}
	p.pictures[spec] = picture
	return picture
}

// userIcon is the icon to show for an icon ID. IDs that are not in the
// original set, which other clients let people use, show as the default icon.
func userIcon(id int) usericon.Icon {
	icon, ok := usericon.Lookup(id)
	if !ok {
		icon, _ = usericon.Lookup(usericon.DefaultID)
	}
	return icon
}

// userIconCols is the columns an icon takes beside a line of text.
func userIconCols(id int) int {
	if userIcon(id).Wide() {
		return wideIconCols
	}
	return iconCols
}

// iconImage is an icon drawn to fill cols×rows cells, for a view to
// place.
func (m *Model) iconImage(id, cols, rows int, opacity float64) tea.Image {
	cell := image.Pt(m.imageCells.CellWidth, m.imageCells.CellHeight)
	if cell.X <= 0 || cell.Y <= 0 {
		cell = image.Pt(10, 20) // Bubble Tea's own default
	}
	if m.icons.cell != cell {
		// The font size changed; none of the old drawings fit any more.
		m.icons = iconPictures{cell: cell}
	}
	return tea.Image{
		Image: m.icons.get(iconSpec{
			id:         id,
			size:       image.Pt(cols*cell.X, rows*cell.Y),
			background: style.CurrentTheme.BackgroundPanel,
			opacity:    opacity,
		}),
		Width:  cols,
		Height: rows,
	}
}

// dimIcons splits the pictures of a screen that is dimmed beneath a dialog or
// panel into its icons, faded to match, and the others as they were.
func (m *Model) dimIcons(images []tea.Image) (icons, others []tea.Image) {
	for _, img := range images {
		picture, ok := img.Image.(*iconPicture)
		if !ok {
			others = append(others, img)
			continue
		}
		spec := picture.spec
		spec.opacity *= backdropIconOpacity
		img.Image = m.icons.get(spec)
		icons = append(icons, img)
	}
	return icons, others
}
