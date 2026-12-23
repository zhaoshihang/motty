package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type editorOpened struct{ scheme, link string }

func recordEditorOpens(state *State) chan editorOpened {
	opened := make(chan editorOpened, 1)
	state.options.OpenSchemeURL = func(scheme, link string) error {
		opened <- editorOpened{scheme, link}
		return nil
	}
	return opened
}

func writeEditorConfig(t *testing.T, state *State, session *Session, alias string) {
	t.Helper()
	host := session.host
	config := filepath.Join(t.TempDir(), "config")
	body := fmt.Sprintf("Host %s\n\tHostName %s\n\tUser %s\n\tPort %d\n", alias, host.Address, state.hostCatalog.login(host), port22(host.Port))
	if err := os.WriteFile(config, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	state.options.SSHConfigPath = config
}

func awaitEditorOpen(t *testing.T, opened chan editorOpened) editorOpened {
	t.Helper()
	select {
	case got := <-opened:
		return got
	case <-time.After(5 * time.Second):
		t.Fatal("the editor was never asked to open the folder")
		return editorOpened{}
	}
}

func TestSFTPRemoteFileMenuOpensTheSelectedFileOverSSH(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	state.defaultEditor = editorVSCode
	writeEditorConfig(t, state, session, session.host.Label)
	opened := recordEditorOpens(state)
	view := session.files
	rightClickSFTPRow(state, view, sftpRowIndex(t, view, "docs"))
	if menuHasRow(state, state.messages.Tools.EditRemoteFile) || menuHasRow(state, menuLabelOf(state, hitSFTPRemoteEditor)) {
		t.Fatal("a directory has a file editing action")
	}
	index := sftpRowIndex(t, view, "notes.txt")
	view.rows[index].entry.Name = "配置 #1"
	rightClickSFTPRow(state, view, index)
	if !menuHasRow(state, state.messages.Tools.EditRemoteFile) {
		t.Fatal("the remote file has no built-in editor action")
	}
	chooseMenu(t, state, hitSFTPRemoteEditor)
	want := editorOpened{"vscode", "vscode://vscode-remote/ssh-remote+" + session.host.Label + "/home/test/%E9%85%8D%E7%BD%AE%20%231:1:1"}
	if got := awaitEditorOpen(t, opened); got != want {
		t.Fatalf("opened %+v, want %+v", got, want)
	}
	waitSFTP(t, state, session, func(view *sftpView) bool { return view.editorResults == nil })
	view.rows[index].entry.Name = "config:2"
	rightClickSFTPRow(state, view, index)
	if !menuHasRow(state, state.messages.Tools.EditRemoteFile) || menuHasRow(state, menuLabelOf(state, hitSFTPRemoteEditor)) {
		t.Fatal("a colon in a file name should use the built-in editor")
	}
}
