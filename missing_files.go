package main

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"math"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"copied/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const (
	goneFadeTime  = 320 * time.Millisecond // a row fades and is struck out
	refusalTime   = 420 * time.Millisecond // a row shakes, as there is nothing to paste
	pasteLookWait = time.Second            // a paste waits so long for a slow drive
)

// fileLook is what looking for the files of a clip found.
type fileLook struct {
	text  string // the clip's whole text
	total int
	gone  map[string]bool // the paths where nothing is any more
}

// fileCheck is the last look for the files of a clip in the list.
type fileCheck struct {
	fileLook
	epoch   uint64 // the panel's session that asked for it
	looking bool
}

// of reports whether the check is of clip, as listed: the history gives the
// ID of a clip deleted to another, and lists only the start of a long text.
func (k *fileCheck) of(clip *Clip) bool {
	return k.text == clip.Text ||
		utf8.RuneCountInString(clip.Text) >= previewRunes && strings.HasPrefix(k.text, clip.Text)
}

// findFiles looks for the files of a clip, which may take long on a network
// drive. It reports false when the clip is gone or holds no files. A file it
// may not look at counts as there.
func findFiles(store *Store, id int64) (look fileLook, ok bool) {
	text, err := store.FileList(id)
	if err != nil {
		log.Print("reading clip: ", err)
	}
	if text == "" {
		return look, false
	}
	look = fileLook{text: text, gone: map[string]bool{}}
	for _, path := range strings.Split(text, "\n") {
		look.total++
		if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
			look.gone[path] = true
		}
	}
	return look, true
}

// lookForFiles looks for the files of a clip in the background, once each
// time the panel shows, or again when asked to.
func (a *app) lookForFiles(clip *Clip, again bool) {
	if clip.Kind != KindFiles || a.store == nil || a.panel == nil {
		return
	}
	if a.fileChecks == nil {
		a.fileChecks = map[int64]*fileCheck{}
		a.fileSlots = make(chan struct{}, 4)
	}
	id := clip.ID
	k := a.fileChecks[id]
	if k == nil || !k.of(clip) {
		k = &fileCheck{fileLook: fileLook{text: clip.Text}}
		a.fileChecks[id] = k
	} else if k.looking || k.epoch == a.panelEpoch && !again {
		return
	}
	k.epoch, k.looking = a.panelEpoch, true
	store, panel, slots := a.store, a.panel, a.fileSlots
	go func() {
		slots <- struct{}{}
		look, ok := findFiles(store, id)
		<-slots
		mygo.RunOnMain(func() {
			k.looking = false
			if !ok || a.fileChecks[id] != k {
				return
			}
			changed := !maps.Equal(k.gone, look.gone)
			k.fileLook = look
			if changed {
				panel.Invalidate()
			}
		})
	}()
}

// lookBeforePaste looks for the files of clips about to be pasted or copied.
// It must not run on the main thread, which a slow drive would hold up;
// when one takes too long, what was known before counts.
func (a *app) lookBeforePaste(ids []int64) {
	store := a.store
	found := make(chan map[int64]fileLook, 1)
	go func() {
		looks := map[int64]fileLook{}
		for _, id := range ids {
			if look, ok := findFiles(store, id); ok {
				looks[id] = look
			}
		}
		found <- looks
	}()
	select {
	case looks := <-found:
		if len(looks) == 0 {
			return
		}
		mygo.RunOnMain(func() {
			if a.fileChecks == nil {
				a.fileChecks = map[int64]*fileCheck{}
				a.fileSlots = make(chan struct{}, 4)
			}
			for id, look := range looks {
				k := a.fileChecks[id]
				if k == nil {
					k = &fileCheck{}
					a.fileChecks[id] = k
				}
				k.fileLook = look
			}
		})
	case <-time.After(pasteLookWait):
	}
}

// keepPresent leaves the files that are gone out of a whole clip (see
// Store.Get), and reports whether anything is left to paste.
func (a *app) keepPresent(clip *Clip) bool {
	k := a.fileChecks[clip.ID]
	if clip.Kind != KindFiles || k == nil || len(k.gone) == 0 {
		return true
	}
	files := slices.DeleteFunc(clip.Files(), func(path string) bool { return k.gone[path] })
	clip.Text, clip.Length = strings.Join(files, "\n"), len(files)
	return len(files) > 0
}

// fileClips returns the clips an action on card i takes when files are
// among them, or nil.
func (a *app) fileClips(i int) []int64 {
	if i < 0 || i >= len(a.clips) {
		return nil
	}
	ids := a.batchIDs(i)
	if ids == nil {
		ids = []int64{a.clips[i].ID}
	}
	for _, clip := range a.clips {
		if clip.Kind == KindFiles && slices.Contains(ids, clip.ID) {
			return slices.Clone(ids)
		}
	}
	return nil
}

// copyFilesOnly copies clips with files among them, once it looked for the
// files, and hides the panel.
func (a *app) copyFilesOnly(ids []int64) {
	panel, epoch := a.panel, a.panelEpoch
	go func() {
		a.lookBeforePaste(ids)
		mygo.RunOnMain(func() {
			if a.quitting || a.panelEpoch != epoch {
				return // the panel hid meanwhile
			}
			copied := false
			if len(ids) == 1 {
				copied = a.copyClip(ids[0], false)
			} else {
				copied = a.copyBatch(ids, false)
			}
			if copied {
				panel.Hide()
			}
		})
	}()
}

// goneFiles returns how many files of a clip in the list are gone, as far
// as is known, and of how many.
func (a *app) goneFiles(clip *Clip) (gone, total int) {
	k := a.fileChecks[clip.ID]
	if clip.Kind != KindFiles || k == nil || !k.of(clip) {
		return 0, 0
	}
	return len(k.gone), k.total
}

// fileGone reports whether one file of a clip in the list is known gone.
func (a *app) fileGone(clip *Clip, path string) bool {
	gone, _ := a.goneFiles(clip)
	return gone > 0 && a.fileChecks[clip.ID].gone[path]
}

// clipDetail is Clip.detail, or says that files of the clip are gone.
func (a *app) clipDetail(clip *Clip, locale string) string {
	gone, total := a.goneFiles(clip)
	switch {
	case gone == 0:
		return clip.detail(locale)
	case gone == total:
		return locales.In(locale).FileGone()
	}
	return locales.In(locale).FilesGone(fmt.Sprint(gone), fmt.Sprint(total))
}

// goneFade is how far row i has faded, from 0 to 1, as all the files of its
// clip are gone. A row still rising as the panel shows settles first.
func (a *app) goneFade(row ui.Element, i int, clip *Clip) float32 {
	if clip.Kind != KindFiles {
		return 0
	}
	var target float32
	if gone, total := a.goneFiles(clip); gone > 0 && gone == total {
		target = 1
	}
	var delay time.Duration
	if i < cardsRising {
		delay = max(0, riseTime/3+time.Duration(i)*cardStagger+cardRise-a.since)
	}
	return row.AnimateTo("files-gone", target, ui.Animation{Duration: goneFadeTime, Delay: delay})
}

// strikeOut draws a line through a text of one line, done of the way along.
func strikeOut(text ui.Span, done float32, ink ui.Color) func(*ui.Painter, ui.Rect) {
	return func(p *ui.Painter, r ui.Rect) {
		width, _ := p.MeasureText(0, text)
		y := r.Y + r.H/2 + 0.5
		p.Line(r.X, y, r.X+min(width, r.W)*done, y, 1, ink)
	}
}

// refuse shakes the rows of clips that cannot be pasted: their files are gone.
func (a *app) refuse(ids ...int64) {
	a.refused, a.refusedAt = ids, time.Now()
	if a.panel != nil {
		a.panel.Invalidate()
	}
}

// refusal is how far to the side the row of a clip just refused is, and how
// strongly it flashes; both are 0 for the others.
func (a *app) refusal(c *ui.Context, id int64) (shift, flash float32) {
	if !slices.Contains(a.refused, id) {
		return 0, 0
	}
	since := max(0, c.Now().Sub(a.refusedAt))
	if since >= refusalTime {
		return 0, 0
	}
	c.Invalidate() // draw frames until it is over
	done := float64(since) / float64(refusalTime)
	if !c.Preferences().ReduceMotion {
		shift = float32(5 * (1 - done) * math.Sin(done*6*math.Pi))
	}
	return shift, float32(0.2 * (1 - done))
}
