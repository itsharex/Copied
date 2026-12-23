//go:build !windows

package main

// followFront is needed only where the panel takes the front from the app
// the user is in (Windows).
func followFront(func(uintptr)) {}
