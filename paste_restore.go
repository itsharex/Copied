package main

import (
	"log"
	"runtime"
	"time"

	"copied/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// afterPasteRestore puts back what the clipboard held before a paste from
// the panel. The default, empty, leaves the clip pasted on it.
const afterPasteRestore = "restore"

// restoreDelay is how long after the last paste key the clipboard is put
// back: the app pasted into reads it after the key, and nothing tells when.
const restoreDelay = 400 * time.Millisecond

// autoPastes reports whether the app presses the paste key itself. Elsewhere
// the clip stays on the clipboard, to paste by hand.
func autoPastes() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

// restoresClipboard reports whether pastes from the panel put the clipboard
// back as it was.
func (a *app) restoresClipboard() bool {
	return autoPastes() && a.settings.AfterPaste == afterPasteRestore
}

func (a *app) changeAfterPaste(value string) {
	if value != afterPasteRestore {
		value = ""
	}
	a.settings.AfterPaste = value
	a.saveSettings()
}

// savedClipboard is what the clipboard held before a paste, to put back.
type savedClipboard struct {
	data      transfer.Data
	concealed bool
	mark      int64 // the clipboard's sequence after the paste's last write
}

// saveClipboard copies every representation on the clipboard, or returns
// nil when it cannot, and the paste then leaves its clip there. It runs on
// the main thread.
func saveClipboard() *savedClipboard {
	data, err := mygo.Clipboard.Read()
	if err != nil {
		log.Print("saving the clipboard: ", err)
		return nil
	}
	return &savedClipboard{data: data, concealed: clipboardConcealed()}
}

// restoreClipboard puts the saved clipboard back, unless something else was
// copied since the paste. It runs on the main thread.
func (a *app) restoreClipboard(s *savedClipboard) {
	if a.quitting || !clipboardKept(s.mark) {
		return
	}
	a.ownUntil.Store(time.Now().Add(ownWrite).UnixMilli())
	if err := mygo.Clipboard.Write(s.data, mygo.ClipboardOptions{Concealed: s.concealed}); err != nil {
		log.Print("restoring the clipboard: ", err)
	}
}

// afterPasteOptions is the settings row choosing what the clipboard holds
// after a paste from the panel.
func (a *app) afterPasteOptions(c *ui.Context) {
	if !autoPastes() {
		return
	}
	t, tx := c.Theme(), locales.In(c.Locale())
	title := tx.AfterPaste()
	ui.Row(c.Key("after-paste")).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(550)
				betaBadge(c)
			})
			ui.Text(c, tx.AfterPasteHint()).FontSize(11.5).TextColor(t.TextMuted)
		})
		choiceButtons(c, title, &a.settings.AfterPaste, []settingChoice{
			{"", tx.KeepPasted()}, {afterPasteRestore, tx.RestoreClipboard()},
		}, a.changeAfterPaste)
	})
}

// betaBadge marks a setting still being tried out.
func betaBadge(c *ui.Context) {
	t := c.Theme()
	ui.Row(c).Height(16).PaddingX(5).Shrink(0).AlignItems(ui.Center).Radius(4).
		Background(t.Accent.Alpha(0.12)).Children(func() {
		ui.Text(c, "Beta").FontSize(10).FontWeight(650).TextColor(t.Accent).SingleLine()
	})
}
