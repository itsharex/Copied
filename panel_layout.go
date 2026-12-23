package main

import (
	"copied/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// layoutList is the panel with the list alone. The default, empty, has the
// preview beside it.
const layoutList = "list"

// listPanelWidth is the width of the panel with the list alone, in DIPs: the
// list and the space at its sides.
const listPanelWidth = listWidth + 2*22

var iconLayout = svg(`<rect x="3" y="4" width="18" height="16" rx="3"/><path d="M13 4v16"/>`)

func (a *app) listOnly() bool { return a.settings.Layout == layoutList }

// wantsNarrow reports whether the panel needs room for the list alone. The
// preview, the settings and the picture viewer widen it while they show.
func (a *app) wantsNarrow() bool {
	return a.listOnly() && !a.peeking && !a.settingsOpen && !a.preview.viewing && !a.editing()
}

// listAlone reports whether the panel, as wide as it is in the frame being
// built, shows the list alone.
func (a *app) listAlone(c *ui.Context) bool {
	width, _ := c.Size()
	return a.listOnly() && width < listPanelWidth+40
}

// panelSize is the size of the panel on a display with a work area.
func panelSize(area mygo.Rectangle, narrow bool) (width, height int) {
	width = panelWidth
	if narrow {
		width = listPanelWidth
	}
	return min(width, area.Width-2*panelMargin), min(panelHeight, area.Height-2*panelMargin)
}

// panelBounds is where the panel shows on a display with a work area:
// centered, or where it was dragged to.
func (a *app) panelBounds(area mygo.Rectangle) mygo.Rectangle {
	width, height := panelSize(area, a.panelNarrow)
	return mygo.Rectangle{
		X:      placeAt(area.X, area.Width, width, a.settings.PanelX),
		Y:      placeAt(area.Y, area.Height, height, a.settings.PanelY),
		Width:  width,
		Height: height,
	}
}

// toggleLayout shows the preview beside the list, or the list alone.
func (a *app) toggleLayout() {
	if a.listOnly() {
		a.settings.Layout = ""
	} else {
		a.settings.Layout = layoutList
	}
	a.saveSettings()
	a.peeking = false
	a.panelNarrow, a.panelShift = a.wantsNarrow(), 0
	if panel := a.panel; panel != nil {
		panel.Update(func() {
			if a.panel == panel && !panel.IsDestroyed() {
				panel.SetBounds(a.panelBounds(mygo.Screen.DisplayMatching(panel.Bounds()).WorkArea))
			}
		})
	}
}

// syncPanelWidth widens or narrows the panel, once the frame is built, as
// what it shows needs.
func (a *app) syncPanelWidth() {
	narrow := a.wantsNarrow()
	if narrow == a.panelNarrow {
		return
	}
	a.panelNarrow = narrow
	if panel := a.panel; panel != nil {
		panel.Update(func() { a.fitPanel(panel) })
	}
}

// fitPanel gives the panel its width. The list stays in place, unless the
// display has no room beside it: the panel then moves aside, and back as it
// narrows again.
func (a *app) fitPanel(panel *mygo.Window) {
	if a.panel != panel || panel.IsDestroyed() || !panel.IsVisible() {
		return
	}
	bounds := panel.Bounds()
	area := mygo.Screen.DisplayMatching(bounds).WorkArea
	x := bounds.X
	bounds.Width, _ = panelSize(area, a.panelNarrow)
	if a.panelNarrow {
		bounds.X = max(area.X, min(x+a.panelShift, area.X+area.Width-bounds.Width))
		a.panelShift = 0
	} else {
		bounds.X = max(area.X+panelMargin, min(x, area.X+area.Width-panelMargin-bounds.Width))
		a.panelShift = x - bounds.X
	}
	panel.SetBounds(bounds)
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
	pin, layout := tx.PinPanel(), tx.HidePreview()
	if a.settings.PanelPinned {
		pin = tx.UnpinPanel()
	}
	if a.listOnly() {
		layout = tx.ShowPreview()
	}
	ui.Row(c).Shrink(0).Gap(2).AlignItems(ui.Center).Children(func() {
		if panelTool(c, "pin-panel", iconPushpin, pin, a.settings.PanelPinned).Clicked() {
			a.togglePinned()
		}
		if panelTool(c, "panel-layout", iconLayout, layout, false).Clicked() {
			a.toggleLayout()
			if !a.editing() {
				a.input.Focus()
			}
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
	hint([]string{"space"}, tx.Preview())
	if len(a.stack) == 0 { // its status takes the room
		hint([]string{"esc"}, escape)
	}
}
