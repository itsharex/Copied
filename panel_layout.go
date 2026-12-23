package main

import (
	"time"

	"copied/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// layoutList is the panel with the list alone. The default, empty, has the
// preview beside it.
const layoutList = "list"

const (
	// listPanelWidth is the width of the panel with the list alone, in DIPs:
	// the list and the space at its sides.
	listPanelWidth = listWidth + 2*22
	// besideWidth is what the preview shown beside it adds.
	besideWidth = 460
	// besideSlide is how far that preview slides, out from the list in
	// besideOpens and back in besideCloses.
	besideSlide  = 72
	besideOpens  = 280 * time.Millisecond
	besideCloses = 160 * time.Millisecond
)

var iconLayout = svg(`<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M13 4v16"/>`)

// panelPlace is where a panel was dragged to on its display: from -1, at the
// left or the top, through 0, centered, to 1.
type panelPlace struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func (a *app) listOnly() bool { return a.settings.Layout == layoutList }

// wantsNarrow reports whether the panel needs room for the list alone. The
// preview, the settings and the picture viewer widen it while they show.
func (a *app) wantsNarrow() bool {
	return a.listOnly() && !a.peeking && !a.settingsOpen && !a.preview.viewing && !a.editing()
}

// columnWidth is the width of the header, the list and the footer: the
// panel's, but for the preview shown beside the list alone.
func (a *app) columnWidth(c *ui.Context) float32 {
	width, _ := c.Size()
	if a.listOnly() {
		return min(width, listPanelWidth)
	}
	return width
}

// panelBounds is where the panel shows on a display with a work area:
// centered, or where it was dragged to. The list alone has a place of its
// own, first at the right edge.
func (a *app) panelBounds(area mygo.Rectangle) mygo.Rectangle {
	width, height := panelWidth, min(panelHeight, area.Height-2*panelMargin)
	if a.listOnly() {
		width = listPanelWidth
	}
	width = min(width, area.Width-2*panelMargin)
	at := mygo.Rectangle{Width: width, Height: height}
	if !a.listOnly() {
		at.X = placeAt(area.X, area.Width, width, a.settings.PanelX)
		at.Y = placeAt(area.Y, area.Height, height, a.settings.PanelY)
		return at
	}
	if place := a.settings.ListPlace; place != nil {
		at.X = placeAt(area.X, area.Width, width, place.X)
		at.Y = placeAt(area.Y, area.Height, height, place.Y)
	} else {
		at.X = area.X + area.Width - panelMargin - width
		at.Y = placeAt(area.Y, area.Height, height, 0)
	}
	a.listAt = at
	return a.besideList(area)
}

// besideList is the bounds of the panel around the list alone, with room for
// the preview at its side unless the panel is narrow: at its left, or at its
// right where only that has the room. The list stays in place when either
// has.
func (a *app) besideList(area mygo.Rectangle) mygo.Rectangle {
	at := a.listAt
	if a.panelNarrow {
		return at
	}
	at.Width = min(a.listAt.Width+besideWidth, area.Width-2*panelMargin)
	extra := at.Width - a.listAt.Width
	left, right := a.listAt.X-area.X, area.X+area.Width-a.listAt.X-a.listAt.Width
	if a.previewLeft = left >= extra || left >= right; a.previewLeft {
		at.X -= extra
	}
	at.X = max(area.X, min(at.X, area.X+area.Width-at.Width))
	return at
}

// listWithin is where the list alone is within the panel's bounds.
func (a *app) listWithin(at mygo.Rectangle) mygo.Rectangle {
	if a.panelNarrow {
		return at
	}
	width := min(listPanelWidth, at.Width)
	if a.previewLeft {
		at.X += at.Width - width
	}
	at.Width = width
	return at
}

// toggleLayout goes to the panel with the list alone, at the right edge of
// the display, or back to the one with the preview, where that was.
func (a *app) toggleLayout() {
	change := func() {
		if a.listOnly() {
			a.settings.Layout = ""
		} else {
			a.settings.Layout, a.settings.ListPlace = layoutList, nil
		}
		a.saveSettings()
		a.peeking = false
		a.panelNarrow = a.wantsNarrow()
		if !a.editing() {
			a.input.Focus()
		}
	}
	panel := a.panel
	if panel == nil {
		change()
		return
	}
	// Once this frame is built, so that none mixes the two.
	panel.Update(func() {
		if a.panel == panel && !panel.IsDestroyed() {
			area := mygo.Screen.DisplayMatching(panel.Bounds()).WorkArea
			change()
			panel.SetBounds(a.panelBounds(area))
		}
	})
}

// syncPanelWidth widens or narrows the panel, once the frame is built, as
// what it shows needs. It narrows once the preview slid back.
func (a *app) syncPanelWidth(c *ui.Context) {
	if a.wantsNarrow() && a.beside > 0 {
		c.Invalidate() // a button pressed in this frame may have closed it
		return
	}
	if panel := a.panel; panel != nil && a.wantsNarrow() != a.panelNarrow {
		panel.Update(func() { a.fitPanel(panel) })
	}
}

func (a *app) fitPanel(panel *mygo.Window) {
	narrow := a.wantsNarrow()
	if a.panel != panel || panel.IsDestroyed() || narrow == a.panelNarrow {
		return
	}
	a.panelNarrow = narrow
	if panel.IsVisible() {
		panel.SetBounds(a.besideList(mygo.Screen.DisplayMatching(a.listAt).WorkArea))
	}
}

// moveBeside moves the preview beside the list alone on, out or back, and
// draws frames until it is there. It keeps its own time: a Transition does
// not play in the frame that resizes the window, where the preview appears.
func (a *app) moveBeside(c *ui.Context, wide bool) {
	goal := float32(1)
	if a.wantsNarrow() {
		goal = 0
	}
	if !wide {
		a.beside, goal = 0, 0
	} else if c.Preferences().ReduceMotion {
		a.beside = goal
	}
	if a.beside == goal {
		a.besideTick = time.Time{}
		return
	}
	now := c.Now()
	if !a.besideTick.IsZero() { // else this frame starts it
		since := float32(now.Sub(a.besideTick))
		if goal == 1 {
			a.beside = min(a.beside+since/float32(besideOpens), 1)
		} else {
			a.beside = max(a.beside-since/float32(besideCloses), 0)
		}
	}
	a.besideTick = now
	c.Invalidate()
}

// listPanel is the panel with the list alone. The preview slides out from
// its side while the panel is wide, and leaves the rest as it is.
func (a *app) listPanel(c *ui.Context) {
	width, _ := c.Size()
	wide := width > listPanelWidth+40
	a.moveBeside(c, wide)
	var action func()
	preview := func() {
		slide := float32(besideSlide)
		beside := ui.Row(c.Key("beside-list")).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch)
		if a.previewLeft {
			beside.Padding(18, 0, 16, 22)
		} else {
			beside.Padding(18, 22, 16, 0)
			slide = -slide
		}
		beside.Children(func() {
			card := ui.Row(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch)
			if a.beside < 1 {
				beside.Clip() // it comes from behind the list's edge
				rest := (1 - a.beside) * (1 - a.beside) * (1 - a.beside)
				card.Translate(rest*slide, 0).Opacity(1 - rest)
			}
			card.Children(func() { action = a.detail(c) })
		})
	}
	ui.Row(c.Key("list-panel")).Grow(1).Basis(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		if wide && a.previewLeft {
			preview()
		}
		ui.Column(c.Key("list-column")).Width(a.columnWidth(c)).Shrink(0).Children(func() {
			a.header(c)
			a.content(c)
			a.footer(c)
		})
		if wide && !a.previewLeft {
			preview()
		}
	})
	if action != nil {
		action()
	}
}

// closeBeside puts the preview beside the list alone away.
func (a *app) closeBeside() {
	if a.editing() {
		a.finishEdit()
		if a.editing() {
			return // saving failed
		}
	}
	a.peeking = false
	a.input.Focus()
}

// takesSpace reports whether Space, with nothing searched for, shows more of
// the chosen clip rather than being typed.
func (a *app) takesSpace() bool {
	return a.listOnly() && len(a.clips) > 0 || a.choosingImage()
}

// openWithSpace shows the preview beside the list alone, until Escape, and
// the chosen picture over the whole panel where the preview shows already.
func (a *app) openWithSpace() {
	if a.listOnly() && !a.peeking {
		a.peeking = true
	} else if a.choosingImage() {
		a.preview.viewing = true
	}
}

// panelTools are the buttons of the header that pin the panel and choose its
// layout.
func (a *app) panelTools(c *ui.Context) {
	tx := locales.In(c.Locale())
	pin, layout := tx.PinPanel(), tx.CompactPanel()
	if a.settings.PanelPinned {
		pin = tx.UnpinPanel()
	}
	if a.listOnly() {
		layout = tx.FullPanel()
	}
	ui.Row(c).Shrink(0).Gap(2).AlignItems(ui.Center).Children(func() {
		if panelTool(c, "pin-panel", iconPushpin, pin, a.settings.PanelPinned).Clicked() {
			a.togglePinned()
		}
		if panelTool(c, "panel-layout", iconLayout, layout, false).Clicked() {
			a.toggleLayout()
		}
	})
}

// panelTool is one of them, in the accent while what it does is on.
func panelTool(c *ui.Context, key string, icon *ui.SVG, label string, on bool) ui.Element {
	t := c.Theme()
	// Not a button that takes the focus: Space would press it again.
	button := ui.Row(c.Key(key)).Size(28, 28).Shrink(0).Center().Radius(8).
		Cursor(ui.CursorPointer).Label(label).Tooltip(label)
	ink := t.TextMuted
	switch {
	case on:
		button.Background(t.Accent.Alpha(0.12))
		ink = t.Accent
	case button.Hovered():
		button.Background(t.SurfaceHover)
		ink = t.Text
	}
	return button.Transition(fadeMotion).Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(ink)
	})
}

// listHints are the footer's hints that fit under the list alone.
func (a *app) listHints(c *ui.Context, hint func(keys []string, label string)) {
	tx := locales.In(c.Locale())
	paste, escape := tx.Paste(), tx.Close()
	if len(a.picked) > 1 {
		paste, escape = tx.PasteAll(), tx.ClearSelection()
	}
	hint([]string{"↵"}, paste)
	if !a.peeking {
		hint([]string{"space"}, tx.Preview())
	} else {
		escape = tx.HidePreview()
		if a.choosingImage() {
			hint([]string{"space"}, tx.ViewImage())
		}
	}
	if len(a.stack) == 0 { // its status takes the room
		hint([]string{"esc"}, escape)
	}
}
