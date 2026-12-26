package web

import (
	"io/fs"
	"strings"
	"testing"
)

// Issue #305: clicking a pipeline run in the Pipeline Runs sidebar list must
// open a detail view that takes over the main chat pane (same pattern as
// selecting a session), not a bottom panel or modal.
func TestIndexHTMLPipelineRunTakeover(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal("failed to read index.html:", err)
	}
	html := string(data)

	if !strings.Contains(html, `id="pipeline-run-takeover"`) {
		t.Error("expected a pipeline-run-takeover view in the chat pane")
	}
	if !strings.Contains(html, "/pipeline-run-view.js") {
		t.Error("expected index.html to load pipeline-run-view.js")
	}
	// The chat empty-state must yield to the takeover view (and the file browser panel).
	if !strings.Contains(html, "!pipelineRunViewActive()") {
		t.Error("expected chat empty-state to be guarded by !pipelineRunViewActive()")
	}
	if !strings.Contains(html, "!fbPanelOpen && !selectedSessionId") {
		t.Error("expected chat empty-state to be guarded by !fbPanelOpen")
	}
	// The old bottom-of-chat detail panels must be gone.
	if strings.Contains(html, "<!-- Pipeline Run Detail Panel -->") {
		t.Error("expected the bottom Pipeline Run Detail Panel to be replaced by the takeover view")
	}
	if strings.Contains(html, "<!-- Tool Workflow Run Detail Panel") {
		t.Error("expected the bottom Tool Workflow Run Detail Panel to be replaced by the takeover view")
	}
}

// The pipeline-run-view helper module must ship in the embedded static FS and
// expose the takeover-state helpers to both the browser and node tests.
func TestPipelineRunViewModuleEmbedded(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/pipeline-run-view.js")
	if err != nil {
		t.Fatal("failed to read pipeline-run-view.js:", err)
	}
	js := string(data)
	for _, fn := range []string{"pipelineRunViewActive", "pipelineRunLogEntries", "shouldPollPipelineRunDetail"} {
		if !strings.Contains(js, "export function "+fn) {
			t.Errorf("expected pipeline-run-view.js to export %s", fn)
		}
	}
	if !strings.Contains(js, "window._ccPipelineRunViewActive") {
		t.Error("expected pipeline-run-view.js to register a browser global for app.js")
	}
}

func TestIndexHTMLContainsSessionFilterClearButton(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal("failed to read index.html:", err)
	}
	html := string(data)

	if count := strings.Count(html, `sessionFilter = ''`); count < 2 {
		t.Errorf("expected at least 2 session filter clear handlers (desktop + mobile), found %d", count)
	}
}

// Issue #310: pipeline runs must not disappear when switching sessions.
// The toolWorkflowRuns array is global and must not be cleared on session switch.
func TestPipelineRunsSurviveSessionSwitch(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(data)

	// The selectSession method must NOT clear toolWorkflowRuns.
	// Look for the pattern: it should NOT contain "toolWorkflowRuns = []"
	// inside selectSession. We check that selectSession exists but does not
	// reset toolWorkflowRuns.
	if !strings.Contains(js, "async selectSession(") {
		t.Fatal("expected app.js to have a selectSession method")
	}

	// Find the selectSession method body and check it doesn't clear toolWorkflowRuns
	selectIdx := strings.Index(js, "async selectSession(")
	if selectIdx < 0 {
		t.Fatal("could not locate selectSession method")
	}
	// Look for the next method definition (roughly) — check ~2000 chars
	methodBody := js[selectIdx:]
	if len(methodBody) > 2000 {
		methodBody = methodBody[:2000]
	}
	if strings.Contains(methodBody, "toolWorkflowRuns = []") {
		t.Error("selectSession must NOT clear toolWorkflowRuns — pipeline runs should survive session switches (issue #310)")
	}
}

// Issue #310: pipeline runs section must have a refresh button.
func TestPipelineRunsRefreshButton(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal("failed to read index.html:", err)
	}
	html := string(data)

	if !strings.Contains(html, "refreshPipelineRuns") {
		t.Error("expected index.html to have a refreshPipelineRuns button/action (issue #310)")
	}
}

// Issue #310: app.js must have a refreshPipelineRuns method that calls the refresh endpoint.
func TestPipelineRunsRefreshMethod(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(data)

	if !strings.Contains(js, "refreshPipelineRuns") {
		t.Error("expected app.js to define a refreshPipelineRuns method (issue #310)")
	}
	if !strings.Contains(js, "/api/pipeline-runs/refresh") {
		t.Error("expected app.js to call /api/pipeline-runs/refresh endpoint (issue #310)")
	}
}

// Issue #307: the pipeline runs list must surface the "stale" workflow-run
// status distinctly (dedicated pill style + label), not fall back to generic
// rendering.
func TestPipelineRunsListSurfacesStaleStatus(t *testing.T) {
	css, err := fs.ReadFile(staticFiles, "static/style.css")
	if err != nil {
		t.Fatal("failed to read style.css:", err)
	}
	if !strings.Contains(string(css), ".pipeline-status-pill.stale") {
		t.Error("expected style.css to define a .pipeline-status-pill.stale style")
	}

	app, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	if !strings.Contains(string(app), "stale:") {
		t.Error("expected app.js pipelineStatusLabel to include a stale label")
	}
}

// Issue #318: Issues and Pull Requests sidebar panels must have refresh
// buttons and opening the accordion should trigger a data refresh.

func TestIssuesSectionHasRefreshButton(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal("failed to read index.html:", err)
	}
	html := string(data)

	// The Issues header must contain a refresh button (like Skills has)
	if !strings.Contains(html, "refreshIssues") {
		t.Error("expected index.html Issues section to have a refreshIssues button/action (issue #318)")
	}
}

func TestPullRequestsSectionHasRefreshButton(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal("failed to read index.html:", err)
	}
	html := string(data)

	// The Pull Requests header must contain a refresh button (like Skills has)
	if !strings.Contains(html, "refreshPulls") {
		t.Error("expected index.html Pull Requests section to have a refreshPulls button/action (issue #318)")
	}
}

func TestAccordionExpandTriggersRefresh(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(data)

	// app.js must define refreshIssues and refreshPulls methods
	if !strings.Contains(js, "refreshIssues(") {
		t.Error("expected app.js to define a refreshIssues method (issue #318)")
	}
	if !strings.Contains(js, "refreshPulls(") {
		t.Error("expected app.js to define a refreshPulls method (issue #318)")
	}

	// app.js must define expandIssues and expandPulls methods that fetch on expand
	if !strings.Contains(js, "expandIssues(") {
		t.Error("expected app.js to define an expandIssues method that fetches on expand (issue #318)")
	}
	if !strings.Contains(js, "expandPulls(") {
		t.Error("expected app.js to define an expandPulls method that fetches on expand (issue #318)")
	}
	// Skills accordion should also refresh on expand
	if !strings.Contains(js, "expandSkills(") {
		t.Error("expected app.js to define an expandSkills method that fetches on expand (issue #318)")
	}
}

// Issue #337: switchToPullBranch must run a direct shell command (git stash + checkout)
// instead of sending a prompt to Claude, which wastes credits.
// Issue #347: prevent mobile body scroll when iOS keyboard opens.
// The fix must be preventive (CSS on html/body) rather than reactive (scrollTo snap-back).
func TestMobileKeyboardScrollPrevention(t *testing.T) {
	cssData, err := fs.ReadFile(staticFiles, "static/style.css")
	if err != nil {
		t.Fatal("failed to read style.css:", err)
	}
	css := string(cssData)

	mobileIdx := strings.Index(css, "@media (max-width: 768px)")
	if mobileIdx < 0 {
		t.Fatal("expected a @media (max-width: 768px) block in style.css")
	}
	mobileCss := css[mobileIdx:]

	if !strings.Contains(mobileCss, "overflow: clip") {
		t.Error("mobile styles must set overflow: clip on html/body to prevent iOS keyboard-triggered document scroll (issue #347)")
	}

	if !strings.Contains(mobileCss, "overscroll-behavior: none") {
		t.Error("mobile styles must set overscroll-behavior: none on html/body (issue #347)")
	}

	htmlBodyIdx := strings.Index(mobileCss, "html, body")
	if htmlBodyIdx >= 0 {
		ruleEnd := strings.Index(mobileCss[htmlBodyIdx:], "}")
		if ruleEnd > 0 {
			htmlBodyRule := mobileCss[htmlBodyIdx : htmlBodyIdx+ruleEnd]
			if strings.Contains(htmlBodyRule, "position: fixed") || strings.Contains(htmlBodyRule, "position:fixed") {
				t.Error("mobile html,body must NOT use position:fixed — it breaks iOS Safari layout when the keyboard opens (issue #347)")
			}
		}
	}

	jsData, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(jsData)
	if !strings.Contains(js, "scrollingElement.scrollTop") {
		t.Error("app.js must include a scroll guard that resets scrollingElement.scrollTop on mobile as a fallback for older iOS (issue #347)")
	}
}

func TestIPadViewportScrollPrevention(t *testing.T) {
	jsData, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(jsData)

	// The visualViewport handler must set --viewport-offset-top so CSS can
	// react to the keyboard pushing the viewport on iPad (#388).
	if !strings.Contains(js, "--viewport-offset-top") {
		t.Error("app.js must set --viewport-offset-top CSS variable from visualViewport.offsetTop (issue #388)")
	}

	// Must listen for 'scroll' events on visualViewport, not just 'resize',
	// because iOS fires scroll events when the keyboard pushes the viewport.
	if !strings.Contains(js, `visualViewport.addEventListener('scroll'`) {
		t.Error("app.js must listen for 'scroll' events on visualViewport to catch iPad keyboard push (issue #388)")
	}

	// Must call window.scrollTo(0, 0) to prevent the document from scrolling
	// away when the keyboard opens on iPad.
	if !strings.Contains(js, "window.scrollTo(0, 0)") {
		t.Error("app.js must call window.scrollTo(0, 0) in the viewport handler to prevent iPad scroll-away (issue #388)")
	}

	// The base .dashboard rule must use --app-height so the layout adjusts
	// on iPad-width screens (not just at <=768px).
	cssData, err := fs.ReadFile(staticFiles, "static/style.css")
	if err != nil {
		t.Fatal("failed to read style.css:", err)
	}
	css := string(cssData)

	// Find the base .dashboard rule (before any @media block)
	mobileIdx := strings.Index(css, "@media (max-width: 768px)")
	baseCss := css
	if mobileIdx > 0 {
		baseCss = css[:mobileIdx]
	}
	dashIdx := strings.Index(baseCss, ".dashboard")
	if dashIdx < 0 {
		t.Fatal("expected a .dashboard rule before the mobile media query")
	}
	dashRule := baseCss[dashIdx:]
	braceEnd := strings.Index(dashRule, "}")
	if braceEnd > 0 {
		dashRule = dashRule[:braceEnd]
	}
	if !strings.Contains(dashRule, "--app-height") {
		t.Error("base .dashboard rule must use var(--app-height) for height so the layout adjusts on iPad when the keyboard opens (issue #388)")
	}
	if !strings.Contains(dashRule, "overflow: hidden") && !strings.Contains(dashRule, "overflow:hidden") {
		t.Error("base .dashboard rule must set overflow:hidden to prevent document scroll on iPad (issue #388)")
	}
}

// Issue #388: after the iPad keyboard is dismissed, --app-height must reset
// to the full viewport height with no residual offset or gap.  The JS
// updateViewport handler should remove --app-height (letting the CSS fallback
// 100dvh take over) when visualViewport.height matches window.innerHeight,
// and must also clear --viewport-offset-top to 0px.
func TestKeyboardDismissLayoutRestoration(t *testing.T) {
	jsData, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(jsData)

	// The updateViewport handler must detect when the keyboard is fully
	// dismissed (visualViewport.height matches window.innerHeight) and remove
	// the --app-height property so the CSS fallback (100dvh) takes over.
	// A stale pixel value can cause layout issues on rotation or resize.
	if !strings.Contains(js, "removeProperty('--app-height')") {
		t.Error("app.js must call removeProperty('--app-height') when the keyboard is dismissed " +
			"so the CSS fallback 100dvh takes over and no stale pixel value remains (issue #388)")
	}

	// The handler must compare visualViewport.height against
	// window.innerHeight to detect keyboard dismissal.
	if !strings.Contains(js, "innerHeight") {
		t.Error("app.js updateViewport must compare visualViewport.height to window.innerHeight " +
			"to detect keyboard dismissal (issue #388)")
	}
}

func TestSwitchToPullBranchUsesShellNotPrompt(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(data)

	// Find the switchToPullBranch method body
	idx := strings.Index(js, "switchToPullBranch(")
	if idx < 0 {
		t.Fatal("expected app.js to have a switchToPullBranch method")
	}
	methodBody := js[idx:]
	if len(methodBody) > 1500 {
		methodBody = methodBody[:1500]
	}

	// Must NOT send a Claude prompt via sendManagedMessage (wastes credits)
	if strings.Contains(methodBody, "sendManagedMessage") {
		t.Error("switchToPullBranch must NOT call sendManagedMessage — use a direct shell command instead (issue #337)")
	}

	// Must use the shell endpoint for managed sessions (executeShell or /shell API)
	if !strings.Contains(methodBody, "/shell") && !strings.Contains(methodBody, "executeShell") {
		t.Error("switchToPullBranch must execute a shell command via executeShell or the /shell API (issue #337)")
	}

	// Must stash uncommitted changes before switching
	if !strings.Contains(methodBody, "git stash") {
		t.Error("switchToPullBranch must stash uncommitted changes before switching branches (issue #337)")
	}

	// Must checkout the PR branch
	if !strings.Contains(methodBody, "git checkout") || !strings.Contains(methodBody, "git fetch") {
		t.Error("switchToPullBranch must fetch and checkout the PR branch (issue #337)")
	}
}

// Issue #371: the mobile Skills tab must include a text filter input so users
// can search/filter the skills list, matching the desktop sidebar behaviour.
// document.querySelector('.mobile-menu-overlay [x-model="skillsTextFilter"]')
// must NOT return null.
func TestMobileSkillsTabHasTextFilter(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal("failed to read index.html:", err)
	}
	html := string(data)

	// Locate the mobile-menu-overlay section
	mobileOverlayIdx := strings.Index(html, `class="mobile-menu-overlay"`)
	if mobileOverlayIdx < 0 {
		t.Fatal("expected a mobile-menu-overlay element in index.html")
	}
	mobileSection := html[mobileOverlayIdx:]

	// Within the mobile overlay, find the skills tab content panel
	// (x-show="mobileTab === 'skills'" is the content div, not the tab button)
	skillsContentMarker := `x-show="mobileTab === 'skills'"`
	skillsTabIdx := strings.Index(mobileSection, skillsContentMarker)
	if skillsTabIdx < 0 {
		t.Fatal("expected a skills tab content panel (x-show) inside the mobile menu overlay")
	}
	// Get the skills tab region up to the next x-show tab panel
	skillsRegion := mobileSection[skillsTabIdx:]
	nextPanelIdx := strings.Index(skillsRegion[1:], `x-show="mobileTab === '`)
	if nextPanelIdx > 0 {
		skillsRegion = skillsRegion[:nextPanelIdx+1]
	} else if len(skillsRegion) > 5000 {
		skillsRegion = skillsRegion[:5000]
	}

	// The mobile skills tab must have a skillsTextFilter input
	if !strings.Contains(skillsRegion, `x-model="skillsTextFilter"`) {
		t.Error("mobile Skills tab is missing a text filter input (x-model=\"skillsTextFilter\"); " +
			"document.querySelector('.mobile-menu-overlay [x-model=\"skillsTextFilter\"]') returns null (issue #371)")
	}

	// It must also have a clear button for the filter
	if !strings.Contains(skillsRegion, `skillsTextFilter = ''`) {
		t.Error("mobile Skills tab text filter is missing a clear button (issue #371)")
	}
}

// Issue #362: the enforcement mode toggle must appear in the managed session header.
func TestSkillEnforcementModeToggleInUI(t *testing.T) {
	data, err := fs.ReadFile(staticFiles, "static/index.html")
	if err != nil {
		t.Fatal("failed to read index.html:", err)
	}
	html := string(data)

	// The HTML must contain a select with enforcement mode options
	if !strings.Contains(html, "skill_enforcement_mode") {
		t.Error("expected index.html to reference skill_enforcement_mode")
	}
	if !strings.Contains(html, `value="structural"`) {
		t.Error("expected Structural option in enforcement mode toggle")
	}
	if !strings.Contains(html, `value="prompt"`) {
		t.Error("expected Prompt option in enforcement mode toggle")
	}
	if !strings.Contains(html, `value="off"`) {
		t.Error("expected Off option in enforcement mode toggle")
	}
	if !strings.Contains(html, "updateSkillEnforcementMode") {
		t.Error("expected updateSkillEnforcementMode handler in HTML")
	}

	// The app.js must contain the fetch call
	jsData, err := fs.ReadFile(staticFiles, "static/app.js")
	if err != nil {
		t.Fatal("failed to read app.js:", err)
	}
	js := string(jsData)

	if !strings.Contains(js, "updateSkillEnforcementMode") {
		t.Error("expected updateSkillEnforcementMode function in app.js")
	}
	if !strings.Contains(js, "/skill-enforcement-mode") {
		t.Error("expected skill-enforcement-mode API call in app.js")
	}
}
