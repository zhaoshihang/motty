package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func launchState(t *testing.T) (*State, *world, *int) {
	t.Helper()
	world, options := newWorld(t)
	options.Invalidate = func() {}
	raised := 0
	options.Raise = func() { raised++ }
	state := newTestState(t, options)
	state.Wake()
	return state, world, &raised
}

func waitUpdate(t *testing.T, state *State, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		state.Wake()
		if done() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the update check did not finish")
}

func TestLaunchLocalDirectoryOpensANewShellInEachRequestedFolder(t *testing.T) {
	state, world, raised := launchState(t)
	closeShells(t, state)
	root := realTempDir(t)
	dir := filepath.Join(root, "中文 & shell space")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{dir, root} {
		state.Launch([]string{"--local-dir", want + string(os.PathSeparator) + "."})
		state.Wake()
		if len(state.sessions) != i+1 || !state.sessions[i].isLocal() || localDirOf(t, &state.sessions[i]) != want {
			t.Fatalf("launch %d did not open a local shell in %q", i+1, want)
		}
	}
	for _, args := range [][]string{{"--local-dir"}, {"--local-dir", "."}, {"--local-dir", filepath.Join(root, "missing")}, {"--local-dir", dir, "extra"}} {
		state.Launch(args)
		state.Wake()
		if state.status != state.messages.Tools.LaunchDirectoryInvalid || len(state.sessions) != 2 {
			t.Fatalf("invalid launch %q: %d sessions, status %q", args, len(state.sessions), state.status)
		}
	}
	if state.pendingDirectory != "" || len(world.configs) != 0 || *raised != 6 {
		t.Fatalf("pending folder %q, dials %d, raised %d", state.pendingDirectory, len(world.configs), *raised)
	}
}

func TestExplorerMenuAutoSetupToggleAndWin11Upgrade(t *testing.T) {
	_, options := newWorld(t)
	status := ExplorerMenuStatus{ModernAvailable: true, NeedsElevation: true}
	var setCalls int
	var modernErr error
	options.ExplorerMenu = &ExplorerMenu{
		Status: func() ExplorerMenuStatus { return status },
		Set: func(want bool) (ExplorerMenuStatus, error) {
			setCalls++
			status.Enabled = want
			if !want {
				status.Modern = false
			}
			return status, nil
		},
		EnableModern: func() (ExplorerMenuStatus, error) {
			if modernErr != nil {
				return status, modernErr
			}
			status.Enabled = true
			status.Modern = true
			status.NeedsElevation = false
			return status, nil
		},
	}
	state := newTestState(t, options)
	waitUpdate(t, state, func() bool { return state.explorerMenuSetup })
	if setCalls != 1 || !state.explorerMenu.Enabled || state.explorerMenu.Modern {
		t.Fatalf("after first-launch auto-setup: setCalls=%d status=%+v", setCalls, state.explorerMenu)
	}

	openGeneralSettings(state)
	_, texts := paintedTexts(state)
	if !contains(texts, state.messages.Tools.GeneralExplorerMenu) || !contains(texts, state.messages.Tools.GeneralExplorerMenuModern) {
		t.Fatalf("missing explorer menu rows: %q", texts)
	}

	// Failed elevation keeps classic menu active and reports the error.
	modernErr = errors.New("cancelled")
	state.Click(hitSettingsExplorerMenuModern)
	waitUpdate(t, state, func() bool { return !state.explorerMenuBusy })
	if state.explorerMenu.Modern || !state.explorerMenu.Enabled || !strings.Contains(state.status, "cancelled") {
		t.Fatalf("failed modern upgrade: status=%+v msg=%q", state.explorerMenu, state.status)
	}

	// Successful Win11 upgrade hides the upgrade row and marks modern active.
	modernErr = nil
	state.Click(hitSettingsExplorerMenuModern)
	waitUpdate(t, state, func() bool { return !state.explorerMenuBusy })
	if !state.explorerMenu.Modern {
		t.Fatalf("expected modern menu active: %+v", state.explorerMenu)
	}
	_, texts = paintedTexts(state)
	if contains(texts, state.messages.Tools.GeneralExplorerMenuModern) {
		t.Fatalf("upgrade row still shown after modern menu became active")
	}

	// Toggling off disables the menu.
	state.Click(hitSettingsExplorerMenuToggle)
	waitUpdate(t, state, func() bool { return !state.explorerMenuBusy })
	if state.explorerMenu.Enabled || state.explorerMenu.Modern {
		t.Fatalf("expected menu disabled: %+v", state.explorerMenu)
	}
}
