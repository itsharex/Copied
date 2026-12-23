package main

import (
	"os"
	"runtime"

	"github.com/egoist/mygo"
)

var iconPushpin = svg(`<path d="M9 3h6l-1 7 4 4H6l4-4z"/><path d="M12 14v7"/>`)

// togglePinned keeps the panel showing as the user works in other apps and
// pastes from it, or lets it hide again. Escape and its shortcut hide it
// either way.
func (a *app) togglePinned() {
	a.settings.PanelPinned = !a.settings.PanelPinned
	a.saveSettings()
	a.followTarget()
	if !a.editing() {
		a.input.Focus()
	}
}

// followTarget has the pinned panel paste into the app the user was in last,
// rather than the one it showed over.
func (a *app) followTarget() {
	if !a.settings.PanelPinned {
		return
	}
	followFront(func(front uintptr) {
		if a.settings.PanelPinned && a.panel != nil && !a.panel.IsDestroyed() && a.panel.IsVisible() {
			a.target = front
		}
	})
}

// pasteTarget is the app that pastes from the panel go to.
func (a *app) pasteTarget() uintptr {
	if a.settings.PanelPinned && runtime.GOOS == "darwin" {
		// The panel has the keyboard without its app being in front.
		if front := frontWindow(); front != 0 && front != uintptr(os.Getpid()) {
			return front
		}
	}
	return a.target
}

// clipsUsed ends a use of clips: the panel hides or, pinned, lists them in
// their new order.
func (a *app) clipsUsed() {
	if a.settings.PanelPinned {
		a.panel.Update(a.relist)
	} else {
		a.panel.Hide()
	}
}

// relist lists the clips again while the panel shows. The chosen clip stays
// chosen as others come before it, but for the newest, which gives way to a
// newer one unless it is being edited.
func (a *app) relist() {
	if a.chosen <= 0 && !a.editing() || a.chosen >= len(a.clips) {
		a.reload()
		return
	}
	a.reloadChoosing(a.clips[a.chosen].ID, false)
}

// stepAside takes the pinned panel away during a paste on macOS, where it
// would get the keys itself, and returns it to show again, or nil.
func (a *app) stepAside() *mygo.Window {
	panel := a.panel
	if runtime.GOOS != "darwin" || !a.settings.PanelPinned || panel == nil || panel.IsDestroyed() || !panel.IsVisible() {
		return nil
	}
	a.aside = true // it only seems to hide
	panel.Hide()
	a.aside = false
	return panel
}

// pinnedAfterPaste shows the pinned panel again, should it have stepped
// aside, and lists the clips in their new order.
func (a *app) pinnedAfterPaste(aside *mygo.Window) {
	if a.quitting || a.panel == nil || a.panel.IsDestroyed() {
		return
	}
	if aside == a.panel {
		aside.ShowInactive()
	}
	if a.settings.PanelPinned && a.panel.IsVisible() {
		a.panel.Update(a.relist)
	}
}
