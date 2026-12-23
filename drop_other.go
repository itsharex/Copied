//go:build !windows

package main

// pastesDrops is for Windows: elsewhere the app dropped on takes the clips
// or not.
const pastesDrops = false

func dropTarget() (target uintptr, focus func()) { return 0, nil }

// raiseHovered is needed only on Windows: the Dock does it on macOS.
func raiseHovered() (stop func()) { return func() {} }
