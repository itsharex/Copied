//go:build !windows

package main

// systemMovesPanel says that movePanel works here. The panel moves itself
// elsewhere: the system would not let it snap to the middle.
const systemMovesPanel = false

func movePanel(uintptr, func(panelCenter), func()) {}
