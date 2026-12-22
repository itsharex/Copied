package main

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	panelDragStart = 4  // DIPs the pointer moves before the panel follows it
	panelSnap      = 14 // DIPs from the middle of the display that draw the panel there
)

// panelDrag is the pointer moving the panel, by any part of it that does
// nothing else when pressed.
type panelDrag struct {
	pressed bool
	moved   bool
	cursor  mygo.Point     // where the pointer pressed, on the screen
	from    mygo.Rectangle // where the panel was then
	to      mygo.Rectangle // where it is now
	centerX bool           // it snapped to the middle, across
	centerY bool           // and down
}

// placeAt is where something of a size starts within an area, from its
// place there: -1 at the area's start, 0 in its middle, 1 at its end.
func placeAt(start, length, size int, place float64) int {
	free := float64(length-size) / 2
	return start + int(math.Round(free+free*max(-1, min(place, 1))))
}

// placeOf is the place, for placeAt, of something of a size that starts at pos.
func placeOf(start, length, size, pos int) float64 {
	free := float64(length-size) / 2
	if free <= 0 {
		return 0
	}
	return max(-1, min((float64(pos-start)-free)/free, 1))
}

// snapToCenter draws pos to the middle of an area when it is near.
func snapToCenter(start, length, size, pos int) (int, bool) {
	center := placeAt(start, length, size, 0)
	if d := pos - center; d < -panelSnap || d > panelSnap {
		return pos, false
	}
	return center, true
}

// dragPanel moves the panel with the pointer pressing body, which gets only
// the presses nothing inside it takes: not those of rows, buttons and text
// to select. Lines through the panel show when it is centered.
func (a *app) dragPanel(c *ui.Context, body ui.Element, t *ui.Theme) {
	if a.panel == nil {
		return
	}
	d := &a.panelDrag
	if _, _, pressed := body.Dragged(); !pressed {
		if d.moved && !a.editing() {
			a.input.Focus() // the press took it from the search field
		}
		a.endPanelDrag()
		return
	}
	// The panel moves under the pointer, so only the screen tells how far.
	cursor := mygo.Screen.CursorScreenPoint()
	if !d.pressed {
		from := a.panel.Bounds()
		*d = panelDrag{pressed: true, cursor: cursor, from: from, to: from}
		return
	}
	dx, dy := cursor.X-d.cursor.X, cursor.Y-d.cursor.Y
	if !d.moved && dx*dx+dy*dy < panelDragStart*panelDragStart {
		return
	}
	d.moved = true
	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	to := d.from
	to.X, d.centerX = snapToCenter(area.X, area.Width, to.Width, d.from.X+dx)
	to.Y, d.centerY = snapToCenter(area.Y, area.Height, to.Height, d.from.Y+dy)
	if to != d.to {
		d.to = to
		panel := a.panel
		panel.Update(func() { panel.SetBounds(to) }) // once this frame is built
	}

	body.Cursor(ui.CursorGrabbing)
	centerX, centerY, ink := d.centerX, d.centerY, t.Accent.Alpha(0.8)
	body.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if centerX {
			p.Line(r.X+r.W/2, r.Y, r.X+r.W/2, r.Y+r.H, 1, ink)
		}
		if centerY {
			p.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 1, ink)
		}
	})
}

// endPanelDrag ends a drag of the panel, if there is one, and keeps where
// it left the panel for the next time it shows.
func (a *app) endPanelDrag() {
	d := a.panelDrag
	a.panelDrag = panelDrag{}
	if !d.moved {
		return
	}
	area := mygo.Screen.DisplayMatching(d.to).WorkArea
	a.settings.PanelX, a.settings.PanelY = 0, 0
	if !d.centerX {
		a.settings.PanelX = placeOf(area.X, area.Width, d.to.Width, d.to.X)
	}
	if !d.centerY {
		a.settings.PanelY = placeOf(area.Y, area.Height, d.to.Height, d.to.Y)
	}
	a.saveSettings()
}
