//go:build windows

package main

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	win32 "golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"motty/internal/buildinfo"
	"motty/internal/i18n"
	"motty/internal/workbench"
)

//go:embed explorer_menu.ps1
var explorerPackageScript string

var shellExecuteEx = iconShell.NewProc("ShellExecuteExW")

type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     win32.Handle
}

const (
	seeMaskNoCloseProcess = 0x00000040
	swHide                = 0
)

func explorerMenuCommand(args []string) (bool, error) {
	if len(args) != 1 {
		return false, nil
	}
	switch args[0] {
	case "--register-shell-menu":
		exe, err := os.Executable()
		if err != nil {
			return true, err
		}
		_, err = registerExplorerMenu(exe)
		return true, err
	case "--register-shell-menu-modern":
		exe, err := os.Executable()
		if err != nil {
			return true, err
		}
		_, err = enableModernExplorerMenu(exe)
		return true, err
	case "--unregister-shell-menu":
		exe, err := os.Executable()
		if err != nil {
			return true, err
		}
		_, err = unregisterExplorerMenu(exe)
		return true, err
	default:
		return false, nil
	}
}

func explorerMenuControl() *workbench.ExplorerMenu {
	return &workbench.ExplorerMenu{
		Status: func() workbench.ExplorerMenuStatus {
			exe, err := os.Executable()
			if err != nil {
				return workbench.ExplorerMenuStatus{}
			}
			return queryExplorerMenuStatus(exe)
		},
		Set: func(enabled bool) (workbench.ExplorerMenuStatus, error) {
			exe, err := os.Executable()
			if err != nil {
				return workbench.ExplorerMenuStatus{}, err
			}
			if enabled {
				return registerExplorerMenu(exe)
			}
			return unregisterExplorerMenu(exe)
		},
		EnableModern: func() (workbench.ExplorerMenuStatus, error) {
			exe, err := os.Executable()
			if err != nil {
				return workbench.ExplorerMenuStatus{}, err
			}
			return enableModernExplorerMenu(exe)
		},
	}
}

func explorerMenuVerb(class string) string {
	return `Software\Classes\` + class + `\shell\` + buildinfo.DataName + ".openHere"
}

func explorerMenuLabel() string {
	label := "Open " + buildinfo.ProductName + " shell here"
	for _, tag := range preferredLanguages() {
		if strings.HasPrefix(strings.ToLower(tag), "zh") {
			label = "在此处打开 " + buildinfo.ProductName + " 终端"
			if i18n.ChineseVariant(tag) == i18n.TraditionalChinese {
				label = "在此處開啟 " + buildinfo.ProductName + " 終端機"
			}
			break
		}
		if strings.HasPrefix(strings.ToLower(tag), "en") {
			break
		}
	}
	return label
}

func modernExplorerMenuFiles(exe string) (menuDir string, hasDLL, hasCert bool) {
	if !strings.EqualFold(filepath.Base(exe), buildinfo.DataName+".exe") {
		return "", false, false
	}
	menuDir = filepath.Join(filepath.Dir(exe), buildinfo.DataName+".explorer")
	if _, err := os.Stat(filepath.Join(menuDir, "OpenHere.dll")); err == nil {
		hasDLL = true
	}
	if _, err := os.Stat(filepath.Join(menuDir, "Publisher.cer")); err == nil {
		hasCert = true
	}
	return menuDir, hasDLL, hasCert
}

func classicExplorerMenuRegistered(exe string) bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, explorerMenuVerb("Directory")+`\command`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	command, _, err := key.GetStringValue("")
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(command), strings.ToLower(exe))
}

func queryExplorerMenuStatus(exe string) workbench.ExplorerMenuStatus {
	build := win32.RtlGetVersion().BuildNumber
	classic := classicExplorerMenuRegistered(exe)
	_, hasDLL, hasCert := modernExplorerMenuFiles(exe)
	status := workbench.ExplorerMenuStatus{
		Enabled:         classic,
		ModernAvailable: build >= 22000 && hasDLL,
	}
	if status.ModernAvailable {
		output, err := runExplorerMenuScript(exe, "status")
		if err == nil {
			for _, line := range strings.Split(output, "\n") {
				switch strings.TrimSpace(line) {
				case "registered":
					status.Modern = true
					status.Enabled = true
				case "cert-untrusted":
					status.NeedsElevation = true
				}
			}
		} else if hasCert {
			status.NeedsElevation = true
		}
	}
	return status
}

// registerExplorerMenu enables the Explorer context menu without requiring
// elevation. On Windows 11 it tries the top-level sparse package first (which
// succeeds without UAC when the certificate is already trusted or in Developer
// Mode) and otherwise falls back to the classic HKCU menu.
func registerExplorerMenu(exe string) (workbench.ExplorerMenuStatus, error) {
	build := win32.RtlGetVersion().BuildNumber
	_, hasDLL, _ := modernExplorerMenuFiles(exe)
	modernOK := false
	if build >= 22000 && hasDLL {
		if err := configureModernExplorerMenu(exe, true); err == nil {
			modernOK = true
		}
	}
	// When the Windows 11 sparse package is active, remove classic folder verbs
	// to avoid duplicate entries. Windows 11 21H2 still needs the classic Drive verb.
	includeFolders := !modernOK
	includeDrive := !modernOK || build < 22621
	if err := setClassicExplorerMenu(exe, includeFolders, includeDrive); err != nil {
		return queryExplorerMenuStatus(exe), err
	}
	iconNotify.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED
	return queryExplorerMenuStatus(exe), nil
}

// enableModernExplorerMenu enables the Windows 11 top-level menu. If the
// sparse package cannot be deployed because its publisher certificate is not
// trusted yet, it prompts once via UAC to import Publisher.cer into
// LocalMachine\TrustedPeople and retries. On failure it leaves the classic
// menu usable.
func enableModernExplorerMenu(exe string) (workbench.ExplorerMenuStatus, error) {
	build := win32.RtlGetVersion().BuildNumber
	if build < 22000 {
		return registerExplorerMenu(exe)
	}
	menuDir, hasDLL, hasCert := modernExplorerMenuFiles(exe)
	if !hasDLL {
		return queryExplorerMenuStatus(exe), fmt.Errorf("missing Windows 11 Explorer extension in %s", menuDir)
	}
	err := configureModernExplorerMenu(exe, true)
	if err != nil && hasCert {
		if trustErr := trustPublisherCertificate(filepath.Join(menuDir, "Publisher.cer")); trustErr != nil {
			_ = setClassicExplorerMenu(exe, true, true)
			iconNotify.Call(0x08000000, 0, 0, 0)
			return queryExplorerMenuStatus(exe), trustErr
		}
		err = configureModernExplorerMenu(exe, true)
	}
	if err != nil {
		_ = setClassicExplorerMenu(exe, true, true)
		iconNotify.Call(0x08000000, 0, 0, 0)
		return queryExplorerMenuStatus(exe), err
	}
	// Remove classic folder verbs now that the top-level package is active.
	if err := setClassicExplorerMenu(exe, false, build < 22621); err != nil {
		return queryExplorerMenuStatus(exe), err
	}
	iconNotify.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED
	return queryExplorerMenuStatus(exe), nil
}

func unregisterExplorerMenu(exe string) (workbench.ExplorerMenuStatus, error) {
	var firstErr error
	if build := win32.RtlGetVersion().BuildNumber; build >= 22000 {
		if err := configureModernExplorerMenu(exe, false); err != nil {
			firstErr = err
		}
	}
	if err := setClassicExplorerMenu(exe, false, false); err != nil && firstErr == nil {
		firstErr = err
	}
	iconNotify.Call(0x08000000, 0, 0, 0) // SHCNE_ASSOCCHANGED
	return queryExplorerMenuStatus(exe), firstErr
}

func setClassicExplorerMenu(exe string, includeFolders, includeDrive bool) error {
	label := explorerMenuLabel()
	for _, target := range []struct {
		class, arg string
		keep       bool
	}{
		{"Directory", "%1", includeFolders},
		{`Directory\Background`, "%V", includeFolders},
		{"Drive", "%1", includeDrive},
	} {
		verb := explorerMenuVerb(target.class)
		if !target.keep {
			for _, key := range []string{verb + `\command`, verb} {
				if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
					return err
				}
			}
			continue
		}
		// The dot protects the closing quote when Explorer supplies a drive root.
		command := fmt.Sprintf(`"%s" --local-dir "%s\."`, exe, target.arg)
		if err := registerExplorerVerb(verb, exe, label, command); err != nil {
			return err
		}
	}
	return nil
}

func trustPublisherCertificate(cerPath string) error {
	system, err := win32.GetSystemDirectory()
	if err != nil {
		return err
	}
	verb, err := win32.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := win32.UTF16PtrFromString(filepath.Join(system, "certutil.exe"))
	if err != nil {
		return err
	}
	params, err := win32.UTF16PtrFromString(fmt.Sprintf(`-addstore TrustedPeople "%s"`, cerPath))
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        swHide,
	}
	ok, _, callErr := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		if errors.Is(callErr, win32.ERROR_CANCELLED) {
			return errors.New("administrator approval was cancelled")
		}
		return fmt.Errorf("trust certificate: %w", callErr)
	}
	if info.hProcess == 0 {
		return nil
	}
	defer win32.CloseHandle(info.hProcess)
	_, _ = win32.WaitForSingleObject(info.hProcess, win32.INFINITE)
	var exitCode uint32
	if err := win32.GetExitCodeProcess(info.hProcess, &exitCode); err != nil {
		return fmt.Errorf("trust certificate: %w", err)
	}
	if exitCode != 0 {
		return fmt.Errorf("certutil exited with code %d", exitCode)
	}
	return nil
}

// Appx is a Windows PowerShell module. Pass paths as process environment data
// so spaces, quotes and PowerShell expressions in a directory stay literal.
func configureModernExplorerMenu(exe string, install bool) error {
	action := "unregister"
	if install {
		action = "register"
		if !strings.EqualFold(filepath.Base(exe), buildinfo.DataName+".exe") {
			return fmt.Errorf("Explorer integration expects %s.exe", buildinfo.DataName)
		}
		menu := filepath.Join(filepath.Dir(exe), buildinfo.DataName+".explorer")
		if _, err := os.Stat(filepath.Join(menu, "OpenHere.dll")); err != nil {
			return fmt.Errorf("missing Windows 11 Explorer extension in %s (build with tools/explorermenu/build.ps1): %w", menu, err)
		}
	}
	_, err := runExplorerMenuScript(exe, action)
	return err
}

func runExplorerMenuScript(exe, action string) (string, error) {
	system, err := win32.GetSystemDirectory()
	if err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	id := "Motty.ExplorerMenu"
	if buildinfo.Development {
		id = "Motty.Dev.ExplorerMenu"
	}
	cmd := exec.Command(filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", explorerPackageScript)
	cmd.Env = append(os.Environ(), "MOTTY_MENU_ROOT="+dir, "MOTTY_MENU_BASE="+buildinfo.DataName, "MOTTY_MENU_ID="+id, "MOTTY_MENU_ACTION="+action)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	output, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(output))
	if err != nil {
		return text, fmt.Errorf("Windows Explorer menu: %w\n%s", err, text)
	}
	return text, nil
}

func registerExplorerVerb(verb, exe, label, command string) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, verb, registry.SET_VALUE|registry.CREATE_SUB_KEY)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue("", label); err != nil {
		return err
	}
	if err := key.SetStringValue("Icon", fmt.Sprintf(`"%s",0`, exe)); err != nil {
		return err
	}
	child, _, err := registry.CreateKey(key, "command", registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer child.Close()
	return child.SetStringValue("", command)
}
