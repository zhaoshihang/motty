package workbench

import (
	"strings"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"motty/internal/ai/agent"
	"motty/internal/ai/risk"
	"motty/internal/i18n"
)

func agentPanel(t *testing.T) *State {
	t.Helper()
	state, _ := panelState(t, nil)
	withModel(t, state)
	state.ai.open = true
	state.setAIMode(agent.ModeAgent)
	return state
}

func openAIPanelView(t testing.TB, state *State) *headless.Session {
	t.Helper()
	view, err := headless.Open(state.WindowConfig(app.Config{
		Width: 1400, Height: 900, Tree: Tree(), Paint: state.Paint, OnResize: state.Resize,
		OnPointer: state.Pointer, OnKey: state.Key, OnShortcut: state.Shortcut, OnScroll: state.Scroll,
		TextInput: state.AIPanelInput,
	}), nil, headless.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestApprovalRiskBadgeShowsTheCurrentReasonsOnHover(t *testing.T) {
	state := agentPanel(t)
	state.setLanguage(i18n.Chinese)
	state.ai.panelWidth = aiPanelMin
	const command = `sudo -n ss -H -tulnp | python3 -c 'import sys; print(len(sys.stdin.readlines()))'`
	assessment := risk.Classify(command)
	if assessment.Level != risk.High || len(assessment.Reasons) < 2 {
		t.Fatalf("unexpected assessment for the piped command: %+v", assessment)
	}
	first := approvalFixture(state, risk.Critical, true)
	first.request.Assessment.Reasons = []string{"", "  affects all volumes  "}
	second := approvalFixture(state, risk.High, false)
	second.request.Summary, second.request.Assessment = command, assessment
	view := openAIPanelView(t, state)
	defer view.Close()
	if err := view.Rest(); err != nil {
		t.Fatal(err)
	}
	checkHover := func(label string, reasons []string) gfx.Rect {
		t.Helper()
		badge, ok := canvasHit(view.Snapshot().Hits, hitAIApprovalRisk)
		if !ok || badge.Label != label || badge.Hint != strings.Join(reasons, "\n") {
			t.Fatalf("risk badge = %+v, want %q with reasons %q", badge, label, reasons)
		}
		b := badge.Bounds
		if err := view.Move(b.Right()-12, b.Y+b.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := view.Rest(); err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, text := range view.Snapshot().Texts {
			if text.Layer == tooltipLayer {
				lines = append(lines, text.Value)
			}
		}
		if got := strings.Join(lines, " "); got != strings.Join(reasons, " ") {
			t.Fatalf("hovered tooltip = %q, want reasons %q", got, reasons)
		}
		return b
	}
	checkHover(state.messages.AIPanel.RiskCritical, []string{"affects all volumes"})
	state.dropApproval(first)
	if err := view.Driver().Paint(); err != nil {
		t.Fatal(err)
	}
	b := checkHover(state.messages.AIPanel.RiskHigh, assessment.Reasons)
	if err := view.Move(b.X-4, b.Y+b.Height/2); err != nil {
		t.Fatal(err)
	}
	if state.tooltip.Showing() == hitAIApprovalRisk {
		t.Fatal("risk reasons stayed visible after the pointer left the badge")
	}
	if err := view.Click(b.Right()-12, b.Y+b.Height/2); err != nil {
		t.Fatal(err)
	}
	if len(state.ai.approvals) != 1 || state.ai.approvals[0] != second {
		t.Fatal("clicking the risk badge answered the pending approval")
	}
}

func TestApprovalRiskBadgeOmitsHelpWithoutHighRiskReasons(t *testing.T) {
	state := agentPanel(t)
	for _, tc := range []struct {
		level      risk.Level
		reasons    []string
		escalation bool
	}{
		{risk.High, nil, false},
		{risk.Critical, []string{" ", "\t"}, false},
		{risk.Medium, []string{"changes a file"}, false},
		{risk.High, []string{"reason for switching modes"}, true},
	} {
		approval := approvalFixture(state, tc.level, false)
		approval.request.Assessment.Reasons, approval.escalation = tc.reasons, tc.escalation
		canvas, _ := paintAt(state, panelWide)
		if hasHit(canvas, hitAIApprovalRisk) {
			t.Errorf("unexpected risk help for %+v", tc)
		}
		state.dropApproval(approval)
	}
}
