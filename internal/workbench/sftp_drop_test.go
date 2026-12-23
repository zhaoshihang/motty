package workbench

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vivaui/viva/gfx"
	"motty/internal/i18n"
	"motty/internal/sftpclient"
)

func TestDropOnLocalSideCopiesIntoFolderRowWithoutUploading(t *testing.T) {
	state, session, _, _ := openTestSFTP(t)
	source := localFixture(t)
	paths := []string{filepath.Join(source, "report.txt"), filepath.Join(source, "photos")}
	dir := localFixture(t)
	if err := os.Mkdir(filepath.Join(dir, "archive"), 0o700); err != nil {
		t.Fatal(err)
	}
	view := openLocalPane(t, state, session, dir)
	state.Paint(&gfx.Canvas{}, gfx.Size{Width: 1400, Height: 900})
	panel := state.contextRect
	row := 1
	if view.lfolder.rows[row].entry.Name != "photos" {
		t.Fatal("missing local folder row")
	}
	event := gfx.FileDropEvent{
		Phase: gfx.FileDropOver, X: panel.X + 40, Y: panel.Y + 60, Paths: paths,
		Target: sftpListRowID(t, &view.lfolder, row),
	}
	if result := state.FileDrop(event); !result.Handled || !view.dropping || view.dropRow != row {
		t.Fatalf("local folder hover: %+v, row %d", result, view.dropRow)
	}
	event.Phase = gfx.FileDropDrop
	if result := state.FileDrop(event); !result.Handled || view.dropping || len(view.transfers) != 0 {
		t.Fatalf("local folder drop: %+v, transfers %v", result, view.transfers)
	}
	waitSFTP(t, state, session, func(v *sftpView) bool { return !v.localBusy })
	for _, root := range []string{filepath.Dir(paths[0]), filepath.Join(dir, "photos")} {
		for name, want := range map[string]string{"report.txt": "local report", "photos/a.jpg": "jpg"} {
			if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != want {
				t.Fatalf("%s in %s = %q, %v", name, root, got, err)
			}
		}
	}
}

func TestLocalDropRejectsRecursiveCopiesAndExistingFolders(t *testing.T) {
	dir := localFixture(t)
	photos := filepath.Join(dir, "photos")
	for _, target := range []string{dir, photos} {
		if err := copyDroppedPath(dir, target); !errors.Is(err, errLocalCopyInside) {
			t.Fatalf("copy into %q: %v", target, err)
		}
	}
	other := localFixture(t)
	if err := copyDroppedPath(photos, other); !errors.Is(err, os.ErrExist) {
		t.Fatalf("copy into existing folder: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(other, "photos", "a.jpg")); err != nil || string(got) != "jpg" {
		t.Fatalf("existing folder changed: %q, %v", got, err)
	}
}

func TestLocalDropDoesNotFollowLinks(t *testing.T) {
	dir := localFixture(t)
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Join(dir, "photos"), link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := copyDroppedPath(dir, link); !errors.Is(err, errLocalCopyInside) {
		t.Fatalf("copy into descendant via link: %v", err)
	}
	if err := copyDroppedPath(link, t.TempDir()); !errors.Is(err, sftpclient.ErrSymbolicLink) {
		t.Fatalf("copy of symlink: %v", err)
	}
}

func TestLocalDropRollsBackNestedLinkAndAllowsRetry(t *testing.T) {
	source, dir := localFixture(t), t.TempDir()
	// WalkDir visits a.jpg before the link, so there is already a file to undo.
	link := filepath.Join(source, "photos", "z-link")
	if err := os.Symlink("a.jpg", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if err := copyDroppedPath(source, dir); !errors.Is(err, sftpclient.ErrSymbolicLink) {
		t.Fatalf("nested link: %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("destination after failed copy: %v, %v", entries, err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := copyDroppedPath(source, dir); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, filepath.Base(source), "photos", "a.jpg")); err != nil || string(got) != "jpg" {
		t.Fatalf("retried copy: %q, %v", got, err)
	}
}

func TestLocalDropRejectsSpecialFiles(t *testing.T) {
	if info, err := os.Lstat(os.DevNull); err != nil || info.Mode()&os.ModeDevice == 0 || !filepath.IsLocal(filepath.Base(os.DevNull)) {
		t.Skip("no null device in the filesystem")
	}
	if err := copyDroppedPath(os.DevNull, t.TempDir()); !errors.Is(err, sftpclient.ErrNotRegularFile) {
		t.Fatalf("copy of device: %v", err)
	}
}

func TestLocalDropErrorsAreLocalized(t *testing.T) {
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese, i18n.TraditionalChinese} {
		m := i18n.For(language)
		state := &State{messages: m}
		for err, want := range map[error]string{
			sftpclient.ErrSymbolicLink:   m.SFTPErrCopySymlink,
			sftpclient.ErrNotRegularFile: m.SFTPErrCopySpecialFile,
		} {
			if got := state.localFileError(err); got == "" || got != want || got == err.Error() {
				t.Errorf("%s: copy error %v displayed as %q, want %q", language, err, got, want)
			}
		}
	}
}

func TestLocalTerminalFileDropCopiesRefreshesAndReportsConflicts(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	state, session := openLocal(t)
	state.Wake()
	state.Click(hitSFTPOpen)
	state.Paint(&gfx.Canvas{}, gfx.Size{Width: 1400, Height: 900})
	panel := state.contextRect
	source := filepath.Join(t.TempDir(), "test.txt")
	if err := os.WriteFile(source, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	event := gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: panel.X + 40, Y: panel.Y + 100, Paths: []string{source}}
	view := session.files
	if result := state.FileDrop(event); !result.Handled || !view.localBusy || state.modal != modalNone {
		t.Fatalf("file panel did not take the drop: %+v, modal %v", result, state.modal)
	}
	if result := state.FileDrop(event); result.Handled {
		t.Fatal("the busy panel let a second drop through to recording playback")
	}
	waitSFTP(t, state, session, func(v *sftpView) bool { return !v.localBusy })
	if len(view.lfolder.rows) != 1 || view.lfolder.rows[0].entry.Name != "test.txt" {
		t.Fatalf("listing after copy: %+v", view.lfolder.rows)
	}
	if err := os.WriteFile(source, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	state.FileDrop(event)
	waitSFTP(t, state, session, func(v *sftpView) bool { return !v.localBusy })
	if !strings.Contains(view.errorText, state.messages.SFTPErrDirectoryExists) || !strings.Contains(view.errorText, "test.txt") {
		t.Fatalf("duplicate error = %q", view.errorText)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "test.txt")); err != nil || string(got) != "original" {
		t.Fatalf("existing destination = %q, %v", got, err)
	}
}

// A file dropped on a remote terminal whose upload cannot start must not fall
// into recording playback: the page's recording drop area stops at terminal
// panes.
func TestDroppingAFileOnATerminalWithoutAFolderIsNotPlayedAsARecording(t *testing.T) {
	state, _, _, _ := liveSession(t)
	session, _ := state.sessionByIDPointer(state.activeSessionID)
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("plain file"), 0o600); err != nil {
		t.Fatal(err)
	}
	size := gfx.Size{Width: 1400, Height: 900}
	state.Paint(&gfx.Canvas{}, size)
	pane, ok := state.paneForSession(session.ID)
	if !ok {
		t.Fatalf("session %d has no pane", session.ID)
	}
	bounds := pixelBounds(state.workspacePixelBounds(size), pane.Bounds)
	x, y := bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
	if over := state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: x, Y: y}); over.Handled {
		t.Fatal("a terminal that cannot upload accepted the hover as a recording drop")
	}
	if drop := state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: []string{file}}); drop.Handled {
		t.Fatal("a terminal that cannot upload accepted the drop as a recording")
	}
	if state.playback != nil || state.modal == modalRecordingPlayback {
		t.Fatal("a plain file dropped on a terminal opened recording playback")
	}
	for _, item := range state.fileNotices.items {
		if item.title == state.messages.RecordingOpen {
			t.Fatalf("dropping on a terminal reported a recording failure: %+v", item)
		}
	}
}

// A host confined to its interactive session cannot receive dropped files over
// SFTP; the terminal says so instead of treating the file as a recording.
func TestDroppingAFileOnAnInteractiveOnlyTerminalExplainsWhyItCannotUpload(t *testing.T) {
	state, _, _, _ := liveSession(t)
	session, _ := state.sessionByIDPointer(state.activeSessionID)
	session.host.InteractiveOnly = true
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("plain file"), 0o600); err != nil {
		t.Fatal(err)
	}
	size := gfx.Size{Width: 1400, Height: 900}
	state.Paint(&gfx.Canvas{}, size)
	pane, ok := state.paneForSession(session.ID)
	if !ok {
		t.Fatalf("session %d has no pane", session.ID)
	}
	bounds := pixelBounds(state.workspacePixelBounds(size), pane.Bounds)
	x, y := bounds.X+bounds.Width/2, bounds.Y+bounds.Height/2
	if over := state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropOver, X: x, Y: y}); !over.Handled {
		t.Fatal("an interactive-only terminal did not accept the hover")
	}
	if state.terminalDrop != (terminalDrop{}) {
		t.Fatalf("an interactive-only terminal showed an upload target: %+v", state.terminalDrop)
	}
	if drop := state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: x, Y: y, Paths: []string{file}}); !drop.Handled {
		t.Fatal("an interactive-only terminal did not take the drop")
	}
	if len(state.fileNotices.items) == 0 {
		t.Fatal("an interactive-only terminal gave no reason for refusing the drop")
	}
	notice := state.fileNotices.items[len(state.fileNotices.items)-1]
	if notice.title != session.Title || notice.detail != state.messages.SFTPErrInteractiveOnly {
		t.Fatalf("drop notice = %+v, want title %q detail %q", notice, session.Title, state.messages.SFTPErrInteractiveOnly)
	}
	if state.playback != nil || state.modal == modalRecordingPlayback {
		t.Fatal("an interactive-only terminal opened recording playback")
	}
}

// Playback keeps taking a recording dropped on a page that is neither a
// terminal nor a file panel.
func TestDroppingARecordingOutsideTerminalsStillPlaysIt(t *testing.T) {
	state, _, _, _ := liveSession(t)
	state.activeSection = sectionHosts
	recording := terminalRecording{
		cols: 80, rows: 24,
		events: []terminalRecordingEvent{{direction: terminalRecordingOutput, data: []byte("hello\r\n")}},
	}
	path := filepath.Join(t.TempDir(), "demo.cast")
	if err := os.WriteFile(path, encodeAsciicast(&recording, "demo"), 0o600); err != nil {
		t.Fatal(err)
	}
	state.Paint(&gfx.Canvas{}, gfx.Size{Width: 1400, Height: 900})
	if drop := state.FileDrop(gfx.FileDropEvent{Phase: gfx.FileDropDrop, X: 700, Y: 450, Paths: []string{path}}); !drop.Handled {
		t.Fatal("a recording dropped on the hosts page was not accepted")
	}
	if state.modal != modalRecordingPlayback || state.playback == nil || state.playback.title != "demo" {
		t.Fatalf("playback modal=%v play=%+v", state.modal, state.playback)
	}
}

func TestSidebarFolderDropIgnoresOpenTransferCenterBackdrop(t *testing.T) {
	state, session, _, remote := openTestSFTP(t)
	view := session.files
	state.openTransferCenterForQueued()

	var canvas gfx.Canvas
	size := gfx.Size{Width: 1400, Height: 900}
	state.Paint(&canvas, size)
	if !state.transfers.open {
		t.Fatal("transfer center popover did not stay open")
	}

	docsRow := sftpRowIndex(t, view, "docs")
	notesRow := sftpRowIndex(t, view, "notes.txt")
	rowsRect := state.chrome.sftpPanel.listRows
	docsX := rowsRect.X + 40
	docsY := rowsRect.Y + float32(docsRow)*sftpRowHeight + sftpRowHeight/2

	// Confirm the open Transfer Center popover actually registered a full-window
	// dismiss backdrop over the sidebar row, reproducing the real HitTest hijack.
	backdropCoversRow := false
	for _, hit := range canvas.Hits() {
		if hit.ID == hitTransfersDismiss && hit.Backdrop && pointInRect(docsX, docsY, hit.Bounds) {
			backdropCoversRow = true
			break
		}
	}
	if !backdropCoversRow {
		t.Fatal("expected hitTransfersDismiss backdrop to cover the sidebar row")
	}

	source := filepath.Join(t.TempDir(), "bundle")
	if err := os.MkdirAll(filepath.Join(source, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "nested", "hello.txt"), []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}

	over := gfx.FileDropEvent{
		Phase: gfx.FileDropOver, X: docsX, Y: docsY, Target: hitTransfersDismiss, Paths: []string{source},
	}
	if result := state.FileDrop(over); !result.Handled || !view.dropping || view.dropRow != docsRow {
		t.Fatalf("folder hover over backdrop: result=%+v dropping=%v dropRow=%d want %d", result, view.dropping, view.dropRow, docsRow)
	}
	canvas = gfx.Canvas{}
	state.Paint(&canvas, size)
	wantOverlay := fmt.Sprintf(state.messages.Tools.DropTerminalUploadFmt, "docs")
	foundOverlay := false
	for _, txt := range canvas.Texts() {
		if txt.Value == wantOverlay {
			foundOverlay = true
			break
		}
	}
	if !foundOverlay {
		t.Fatalf("sidebar row drop overlay did not name target folder %q", wantOverlay)
	}

	drop := over
	drop.Phase = gfx.FileDropDrop
	if result := state.FileDrop(drop); !result.Handled || view.dropping {
		t.Fatalf("folder drop over backdrop: result=%+v dropping=%v", result, view.dropping)
	}
	waitSFTP(t, state, session, func(v *sftpView) bool {
		return len(v.transfers) == 1 && v.transfers[0].State == sftpclient.TransferCompleted
	})

	remote.mu.Lock()
	inDocs := string(remote.files["/home/test/docs/bundle/nested/hello.txt"])
	inParent := string(remote.files["/home/test/bundle/nested/hello.txt"])
	remote.mu.Unlock()
	if inDocs != "payload" || inParent != "" {
		t.Fatalf("uploaded folder misdirected: inDocs=%q inParent=%q", inDocs, inParent)
	}

	// Dropping onto a regular file row while the backdrop is open targets the
	// current folder and shows its path in the overlay.
	notesY := rowsRect.Y + float32(notesRow)*sftpRowHeight + sftpRowHeight/2
	fileOver := gfx.FileDropEvent{
		Phase: gfx.FileDropOver, X: docsX, Y: notesY, Target: hitTransfersDismiss,
	}
	if result := state.FileDrop(fileOver); !result.Handled || !view.dropping || view.dropRow != sftpDropCurrentDir {
		t.Fatalf("file row hover: result=%+v dropping=%v dropRow=%d want %d", result, view.dropping, view.dropRow, sftpDropCurrentDir)
	}
	canvas = gfx.Canvas{}
	state.Paint(&canvas, size)
	foundPath := false
	for _, txt := range canvas.Texts() {
		if txt.Value == "/home/test" {
			foundPath = true
			break
		}
	}
	if !foundPath {
		t.Fatal("current-directory drop overlay did not display /home/test")
	}

	// Dropping directly onto the visible Transfer Center card itself must not
	// pass through to the panel behind it.
	if surface := state.transfers.surface; surface.Width > 0 && surface.Height > 0 {
		cardOver := gfx.FileDropEvent{
			Phase: gfx.FileDropOver, X: surface.X + surface.Width/2, Y: surface.Y + surface.Height/2, Target: hitTransfersDismiss,
		}
		if result := state.FileDrop(cardOver); result.Handled || view.dropping {
			t.Fatalf("drop over visible transfer card passed through: result=%+v dropping=%v", result, view.dropping)
		}
	}
}

func TestSidebarFolderDropTargetsParentRowScrollAndSkipsBrokenSymlinks(t *testing.T) {
	state, session, _, remote := openTestSFTP(t)
	remote.mu.Lock()
	remote.entries["/home"] = []os.FileInfo{
		workbenchFileInfo{name: "test", mode: os.ModeDir | 0o755},
	}
	remote.mu.Unlock()
	view := session.files
	state.openTransferCenterForQueued()

	var canvas gfx.Canvas
	size := gfx.Size{Width: 1400, Height: 900}
	state.Paint(&canvas, size)

	// 1. Pinned ".." parent row accepts external drops (even when hit-testing
	// returns hitTransfersDismiss) and uploads into the parent directory.
	parentRect := state.chrome.sftpPanel.parentRow.Rect()
	if parentRect.Width <= 0 || parentRect.Height <= 0 {
		t.Fatalf("expected visible parent row rect, got %+v", parentRect)
	}
	px, py := parentRect.X+20, parentRect.Y+parentRect.Height/2
	parentOver := gfx.FileDropEvent{Phase: gfx.FileDropOver, X: px, Y: py, Target: hitTransfersDismiss}
	if result := state.FileDrop(parentOver); !result.Handled || !view.dropping || view.dropRow != sftpDropParentRow {
		t.Fatalf("parent row hover: result=%+v dropping=%v dropRow=%d want %d", result, view.dropping, view.dropRow, sftpDropParentRow)
	}
	canvas = gfx.Canvas{}
	state.Paint(&canvas, size)
	wantParent := fmt.Sprintf(state.messages.Tools.DropTerminalUploadFmt, ".. (home)")
	foundParent := false
	for _, txt := range canvas.Texts() {
		if txt.Value == wantParent {
			foundParent = true
			break
		}
	}
	if !foundParent {
		t.Fatalf("parent row drop overlay did not show %q", wantParent)
	}

	upFolder := filepath.Join(t.TempDir(), "updir")
	if err := os.MkdirAll(upFolder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(upFolder, "a.txt"), []byte("up"), 0o600); err != nil {
		t.Fatal(err)
	}
	parentDrop := parentOver
	parentDrop.Phase = gfx.FileDropDrop
	parentDrop.Paths = []string{upFolder}
	if result := state.FileDrop(parentDrop); !result.Handled {
		t.Fatalf("parent row drop failed: %+v", result)
	}
	waitSFTP(t, state, session, func(v *sftpView) bool {
		return len(v.transfers) == 1 && v.transfers[0].State == sftpclient.TransferCompleted
	})
	remote.mu.Lock()
	inParent := string(remote.files["/home/updir/a.txt"])
	remote.mu.Unlock()
	if inParent != "up" {
		t.Fatalf("parent row drop did not upload to /home/updir/a.txt, got %q", inParent)
	}

	// 2. Broken symlink directory is not targeted as a subfolder.
	docsRow := sftpRowIndex(t, view, "docs")
	view.rows[docsRow].entry.LinkBroken = true
	rowsRect := state.chrome.sftpPanel.listRows
	brokenOver := gfx.FileDropEvent{
		Phase: gfx.FileDropOver, X: rowsRect.X + 20, Y: rowsRect.Y + float32(docsRow)*sftpRowHeight + sftpRowHeight/2, Target: hitTransfersDismiss,
	}
	if result := state.FileDrop(brokenOver); !result.Handled || view.dropRow != sftpDropCurrentDir {
		t.Fatalf("broken symlink dir targeted: result=%+v dropRow=%d", result, view.dropRow)
	}
	view.rows[docsRow].entry.LinkBroken = false

	// 3. Scrolled list resolves the row under the pointer using scrollOffset.
	view.rows = make([]sftpRow, 20)
	for i := range view.rows {
		view.rows[i] = sftpRow{entry: sftpclient.Entry{Name: fmt.Sprintf("dir-%02d", i), Mode: os.ModeDir | 0o755}}
	}
	view.scrollOffset = 5 * sftpRowHeight
	scrollY := rowsRect.Y + 2*sftpRowHeight + sftpRowHeight/2
	if got := state.dropFolderRow(view, gfx.FileDropEvent{X: rowsRect.X + 20, Y: scrollY, Target: hitTransfersDismiss}); got != 7 {
		t.Fatalf("scrolled dropFolderRow = %d, want 7", got)
	}

	// 4. Top marquee gutter above row 0 (at root with no ".." row) targets the
	// current directory rather than truncating a negative offset to row 0.
	view.path = "/"
	view.scrollOffset = 0
	state.Paint(&gfx.Canvas{}, size)
	rowsRect = state.chrome.sftpPanel.listRows
	bodyRect := state.chrome.sftpPanel.listSlot.Rect()
	if rowsRect.Y <= bodyRect.Y {
		t.Fatalf("expected top marquee gutter at root: body=%+v rows=%+v", bodyRect, rowsRect)
	}
	gutterY := bodyRect.Y + (rowsRect.Y-bodyRect.Y)/2
	if got := state.dropFolderRow(view, gfx.FileDropEvent{X: rowsRect.X + 20, Y: gutterY, Target: hitTransfersDismiss}); got != sftpDropCurrentDir {
		t.Fatalf("top gutter dropFolderRow = %d, want %d", got, sftpDropCurrentDir)
	}
}

func TestSFTPWindowDropTopGutterDoesNotTargetFirstFolder(t *testing.T) {
	state, w, remote, host, _ := dualSFTPFixture(t, 1)
	remote.mu.Lock()
	remote.entries["/home"] = []os.FileInfo{
		workbenchFileInfo{name: "test", mode: os.ModeDir | 0o755},
	}
	remote.entries["/"] = []os.FileInfo{
		workbenchFileInfo{name: "home", mode: os.ModeDir | 0o755},
	}
	remote.mu.Unlock()
	view := host.windows[0].view
	remoteSide := sideIndex(false)

	// Navigate to "/" so there is no ".." parent row and the list has its top
	// marquee gutter above row 0.
	up := dualHit(t, view, sftpWindowUp[remoteSide])
	if err := view.Click(up.X+up.Width/2, up.Y+up.Height/2); err != nil {
		t.Fatal(err)
	}
	dualWait(t, state, w, view, func() bool { return !w.testRemoteView().busy && w.folder(false).path == "/home" })
	up = dualHit(t, view, sftpWindowUp[remoteSide])
	if err := view.Click(up.X+up.Width/2, up.Y+up.Height/2); err != nil {
		t.Fatal(err)
	}
	dualWait(t, state, w, view, func() bool { return !w.testRemoteView().busy && w.folder(false).path == "/" })

	folder := w.folder(false)
	if len(folder.rows) == 0 || !folder.rows[0].entry.IsDir() {
		t.Fatalf("expected directory at row 0 of /, got %+v", folder.rows)
	}
	listRect := w.ui.list[remoteSide]
	rowsRect := w.ui.listRows[remoteSide]
	if rowsRect.Y <= listRect.Y {
		t.Fatalf("expected top gutter above listRows: list=%+v rows=%+v", listRect, rowsRect)
	}
	gutterX := rowsRect.X + 20
	gutterY := listRect.Y + (rowsRect.Y-listRect.Y)/2

	target, row, valid := w.dropTargetSide(remoteSide, gutterX, gutterY)
	if !valid || row != -1 || target != "/" {
		t.Fatalf("top gutter dropTargetSide = (%q, %d, %v), want (\"/\", -1, true)", target, row, valid)
	}

	w.drag = sftpWindowDrag{
		active:    true,
		fromSide:  remoteSide,
		fromTabID: w.visibleTabOn(remoteSide).id,
		sourceDir: "/",
		entries:   []sftpclient.Entry{{Name: "other.txt", Mode: 0o644}},
	}
	if move := w.sameSideMoveTarget(gutterX, gutterY); move.kind != sftpMoveTargetNone {
		t.Fatalf("top gutter sameSideMoveTarget = %+v, want none", move)
	}
}
