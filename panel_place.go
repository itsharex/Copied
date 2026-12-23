package main

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	panelDragStart = 4  // DIPs the pointer moves before the panel follows it
	panelSnap      = 24 // DIPs from the middle of the display where the panel starts to be drawn there
)

// panelDrag is the pointer moving the panel, by any part of it that does
// nothing else when pressed.
type panelDrag struct {
	pressed bool
	moved   bool
	cursor  mygo.Point     // where the pointer pressed, on the screen
	from    mygo.Rectangle // where the panel was then
	to      mygo.Rectangle // where it is now, unless the system moves it
}

// panelCenter tells in which directions the panel being moved is in the
// middle of the display.
type panelCenter struct{ x, y bool }

// placeAt is where something of a size starts within an area, from its
// place there: -1 at the area's start, 0 in its middle, 1 at its end.
func placeAt(start, length, size int, place float64) int {
	free := float64(length-size) / 2
	return start + int(math.Round(free+free*max(-1, min(place, 1))))
}

// placeOf is the place, for placeAt, of something of a size that starts at
// pos. A DIP beside the middle, as pixels round to, is the middle.
func placeOf(start, length, size, pos int) float64 {
	free := float64(length-size) / 2
	off := float64(pos-start) - free
	if free <= 0 || math.Abs(off) <= 1 {
		return 0
	}
	return max(-1, min(off/free, 1))
}

// snapToCenter draws pos to the middle of an area when it is near: the more
// the nearer, and all the way within a quarter of near. Nowhere does it
// jump, as something dragged along the middle would shake.
func snapToCenter(start, length, size, pos, near int) (int, bool) {
	center := placeAt(start, length, size, 0)
	d := pos - center
	dist, hold := max(d, -d), near/4
	if dist >= near {
		return pos, false
	}
	if dist <= hold {
		return center, true
	}
	dist = (dist - hold) * near / (near - hold)
	if d < 0 {
		dist = -dist
	}
	return center + dist, false
}

// dragPanel moves the panel with the pointer pressing body, which gets only
// the presses nothing inside it takes: not those of rows, buttons and text
// to select. Lines through the panel show when it is centered.
func (a *app) dragPanel(c *ui.Context, body ui.Element, t *ui.Theme) {
	if a.panel == nil {
		return
	}
	ink := t.Accent.Alpha(0.8)
	body.DrawOver(func(p *ui.Painter, r ui.Rect) {
		if a.panelCenter.x {
			p.Line(r.X+r.W/2, r.Y, r.X+r.W/2, r.Y+r.H, 1, ink)
		}
		if a.panelCenter.y {
			p.Line(r.X, r.Y+r.H/2, r.X+r.W, r.Y+r.H/2, 1, ink)
		}
	})
	d := &a.panelDrag
	if _, _, pressed := body.Dragged(); !pressed {
		a.endPanelDrag()
		return
	}
	if d.moved && systemMovesPanel {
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
	panel := a.panel
	if systemMovesPanel {
		// Once this frame is built: it ends the press.
		panel.Update(func() { a.startSystemMove(panel) })
		return
	}

	area := mygo.Screen.DisplayNearestPoint(cursor).WorkArea
	to, center := d.from, panelCenter{}
	to.X, center.x = snapToCenter(area.X, area.Width, to.Width, d.from.X+dx, panelSnap)
	to.Y, center.y = snapToCenter(area.Y, area.Height, to.Height, d.from.Y+dy, panelSnap)
	a.panelCenter = center
	if to != d.to {
		d.to, a.panelTo = to, to
		// Once this frame is built, and without building another: whichever
		// of these runs last moves it to the latest place.
		go mygo.RunOnMain(func() { panel.SetBounds(a.panelTo) })
	}
	body.Cursor(ui.CursorGrabbing)
}

// startSystemMove hands the drag to the system, which moves the panel
// smoothly, without the panel drawing anything but the lines.
func (a *app) startSystemMove(panel *mygo.Window) {
	if a.panel != panel || panel.IsDestroyed() || !panel.IsVisible() {
		return
	}
	movePanel(panel.NativeHandle(), func(center panelCenter) {
		if a.panelCenter != center {
			a.panelCenter = center
			panel.Invalidate()
		}
	}, func() {
		if a.panel == panel && !panel.IsDestroyed() {
			a.panelDropped(panel.Bounds())
		}
		a.panelCenter = panelCenter{}
	})
}

// endPanelDrag ends the press that may have dragged the panel. What the
// system moves, it tells the end of itself.
func (a *app) endPanelDrag() {
	d := a.panelDrag
	a.panelDrag = panelDrag{}
	if d.moved && !systemMovesPanel {
		a.panelDropped(d.to)
	}
}

// panelDropped keeps where a drag left the panel for the next time it shows.
func (a *app) panelDropped(at mygo.Rectangle) {
	a.panelCenter = panelCenter{}
	if a.listOnly() {
		at = a.listWithin(at)
		a.listAt = at
	}
	area := mygo.Screen.DisplayMatching(at).WorkArea
	place := panelPlace{placeOf(area.X, area.Width, at.Width, at.X), placeOf(area.Y, area.Height, at.Height, at.Y)}
	if a.listOnly() {
		a.settings.ListPlace = &place
	} else {
		a.settings.PanelX, a.settings.PanelY = place.X, place.Y
	}
	a.saveSettings()
	if !a.editing() {
		a.input.Focus() // the press took it from the search field
	}
	a.panel.Invalidate()
}
