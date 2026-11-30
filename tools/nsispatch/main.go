// Command nsispatch adds Motty's Windows Explorer context-menu registration and
// removal commands to a temporary Viva checkout's NSIS script generator so the
// upstream Viva repository needs no fork-specific changes.
package main

import (
	"fmt"
	"os"
	"strings"
)

const (
	installAnchor   = "\tline(`  SectionGetSize ${SecMain} $0`)"
	installInject   = "\tline(`  ClearErrors`)\n\tline(`  ExecWait '\"$INSTDIR\\${APP_EXE}\" --register-shell-menu'`)\n\tline(`  ClearErrors`)\n" + installAnchor
	uninstallAnchor = "\tline(`  Call un.EnsureClosed`)"
	uninstallInject = uninstallAnchor + "\n\tline(`  ClearErrors`)\n\tline(`  ExecWait '\"$INSTDIR\\${APP_EXE}\" --unregister-shell-menu'`)"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintf(os.Stderr, "usage: nsispatch <path-to-viva/tools/winpkg/nsis.go>\n")
		os.Exit(2)
	}
	path := os.Args[1]
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "nsispatch: %v\n", err)
		os.Exit(1)
	}
	src := string(raw)
	if strings.Contains(src, "--register-shell-menu") {
		return
	}
	if !strings.Contains(src, installAnchor) {
		fmt.Fprintf(os.Stderr, "nsispatch: install anchor not found in %s\n", path)
		os.Exit(1)
	}
	if !strings.Contains(src, uninstallAnchor) {
		fmt.Fprintf(os.Stderr, "nsispatch: uninstall anchor not found in %s\n", path)
		os.Exit(1)
	}
	src = strings.Replace(src, installAnchor, installInject, 1)
	src = strings.Replace(src, uninstallAnchor, uninstallInject, 1)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "nsispatch: %v\n", err)
		os.Exit(1)
	}
}
