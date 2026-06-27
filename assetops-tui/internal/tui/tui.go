package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"assetops/internal/agent"
	"assetops/internal/config"
	"assetops/internal/ollama"
	"assetops/internal/stack"
)

// ── Palette ───────────────────────────────────────────────────────────────────
// lazydocker/lazygit vibe: dark bg, cyan accents, green=ok, red=err, yellow=warn

var (
	colBg       = lipgloss.Color("#1a1b26") // deep navy
	colBorder   = lipgloss.Color("#3b4261")
	colAccent   = lipgloss.Color("#7aa2f7") // blue
	colGreen    = lipgloss.Color("#9ece6a")
	colRed      = lipgloss.Color("#f7768e")
	colYellow   = lipgloss.Color("#e0af68")
	colCyan     = lipgloss.Color("#7dcfff")
	colFg       = lipgloss.Color("#c0caf5")
	colFgDim    = lipgloss.Color("#565f89")
	colSelected = lipgloss.Color("#364A82")

	styleBase = lipgloss.NewStyle().Background(colBg).Foreground(colFg)

	styleBorder = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colBorder)

	styleBorderActive = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(colAccent)

	styleTitle = lipgloss.NewStyle().
			Foreground(colAccent).
			Bold(true).
			Padding(0, 1)

	styleSelected = lipgloss.NewStyle().
			Background(colSelected).
			Foreground(colCyan).
			Bold(true)

	styleInstalled = lipgloss.NewStyle().Foreground(colGreen)
	styleAvail     = lipgloss.NewStyle().Foreground(colFgDim)
	styleError     = lipgloss.NewStyle().Foreground(colRed)
	styleWarn      = lipgloss.NewStyle().Foreground(colYellow)
	styleOk        = lipgloss.NewStyle().Foreground(colGreen)

	styleKeyHint = lipgloss.NewStyle().
			Foreground(colFgDim).
			Background(colBg)
)

// ── Focus panels ──────────────────────────────────────────────────────────────

type panel int

const (
	panelModels panel = iota
	panelChat
	panelStack
)

// ── Pane: model browser ───────────────────────────────────────────────────────

type modelEntry struct {
	info      *ollama.ModelInfo // nil = not installed
	registry  ollama.RegistryModel
	installed bool
}

// ── Messages ──────────────────────────────────────────────────────────────────

type msgModelsLoaded struct{ installed []ollama.ModelInfo }
type msgStackStatus struct{ s stack.Status }
type msgStreamLine struct{ line agent.StreamLine }
type msgPullProgress struct {
	model string
	p     ollama.PullProgress
}
type msgPullDone struct{ model string; err error }
type msgErr struct{ err error }
type msgTick struct{}

// ── Main model ────────────────────────────────────────────────────────────────

type Model struct {
	cfg    config.Config
	ollama *ollama.Client

	// layout
	width, height int
	focus         panel

	// left: model browser
	entries      []modelEntry
	modelCursor  int
	modelFilter  string // "installed" | "all"
	pulling      map[string]ollama.PullProgress
	pullSpinner  spinner.Model

	// top-right: stack
	stackStatus stack.Status
	stackOp     string // pending op label
	stackCursor int

	// bottom-right: chat
	input    textarea.Model
	chatVP   viewport.Model
	chatBuf  []chatLine
	running  bool
	runSpin  spinner.Model

	// agent config (cycle with tab/keys)
	selectedAgent string
	selectedModel string

	// status bar
	statusMsg  string
	statusErr  bool
	statusTime time.Time

	streamCh chan agent.StreamLine // active query stream; nil when idle

	stackH   int
    chatBoxH int
    mainW    int
}

type chatLine struct {
	role string // "user" | "agent" | "plan" | "traj" | "err"
	text string
}

func New(cfg config.Config) Model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = lipgloss.NewStyle().Foreground(colCyan)

	rsp := spinner.New()
	rsp.Spinner = spinner.MiniDot
	rsp.Style = lipgloss.NewStyle().Foreground(colYellow)

	ta := textarea.New()
	ta.Placeholder = "Ask a question... (Enter to send, Shift+Enter newline)"
	ta.CharLimit = 2000
	ta.SetWidth(60)
	ta.SetHeight(3)
	ta.ShowLineNumbers = false
	ta.KeyMap.InsertNewline.SetKeys("shift+enter")
	ta.Focus()

	vp := viewport.New(60, 20)

	m := Model{
		cfg:           cfg,
		ollama:        ollama.New(cfg.OllamaBase),
		focus:         panelChat,
		modelFilter:   "all",
		pulling:       make(map[string]ollama.PullProgress),
		pullSpinner:   sp,
		runSpin:       rsp,
		input:         ta,
		chatVP:        vp,
		selectedAgent: cfg.DefaultAgent,
		selectedModel: cfg.DefaultModel,
	}

	// build combined model list
	m.buildEntries(nil)
	return m
}

func (m *Model) buildEntries(installed []ollama.ModelInfo) {
	installedSet := make(map[string]*ollama.ModelInfo)
	for i := range installed {
		installedSet[installed[i].Name] = &installed[i]
	}

	var entries []modelEntry
	seen := make(map[string]bool)

	// registry models first
	for _, rm := range ollama.KnownModels {
		info := installedSet[rm.Name]
		entries = append(entries, modelEntry{
			info:      info,
			registry:  rm,
			installed: info != nil,
		})
		seen[rm.Name] = true
	}

	// installed models not in registry
	for i := range installed {
		if !seen[installed[i].Name] {
			cp := installed[i]
			entries = append(entries, modelEntry{
				info:      &cp,
				registry:  ollama.RegistryModel{Name: installed[i].Name, Description: "(local)"},
				installed: true,
			})
		}
	}

	m.entries = entries
}

// ── Init ──────────────────────────────────────────────────────────────────────

func (m Model) Init() tea.Cmd {
	return tea.Batch(
		m.pullSpinner.Tick,
		m.runSpin.Tick,
		loadModels(m.ollama),
		loadStack(),
		tickEvery(5*time.Second),
	)
}

func loadModels(c *ollama.Client) tea.Cmd {
	return func() tea.Msg {
		models, _ := c.List()
		return msgModelsLoaded{installed: models}
	}
}

func loadStack() tea.Cmd {
	return func() tea.Msg {
		s, _ := stack.PS()
		return msgStackStatus{s: s}
	}
}

func tickEvery(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(t time.Time) tea.Msg { return msgTick{} })
}

// ── Update ────────────────────────────────────────────────────────────────────

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.relayout()

	case tea.KeyMsg:
		if cmd := m.handleKey(msg); cmd != nil {
			cmds = append(cmds, cmd)
		}

	case msgModelsLoaded:
		m.buildEntries(msg.installed)

	case msgStackStatus:
		m.stackStatus = msg.s
		m.stackOp = ""
		m.relayout() // stack height may have changed

	case msgStreamLine:
		l := msg.line
		if l.Done {
			m.running = false
			m.streamCh = nil
			m.status("Done", false)
		} else {
			role := "agent"
			if l.IsError {
				role = "err"
			}
			m.appendChat(role, l.Text)
			// keep draining — this is the missing piece
			if m.streamCh != nil {
				cmds = append(cmds, continueStream(m.streamCh))
			}
		}
		m.chatVP.GotoBottom()

	case msgPullProgress:
		m.pulling[msg.model] = msg.p
		if msg.p.Status == "success" {
			delete(m.pulling, msg.model)
			m.status("Pulled "+msg.model, false)
			cmds = append(cmds, loadModels(m.ollama))
		}

	case msgPullDone:
		delete(m.pulling, msg.model)
		if msg.err != nil {
			m.status("Pull failed: "+msg.err.Error(), true)
		} else {
			m.status("Pulled "+msg.model, false)
			cmds = append(cmds, loadModels(m.ollama))
		}

	case msgErr:
		m.status(msg.err.Error(), true)

	case msgTick:
		cmds = append(cmds, loadStack(), tickEvery(5*time.Second))

	case spinner.TickMsg:
		var c1, c2 tea.Cmd
		m.pullSpinner, c1 = m.pullSpinner.Update(msg)
		m.runSpin, c2 = m.runSpin.Update(msg)
		cmds = append(cmds, c1, c2)
	}

	// always update textarea and viewport
	var c1, c2 tea.Cmd
	m.input, c1 = m.input.Update(msg)
	m.chatVP, c2 = m.chatVP.Update(msg)
	cmds = append(cmds, c1, c2)

	return m, tea.Batch(cmds...)
}

func (m *Model) handleKey(msg tea.KeyMsg) tea.Cmd {
	// global
	switch msg.String() {
	case "ctrl+c", "ctrl+q":
		return tea.Quit
	case "q":
		if m.focus != panelChat {
			return tea.Quit
		}
		return nil
	case "ctrl+\\":
		if m.focus == panelChat {
			m.focus = panelModels
			m.input.Blur()
		} else {
			m.focus = panelChat
			m.input.Focus()
		}
		return nil
	case "tab":
		m.focus = (m.focus + 1) % 3
		if m.focus == panelChat {
			m.input.Focus()
		} else {
			m.input.Blur()
		}
		return nil
	case "shift+tab":
		m.focus = (m.focus + 2) % 3
		return nil
	}

	switch m.focus {

	case panelModels:
		return m.handleModelKey(msg)

	case panelStack:
		return m.handleStackKey(msg)

	case panelChat:
		switch msg.String() {
		case "enter":
			q := strings.TrimSpace(m.input.Value())
			if q == "" || m.running {
				return nil
			}
			m.input.Reset()
			return m.runQuery(q)
		case "ctrl+a":
			// cycle agent
			m.cycleAgent()
		case "ctrl+m":
			// cycle model
			m.cycleModel()
		}
	}
	return nil
}

func (m *Model) handleModelKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "j", "down":
		if m.modelCursor < len(m.entries)-1 {
			m.modelCursor++
		}
	case "k", "up":
		if m.modelCursor > 0 {
			m.modelCursor--
		}
	case "i", "enter":
		// install selected model
		if m.modelCursor < len(m.entries) {
			e := m.entries[m.modelCursor]
			if !e.installed {
				return m.startPull(e.registry.Name)
			}
		}
	case "x":
		// delete selected installed model
		if m.modelCursor < len(m.entries) {
			e := m.entries[m.modelCursor]
			if e.installed {
				return m.deleteModel(e.registry.Name)
			}
		}
	case "u":
		// use selected model
		if m.modelCursor < len(m.entries) {
			e := m.entries[m.modelCursor]
			m.selectedModel = "litellm_proxy/" + strings.Split(e.registry.Name, ":")[0] + ":" + func() string {
				parts := strings.SplitN(e.registry.Name, ":", 2)
				if len(parts) == 2 {
					return parts[1]
				}
				return "latest"
			}()
			m.status("Model → "+e.registry.Name, false)
		}
	case "f":
		if m.modelFilter == "all" {
			m.modelFilter = "installed"
		} else {
			m.modelFilter = "all"
		}
	case "r":
		return loadModels(m.ollama)
	}
	return nil
}

func (m *Model) handleStackKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "u":
		m.stackOp = "up"
		return func() tea.Msg {
			stack.Up()
			s, _ := stack.PS()
			return msgStackStatus{s: s}
		}
	case "d":
		m.stackOp = "down"
		return func() tea.Msg {
			stack.Down()
			s, _ := stack.PS()
			return msgStackStatus{s: s}
		}
	case "s":
		return func() tea.Msg {
			stack.Stop()
			s, _ := stack.PS()
			return msgStackStatus{s: s}
		}
	case "p":
		return func() tea.Msg {
			stack.Pause()
			s, _ := stack.PS()
			return msgStackStatus{s: s}
		}
	case "r":
		return loadStack()
	}
	return nil
}

func (m *Model) startPull(name string) tea.Cmd {
	m.pulling[name] = ollama.PullProgress{Status: "starting"}
	m.status("Pulling "+name+"...", false)
	return func() tea.Msg {
		ch := make(chan ollama.PullProgress, 32)
		var lastErr error
		go func() {
			lastErr = ollama.New(m.cfg.OllamaBase).Pull(name, func(p ollama.PullProgress) {
				ch <- p
			})
			close(ch)
		}()
		for p := range ch {
			_ = p // progress collected but we return after done
		}
		return msgPullDone{model: name, err: lastErr}
	}
}

// For streaming pull progress we need a different approach — use a channel cmd
func (m *Model) startPullStream(name string) tea.Cmd {
	m.pulling[name] = ollama.PullProgress{Status: "queued"}
	return func() tea.Msg {
		p := ollama.PullProgress{Status: "starting"}
		return msgPullProgress{model: name, p: p}
	}
}

func (m *Model) deleteModel(name string) tea.Cmd {
	return func() tea.Msg {
		if err := ollama.New(m.cfg.OllamaBase).Delete(name); err != nil {
			return msgErr{err: err}
		}
		models, _ := ollama.New(m.cfg.OllamaBase).List()
		return msgModelsLoaded{installed: models}
	}
}

func (m *Model) runQuery(q string) tea.Cmd {
	m.running = true
	m.appendChat("user", q)
	m.appendChat("agent", fmt.Sprintf("[%s @ %s]", m.selectedAgent, m.selectedModel))
	m.chatVP.GotoBottom()
	m.status("Running...", false)

	ch := make(chan agent.StreamLine, 64)
	m.streamCh = ch
	// start goroutine here so ch is immediately readable
	go agent.Run(m.cfg, m.selectedAgent, m.selectedModel, q,
		[]string{"--show-plan", "--show-trajectory"}, ch)
	return continueStream(ch)
}

// continueStream keeps consuming from a running query
// ponytail: we re-issue this cmd after each msgStreamLine until Done
func continueStream(ch <-chan agent.StreamLine) tea.Cmd {
	return func() tea.Msg {
		l := <-ch
		return msgStreamLine{line: l}
	}
}

func (m *Model) cycleAgent() {
	for i, a := range agent.Agents {
		if a == m.selectedAgent {
			m.selectedAgent = agent.Agents[(i+1)%len(agent.Agents)]
			return
		}
	}
	m.selectedAgent = agent.Agents[0]
}

func (m *Model) cycleModel() {
	var installed []string
	for _, e := range m.entries {
		if e.installed {
			installed = append(installed, "litellm_proxy/"+e.registry.Name)
		}
	}
	if len(installed) == 0 {
		return
	}
	for i, md := range installed {
		if md == m.selectedModel {
			m.selectedModel = installed[(i+1)%len(installed)]
			return
		}
	}
	m.selectedModel = installed[0]
}

func (m *Model) appendChat(role, text string) {
	m.chatBuf = append(m.chatBuf, chatLine{role: role, text: text})
	m.chatVP.SetContent(m.renderChat())
}

func (m *Model) status(msg string, isErr bool) {
	m.statusMsg = msg
	m.statusErr = isErr
	m.statusTime = time.Now()
}

func (m *Model) relayout() {
    const sideW   = 30
    const statusH = 2
    const boxOverhead = 7

    mainW := m.width - sideW - 3

    // stack height = border(2) + title(1) + services + hint(1), min 5
    nSvcs := len(m.stackStatus.Services)
    if nSvcs == 0 {
        nSvcs = 1 // "no services" line
    }
    stackH := nSvcs + 4
    if stackH > m.height/3 {
        stackH = m.height / 3
    }

    chatBoxH := m.height - statusH - stackH
    vpH := chatBoxH - boxOverhead
    if vpH < 3 {
        vpH = 3
    }

    m.stackH   = stackH
    m.chatBoxH = chatBoxH
    m.mainW    = mainW

    m.input.SetWidth(mainW - 4)
    m.chatVP.Width  = mainW - 4
    m.chatVP.Height = vpH
}

func (m Model) borderFor(p panel) lipgloss.Style {
    if m.focus == p {
        return styleBorderActive
    }
    return styleBorder
}

// ── View ──────────────────────────────────────────────────────────────────────

func (m Model) View() string {
    if m.width == 0 {
        return "Loading..."
    }

    sideW := 30

    // ── Left: model browser ───────────────────────────────────────────────────
    side := m.viewModels(sideW-2, m.height-4)
    title := styleTitle.Render("󰡨 Models")
    sideBox := m.borderFor(panelModels).
        Width(sideW - 2).Height(m.height - 4).
        Render(title + "\n" + side)

    // ── Top-right: stack ──────────────────────────────────────────────────────
    stackView := m.viewStack(m.mainW-4, m.stackH-4)
    stackTitle := styleTitle.Render(" Stack")
    stackBox := m.borderFor(panelStack).
        Width(m.mainW - 2).Height(m.stackH).
        Render(stackTitle + "\n" + stackView)

    // ── Bottom-right: chat (fills remaining height exactly) ───────────────────
    chatTitle := styleTitle.Render(fmt.Sprintf("󰭻 Chat  [%s @ %s]",
        styleOk.Render(m.selectedAgent),
        styleWarn.Render(shortModel(m.selectedModel))))

    inputLine := m.input.View()
    if m.running {
        inputLine = m.runSpin.View() + styleWarn.Render(" running...")
    }

    chatBox := m.borderFor(panelChat).
        Width(m.mainW - 2).Height(m.chatBoxH).
        Render(chatTitle + "\n" + m.chatVP.View() + "\n" + inputLine)

    // ── Assemble ──────────────────────────────────────────────────────────────
    rightCol := lipgloss.JoinVertical(lipgloss.Left, stackBox, chatBox)
    body     := lipgloss.JoinHorizontal(lipgloss.Top, sideBox, " ", rightCol)

    return lipgloss.JoinVertical(lipgloss.Left, body, m.viewStatusBar(), m.viewKeyBar())
}

func (m Model) viewModels(w, h int) string {
	var sb strings.Builder

	// filter toggle
	filter := styleKeyHint.Render(fmt.Sprintf("[f] filter: %s", m.modelFilter))
	sb.WriteString(filter + "\n")

	visible := 0
	for i, e := range m.entries {
		if m.modelFilter == "installed" && !e.installed {
			continue
		}
		if visible >= h-3 {
			break
		}

		// pull progress
		prog, pulling := m.pulling[e.registry.Name]

		name := e.registry.Name
		var indicator string
		switch {
		case pulling:
			pct := ""
			if prog.Total > 0 {
				pct = fmt.Sprintf(" %d%%", prog.Completed*100/prog.Total)
			}
			indicator = m.pullSpinner.View() + styleWarn.Render(pct)
		case e.installed:
			indicator = styleInstalled.Render("✓")
		default:
			indicator = styleAvail.Render("·")
		}

		line := fmt.Sprintf("%s %s", indicator, truncate(name, w-4))
		if i == m.modelCursor {
			line = styleSelected.Width(w - 2).Render(line)
			// show description below cursor
			sb.WriteString(line + "\n")
			desc := styleAvail.Render(truncate(e.registry.Description, w-4))
			sb.WriteString("  " + desc + "\n")
			visible += 2
		} else {
			sb.WriteString(styleBase.Width(w - 2).Render(line) + "\n")
			visible++
		}
	}
	return sb.String()
}

func (m Model) viewStack(w, h int) string {
	if len(m.stackStatus.Services) == 0 {
		return styleAvail.Render("  no services — press u to start") + "\n" +
			styleKeyHint.Render("[u]up [d]down [s]stop [p]pause [r]refresh")
	}

	var sb strings.Builder
	for _, svc := range m.stackStatus.Services {
		state := svc.State
		var stateStyle lipgloss.Style
		switch stack.StateColor(state) {
		case "running":
			stateStyle = styleOk
		case "exited":
			stateStyle = styleError
		case "paused":
			stateStyle = styleWarn
		default:
			stateStyle = styleAvail
		}

		health := ""
		if svc.Health != "" {
			health = " (" + svc.Health + ")"
		}

		line := fmt.Sprintf("  %-25s %s%s",
			truncate(svc.Name, 25),
			stateStyle.Render(state),
			styleAvail.Render(health))
		sb.WriteString(line + "\n")
	}

	if m.stackOp != "" {
		sb.WriteString(styleWarn.Render("  → "+m.stackOp+"...") + "\n")
	}

	sb.WriteString("\n" + styleKeyHint.Render("[u]up [d]down [s]stop [p]pause [r]refresh"))
	return sb.String()
}

func (m Model) renderChat() string {
	var sb strings.Builder
	for _, l := range m.chatBuf {
		switch l.role {
		case "user":
			sb.WriteString(lipgloss.NewStyle().Foreground(colCyan).Bold(true).Render("▶ ") + l.text + "\n")
		case "agent":
			sb.WriteString(styleAvail.Render(l.text) + "\n")
		case "plan":
			sb.WriteString(styleWarn.Render("  [plan] ") + l.text + "\n")
		case "traj":
			sb.WriteString(lipgloss.NewStyle().Foreground(colFgDim).Render("  "+l.text) + "\n")
		case "err":
			sb.WriteString(styleError.Render("  ✗ "+l.text) + "\n")
		}
	}
	return sb.String()
}

func (m Model) viewStatusBar() string {
	msg := m.statusMsg
	if time.Since(m.statusTime) > 5*time.Second {
		msg = ""
	}
	var s string
	if msg != "" {
		if m.statusErr {
			s = styleError.Render(" ✗ " + msg)
		} else {
			s = styleOk.Render(" ✓ " + msg)
		}
	} else {
		s = styleAvail.Render(" assetops")
	}
	return lipgloss.NewStyle().Width(m.width).Background(colBg).Render(s)
}

func (m Model) viewKeyBar() string {
	hints := []string{
		"tab:focus", "ctrl+a:agent", "ctrl+m:model",
		"i:install", "x:delete", "u:use", "ctrl+q:quit", "q:quit (panels only)", "ctrl+\\:toggle chat focus",
	}
	return styleKeyHint.Width(m.width).Render(strings.Join(hints, "  "))
}

// ── helpers ───────────────────────────────────────────────────────────────────

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n-1] + "…"
}

func shortModel(s string) string {
	s = strings.TrimPrefix(s, "litellm_proxy/")
	s = strings.TrimPrefix(s, "watsonx/")
	return s
}

// Run starts the TUI.
func Run(cfg config.Config) error {
	m := New(cfg)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	_, err := p.Run()
	return err
}
