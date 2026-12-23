package main

import (
	"log"
	"slices"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// dragOut makes a row a source to drag its clip from into another app, or
// the clips picked together when it is one of them. The clipboard keeps
// what it holds. Meanwhile an app comes to the front as the pointer rests on
// its button in the taskbar.
func (a *app) dragOut(row ui.Element, clip *Clip) {
	row.DragDataFrom(func() transfer.Data {
		ids := []int64{clip.ID}
		if len(a.picked) > 1 && a.pickOrder(clip.ID) > 0 {
			ids = slices.Clone(a.picked)
		}
		a.dragRead = false
		data, used := a.dragData(ids)
		a.dragged = used
		if len(used) > 0 {
			a.stopRaising = raiseHovered()
		}
		return data
	}, transfer.DragOptions{Done: a.dragEnded})
}

// dragData is what dragging the clips with IDs offers, and the clips in it.
// Files that are gone stay out; with nothing left, the rows shake.
func (a *app) dragData(ids []int64) (data transfer.Data, used []int64) {
	var clips []*Clip
	var gone []int64
	for _, id := range ids {
		clip, err := a.store.Get(id)
		switch {
		case err != nil || clip == nil:
			log.Print("reading clip: ", err)
		case !a.keepPresent(clip):
			gone = append(gone, id)
		default:
			clips, used = append(clips, clip), append(used, id)
		}
	}
	if len(clips) == 0 {
		if len(gone) > 0 {
			a.refuse(gone...)
		}
		return data, nil
	}
	if !slices.ContainsFunc(clips, func(c *Clip) bool { return c.Kind != KindImage && c.Kind != KindFiles }) {
		var err error
		if data, err = dragFiles(clips); err != nil {
			log.Print("dragging files: ", err)
			return transfer.Data{}, nil
		}
		a.dragRead = true // files are not followed
		return data, used
	}
	clip := clips[0]
	if len(clips) > 1 {
		clip = mergeClips(clips)
	}
	if clip == nil {
		return data, nil
	}
	return a.noteRead(textData(clip, false)), used
}

// noteRead has dragRead tell whether an app read the data dragged. Some say
// they took a text dropped on them that they never looked at.
func (a *app) noteRead(data transfer.Data) transfer.Data {
	if !pastesDrops {
		return data
	}
	items := data.Items()
	for n, item := range items {
		var reps []transfer.Representation
		for _, format := range item.Formats() {
			reps = append(reps, transfer.Lazy(format, func() ([]byte, error) {
				a.dragRead = true
				return item.Read(format)
			}))
		}
		items[n] = transfer.NewItem(reps...)
	}
	return transfer.New(items...)
}

// dragFiles offers clips of files and pictures as files. Few apps take the
// pixels of a picture dropped on them, and most take a picture file.
func dragFiles(clips []*Clip) (transfer.Data, error) {
	var paths []string
	for _, clip := range clips {
		files := clip.Files()
		if clip.Kind == KindImage {
			path, err := saveImageFile(clip.ID, clip.Data)
			if err != nil {
				return transfer.Data{}, err
			}
			files = []string{path}
		}
		for _, path := range files {
			if !slices.Contains(paths, path) {
				paths = append(paths, path)
			}
		}
	}
	return transfer.FileData(paths...)
}

// dragEnded puts the clips dropped in another app first in the history, and
// hides the panel as after a paste. Clips dropped on an app that did not
// take them are pasted there. A drag given up leaves the panel, unless the
// user went elsewhere meanwhile.
func (a *app) dragEnded(result transfer.Result) {
	ids := a.dragged
	a.dragged = nil
	if a.stopRaising != nil {
		a.stopRaising()
		a.stopRaising = nil
	}
	if len(ids) == 0 || a.quitting {
		return
	}
	if result.Err != nil {
		log.Print("dragging clips: ", result.Err)
	}
	dropped := result.Operation != transfer.None
	if pastesDrops && result.Err == nil && !result.Escaped && (!dropped || !a.dragRead) {
		if target, focus := dropTarget(); target != 0 {
			a.pasteDropped(ids, target, focus)
			return
		}
	}
	if dropped {
		for _, id := range slices.Backward(ids) {
			if err := a.store.Touch(id); err != nil {
				log.Print(err)
			}
		}
	}
	if a.panel == nil || a.panel.IsDestroyed() || !a.panel.IsVisible() {
		return
	}
	if dropped {
		a.clipsUsed()
	} else if !a.settings.PanelPinned && !a.panel.IsFocused() {
		a.panel.Hide()
	}
}

// pasteDropped pastes clips into the window they were dropped on, where focus
// puts the keyboard, and puts the clipboard back as it was.
func (a *app) pasteDropped(ids []int64, target uintptr, focus func()) {
	var writes []func() bool
	if len(ids) == 1 {
		id, kind := ids[0], KindText
		if i := slices.IndexFunc(a.clips, func(c *Clip) bool { return c.ID == id }); i >= 0 {
			kind = a.clips[i].Kind
		}
		writes = []func() bool{func() bool { return a.copyForPaste(id, kind, target, false) }}
	} else {
		writes = a.batchPasteWrites(ids, target, false, terminalWindow(target))
	}
	panel := a.panel
	if panel != nil && panel.IsDestroyed() {
		panel = nil
	}
	a.queuePaste(pasteRequest{target: target, focus: focus, ids: slices.Clone(ids), writes: writes, panel: panel, epoch: a.panelEpoch, restore: true})
}
