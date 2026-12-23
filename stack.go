package main

import (
	"log"
	"slices"
	"time"

	"copied/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// defaultStackShortcut pastes the next clip of the stack from any app. It is
// registered only while the stack holds clips, so it borrows the keys briefly.
const defaultStackShortcut = "CmdOrCtrl+Alt+V"

func (a *app) stackShortcut() string {
	if a.settings.StackShortcut != "" {
		return a.settings.StackShortcut
	}
	return defaultStackShortcut
}

var iconStack = svg(`<path d="m12 3 9 5-9 5-9-5 9-5z"/><path d="m3 13 9 5 9-5"/>`)

// stackOrder is a clip's place in the stack, from 1, or 0 when it is not in it.
func (a *app) stackOrder(id int64) int {
	return slices.Index(a.stack, id) + 1
}

// toggleStack adds a clip to the end of the stack, or takes it out.
func (a *app) toggleStack(i int) {
	if i < 0 || i >= len(a.clips) {
		return
	}
	if ids := a.batchIDs(i); ids != nil {
		for _, id := range ids {
			if !slices.Contains(a.stack, id) {
				a.stack = append(a.stack, id)
			}
		}
		a.syncStackShortcut()
		return
	}
	id := a.clips[i].ID
	if n := slices.Index(a.stack, id); n >= 0 {
		a.stack = slices.Delete(a.stack, n, n+1)
	} else {
		a.stack = append(a.stack, id)
	}
	a.syncStackShortcut()
}

func (a *app) clearStack() {
	a.stack = nil
	a.syncStackShortcut()
}

// pruneStack drops the clips that are no longer in the history.
func (a *app) pruneStack() {
	a.stack = slices.DeleteFunc(a.stack, func(id int64) bool { return !a.store.Has(id) })
	a.syncStackShortcut()
}

// syncStackShortcut holds the stack's shortcut while the stack has clips.
// Recording a panel shortcut lets it go, so the recorder sees those keys.
func (a *app) syncStackShortcut() {
	want := ""
	if len(a.stack) > 0 && !a.recording {
		want = a.stackShortcut()
	}
	if want == a.stackKeys {
		return
	}
	if a.stackKeys != "" {
		a.globalShortcuts().Unregister(a.stackKeys)
		a.stackKeys = ""
	}
	if want != "" {
		if err := a.globalShortcuts().Register(want, a.pasteNext); err != nil {
			log.Printf("shortcut %s: %v", want, err)
			return
		}
	}
	a.stackKeys = want
}

// pasteNext pastes the first clip of the stack into the app the user is
// in, and takes it off the stack.
func (a *app) pasteNext() {
	target := frontWindow()
	if a.panel != nil && a.panel.IsVisible() {
		target = a.pasteTarget()
		if !a.settings.PanelPinned {
			a.panel.Hide()
		}
	}
	for len(a.stack) > 0 {
		id := a.stack[0]
		a.stack = a.stack[1:]
		if a.store.Has(id) {
			write := func() bool { return a.copyClip(id, false) }
			a.queuePaste(pasteRequest{target: target, ids: []int64{id}, writes: []func() bool{write}})
			break
		}
	}
	a.syncStackShortcut()
}

// pasteGap lets the target app read the clipboard before the next write.
const pasteGap = 150 * time.Millisecond

type pasteRequest struct {
	target uintptr
	focus  func()  // when set, gives the keyboard to a place in the target first
	ids    []int64 // the clips to paste, whose files are looked for first
	writes []func() bool
	panel  *mygo.Window // when set, the panel hides after the first successful write, unless pinned
	epoch  uint64       // cancel a queued request if its panel session ended
	// restore puts back what the clipboard held, after the last paste.
	restore bool
}

// queuePaste serializes clipboard writes and paste events from the panel and
// the stack. The clipboard and panel callbacks run on the main thread.
func (a *app) queuePaste(p pasteRequest) {
	if a.pasteQueue == nil {
		a.pasteQueue = make(chan pasteRequest, 64)
		queue := a.pasteQueue
		go func() {
			for p := range queue {
				a.runPaste(p)
			}
		}()
	}
	select {
	case a.pasteQueue <- p:
	default: // never block the main thread, which the paster waits on
		log.Print("paste: too many pastes queued")
	}
}

func (a *app) runPaste(p pasteRequest) {
	a.lookBeforePaste(p.ids)
	started := false
	var saved *savedClipboard
	var aside *mygo.Window
	for _, write := range p.writes {
		var ok, canceled bool
		mygo.RunOnMain(func() {
			if a.quitting || (started && p.target != 0 && frontWindow() != p.target) ||
				(!started && p.panel != nil && p.epoch != a.panelEpoch) {
				canceled = true
				return
			}
			if p.restore && !started && saved == nil {
				saved = saveClipboard()
			}
			ok = write()
			if ok && saved != nil {
				saved.mark, _ = clipboardSeq()
			}
			if ok && !started {
				// Without an app to go to, the keys would come to the panel.
				if p.panel != nil && (!a.settings.PanelPinned || p.target == 0) {
					p.panel.Hide()
				}
				aside = a.stepAside()
			}
		})
		if canceled {
			break
		}
		if ok {
			if !started && p.focus != nil {
				p.focus()
			}
			started = true
			pasteInto(p.target)
			time.Sleep(pasteGap)
		}
	}
	if started {
		mygo.RunOnMain(func() { a.pinnedAfterPaste(aside) })
	}
	if started && saved != nil {
		time.Sleep(restoreDelay - pasteGap) // the last paste waited pasteGap
		mygo.RunOnMain(func() { a.restoreClipboard(saved) })
	}
}

var iconClose = svg(`<path d="M6 6l12 12M18 6 6 18"/>`)

// stackStatus shows how many clips wait in the stack, the keys that paste
// the next one, and a button that empties it.
func (a *app) stackStatus(c *ui.Context, width float32) {
	t, tx := c.Theme(), locales.In(c.Locale())
	ui.Row(c).Height(24).PaddingStart(8).PaddingEnd(4).Gap(6).AlignItems(ui.Center).Radius(12).
		Background(t.Accent.Alpha(0.1)).Children(func() {
		ui.Icon(c, iconStack).FontSize(12).TextColor(t.Accent)
		ui.Text(c, tx.StackCount(len(a.stack))).FontSize(11).FontWeight(600).TextColor(t.Accent).SingleLine()
		if a.stackKeys != "" && width >= 900 {
			for _, key := range keycaps(a.stackShortcut()) {
				keycap(c, key)
			}
			ui.Text(c, tx.PasteNext()).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}
		clear := ui.ButtonBase(c.Key("clear-stack")).Size(18, 18).Shrink(0).Center().Radius(9).
			Cursor(ui.CursorPointer).Label(tx.ClearStack()).Description(tx.ClearStack()).
			OnClick(a.clearStack)
		if clear.Hovered() || clear.FocusVisible() {
			clear.Background(t.Accent.Alpha(0.16)).TextColor(t.Accent)
		} else {
			clear.TextColor(t.TextMuted)
		}
		clear.Children(func() { ui.Icon(c, iconClose).FontSize(10) })
	})
}
