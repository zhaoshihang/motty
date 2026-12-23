package workbench

import (
	"testing"

	"motty/internal/term"
)

// A web address, under the pointer or selected, leads the menu with rows to
// open and copy it, as Git Bash's Open does.
func TestTheMenuOffersToOpenAWebAddress(t *testing.T) {
	screen := term.New(80, 24, 100)
	screen.Write([]byte("see https://example.com/docs?a=1 now\r\nhost www.example.org, here\r\n"))
	state := newTestState(t, testOptions(t))
	var opened string
	state.options.OpenURL = func(url string) error { opened = url; return nil }
	session := &Session{ID: 1, host: Host{Protocol: protocolSSH, Address: "box"}, conn: newLocalConn("", networkProxyDirect), term: &terminal{screen: screen}}

	state.terminalMenu = terminalMenu{open: true, session: session.ID}
	state.offerActionsAt(session, term.Position{Row: 0, Column: 10})
	if state.terminalMenu.count != 2 {
		t.Fatalf("menu offers %+v", state.terminalMenu.found[:state.terminalMenu.count])
	}
	if first := state.terminalMenu.found[0]; first.kind != actionBrowser || first.target != "https://example.com/docs?a=1" {
		t.Fatalf("first action = %+v", first)
	}
	if second := state.terminalMenu.found[1]; second.kind != actionCopy || second.target != "https://example.com/docs?a=1" {
		t.Fatalf("second action = %+v", second)
	}
	state.runAction(session, state.terminalMenu.found[0])
	if opened != "https://example.com/docs?a=1" {
		t.Fatalf("opened %q", opened)
	}

	// A selected www. name is opened over http, wherever the pointer is.
	session.term.selection.selectRange(screen.PointAt(term.Position{Row: 1, Column: 5}), screen.PointAt(term.Position{Row: 1, Column: 20}))
	state.terminalMenu = terminalMenu{open: true, session: session.ID}
	state.offerActionsAt(session, term.Position{Row: 1, Column: 0})
	if state.terminalMenu.count < 1 || state.terminalMenu.found[0].target != "http://www.example.org" {
		t.Fatalf("selection offers %+v", state.terminalMenu.found[:state.terminalMenu.count])
	}

	// A plain word offers nothing.
	session.term.selection.clear()
	state.terminalMenu = terminalMenu{open: true, session: session.ID}
	state.offerActionsAt(session, term.Position{Row: 0, Column: 0})
	if state.terminalMenu.count != 0 {
		t.Fatalf("a plain word offers %+v", state.terminalMenu.found[:state.terminalMenu.count])
	}
}

func TestSelectedLink(t *testing.T) {
	for text, want := range map[string]string{
		" https://a.example/x ":  "https://a.example/x",
		"https://a.example/x).":  "https://a.example/x",
		"www.example.org":        "http://www.example.org",
		"FTP://files.example/a":  "FTP://files.example/a",
		"https://a.example b":    "",
		"example.org":            "",
		"https://":               "",
		"javascript:alert(1)":    "",
		"file:///C:/Windows/sys": "",
	} {
		got, ok := selectedLink(text)
		if got != want || ok != (want != "") {
			t.Errorf("selectedLink(%q) = %q, %v; want %q", text, got, ok, want)
		}
	}
}
