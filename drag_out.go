package main

import (
	"log"
	"slices"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// dragOut makes a row a source to drag its clip from into another app, or
// the clips picked together when it is one of them. The clipboard keeps
// what it holds.
func (a *app) dragOut(row ui.Element, clip *Clip) {
	row.DragDataFrom(func() transfer.Data {
		ids := []int64{clip.ID}
		if len(a.picked) > 1 && a.pickOrder(clip.ID) > 0 {
			ids = slices.Clone(a.picked)
		}
		data, used := a.dragData(ids)
		a.dragged = used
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
		return data, used
	}
	clip := clips[0]
	if len(clips) > 1 {
		clip = mergeClips(clips)
	}
	if clip == nil {
		return data, nil
	}
	return textData(clip, false), used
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
// hides the panel as after a paste. A drag given up leaves the panel, unless
// the user went elsewhere meanwhile.
func (a *app) dragEnded(result transfer.Result) {
	ids := a.dragged
	a.dragged = nil
	if len(ids) == 0 || a.quitting {
		return
	}
	if result.Err != nil {
		log.Print("dragging clips: ", result.Err)
	}
	dropped := result.Operation != transfer.None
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
