//go:build windows

package main

import win32 "golang.org/x/sys/windows"

var (
	foregroundUser32            = win32.NewLazySystemDLL("user32.dll")
	procAllowSetForegroundWin   = foregroundUser32.NewProc("AllowSetForegroundWindow")
)

const asfwAny = ^uintptr(0) // ASFW_ANY (-1)

// allowForegroundHandoff passes this launch's foreground permission on to an
// already-running Motty instance before single-instance handoff. When Explorer
// launches Motty via the context menu, Windows grants foreground rights to this
// short-lived process, not the existing background/minimized instance.
func allowForegroundHandoff() {
	if procAllowSetForegroundWin.Find() == nil {
		procAllowSetForegroundWin.Call(asfwAny)
	}
}
