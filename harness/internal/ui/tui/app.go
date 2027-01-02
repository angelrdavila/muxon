package tui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/clipboard"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// Options configures an interactive session.
type Options struct {
	Workspace string
	SessionID string
	Trusted   bool
	// Connection is what the session starts with. Its Provider may be nil.
	Connection app.Connection
	Version    string
	Permission string
	// MaxPermission is the highest tier the user may switch to. Empty means full.
	MaxPermission string
	SetupHint     string
	AutoConnect   string
	// Resumed is the conversation to continue. Nil starts a new session.
	Resumed *director.PastSession
	// Claim is that of the session to continue. See [app.ClaimSession].
	Claim *claims.Held
	// Worktree is set when Workspace is the folder of one. See [app.SessionOptions].
	Worktree *app.Worktree
	// NoProject is set for a chat without a project. See [app.SessionOptions].
	NoProject *app.ChatFolder
	// Clipboard is for [app.SessionOptions].
	Clipboard func(context.Context) (clipboard.Content, error)
	// Dictation writes down what the user says. Nil means the microphone and a model on this
	// computer.
	Dictation *app.Dictation
}

// Model is the Bubble Tea session UI.
type Model struct {
	opt         Options
	input       textarea.Model
	keyInput    textinput.Model
	awaitingKey string
	// signIn is set while the user signs in to a provider in the browser.
	signIn      *signingIn
	pickerOpen  bool
	pickerIndex int
	connecting  string
	// addingTo is set while the user types where a model is, adding while muxon gets it, and
	// choosing while the user picks one of several.
	addingTo    *app.ProviderChoice
	sourceInput textinput.Model
	adding      *addingModels
	choosing    *choosingModel
	// pending starts the goal that waits until the user trusts the workspace.
	pending             func(*Model) tea.Cmd
	asking              *askUserMsg
	startCmd            tea.Cmd
	viewport            viewport.Model
	transcript          []entry
	reply               provider.Delta
	replyDrawn          time.Time
	expandTools         bool
	completeIndex       int
	completeDismissed   bool
	modelChoices        []string
	modelsLoading       bool
	modelsAuthoritative bool
	modelEpoch          int
	modelPicker         bool
	modelPickerIndex    int
	modelSearch         textinput.Model
	modelOrder          app.ModelOrder
	modelsNonChat       []provider.ModelInfo
	modelsUnknownKind   int
	// otherModels are the models of the providers that are not in use. othersNote says which
	// ones did not answer, and wanted is the one to use once its provider is connected.
	otherModels   []app.ModelOption
	othersLoading bool
	othersAsked   bool
	othersNote    string
	wanted        app.ModelOption
	state         string
	taskType      string
	rounds        int
	verifies      int
	usage         app.Usage
	modal         *Modal
	lastOutcome   director.Outcome
	lastInterrupt time.Time
	notice        string
	width         int
	height        int
	session       *app.Session
	// docs are the ids of the documents that /docs listed last.
	docs      []app.Document
	events    <-chan tea.Msg
	processes *processWatch
	// attached are the pictures from the clipboard that go with the next goal, and pasting
	// counts the reads of the clipboard that still run.
	attached []app.Attachment
	pasting  int
	// dictation listens to the user, and dictating is what it does now, or nil.
	dictation *app.Dictation
	dictating *dictating
}

// quitWait bounds how long muxon waits at exit for the running goal, the processes and
// the browser to stop.
const quitWait = 8 * time.Second

// shutdown cancels the running goal, waits for it to end and stops the processes, so
// that no command outlives muxon.
func (m Model) shutdown() {
	m.stopAdding()
	m.stopDictating()
	closed := make(chan struct{})
	go func() {
		m.session.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(quitWait):
	}
}

type liveEvent struct {
	ev observability.Event
}

type assistantLine struct {
	text string
}

type askUserMsg struct {
	id       string
	question string
	choices  []string
	// decisions holds the decision behind each choice when the question is about a
	// command or a site.
	decisions []tools.Decision
}

func formatQuestion(question string, choices []string) string {
	var b strings.Builder
	b.WriteString(question)
	for i, c := range choices {
		fmt.Fprintf(&b, "\n%d. %s", i+1, c)
	}
	return b.String()
}

func (m *Model) answerQuestion(line string) {
	m.appendLine("> " + line)
	if err := m.sendAnswer(line); err != nil {
		m.appendLine("[error] " + shortError(err))
	}
	m.requestDone()
}

// requestDone shows that the goal goes on after a request.
func (m *Model) requestDone() {
	m.asking = nil
	m.state = director.StateActing
	m.input.Blur()
}

func (m *Model) sendAnswer(line string) error {
	if m.asking.decisions != nil {
		return m.session.Decide(m.asking.id, m.asking.decision(line))
	}
	if n, ok := chosen(line, len(m.asking.choices)); ok {
		line = m.asking.choices[n]
	}
	return m.session.Answer(m.asking.id, line)
}

// chosen returns the index of the choice that line picks by its number.
func chosen(line string, choices int) (int, bool) {
	n, err := strconv.Atoi(line)
	return n - 1, err == nil && n >= 1 && n <= choices
}

// replyPiece is a part of a reply that the model is still writing.
type replyPiece struct {
	delta provider.Delta
}

// replyInterval limits how often a growing reply is drawn, because each time draws
// the whole transcript.
const replyInterval = 80 * time.Millisecond

// worktreeSetup tells about the setup command of a worktree.
type worktreeSetup struct{ app.WorktreeSetup }

func (e worktreeSetup) line() string {
	if e.Error == "" {
		return "[harness] " + e.Describe()
	}
	return strings.TrimSpace("[error] " + e.Describe() + "\n" + e.Output)
}

// checkStarted tells that a check of the work runs.
type checkStarted struct{ command []string }

func (e checkStarted) line() string {
	return "[harness] verify running: " + tools.FormatCommand(e.command)
}

// commandWaits tells that a command waits for those of other sessions, or no longer does.
type commandWaits struct{ text string }

// folderShared warns that another session works in the same folder.
type folderShared struct{ text string }

// requestApproved tells that auto mode answered the open request.
type requestApproved struct{ id string }

// autoPaused tells that the goal asks although auto mode is on.
type autoPaused struct{ text string }

type goalDone struct {
	out director.Outcome
	err string
}

// NewModel builds the TUI model.
func NewModel(opt Options) Model {
	sess := app.NewSession(app.SessionOptions{
		Workspace: opt.Workspace, ID: opt.SessionID, Past: opt.Resumed, Version: opt.Version,
		Connection: opt.Connection, Trusted: opt.Trusted, Permission: opt.Permission, MaxPermission: opt.MaxPermission,
		Claim: opt.Claim, Worktree: opt.Worktree, NoProject: opt.NoProject, ShareFolder: true,
		Clipboard: opt.Clipboard,
	})
	opt.SessionID = sess.ID()
	ti := textarea.New()
	ti.Placeholder = "Ask muxon to change something  (/help for commands)"
	ti.Prompt = ""
	ti.ShowLineNumbers = false
	ti.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "shift+enter"))
	inputStyle := textarea.Style{
		Base:        lipgloss.NewStyle(),
		CursorLine:  lipgloss.NewStyle(),
		EndOfBuffer: lipgloss.NewStyle().Foreground(colorBorder),
		Placeholder: mutedStyle,
		Prompt:      accentStyle,
		Text:        textStyle,
	}
	ti.FocusedStyle = inputStyle
	ti.BlurredStyle = inputStyle
	ti.Focus()
	keyIn := textinput.New()
	keyIn.Prompt = ""
	keyIn.Placeholder = keyHint
	keyIn.PlaceholderStyle = mutedStyle
	keyIn.EchoMode = textinput.EchoPassword
	keyIn.EchoCharacter = '•'
	m := Model{
		opt:         opt,
		input:       ti,
		keyInput:    keyIn,
		modelSearch: newModelSearch(),
		sourceInput: newSourceInput(),
		viewport:    viewport.New(76, 16),
		state:       "idle",
		width:       80,
		height:      24,
		session:     sess,
		processes:   watchProcesses(sess),
		dictation:   opt.Dictation,
	}
	if m.dictation == nil {
		m.dictation = app.NewDictation(app.DictationOptions{})
	}
	m.layout()
	m.showWorktree()
	if opt.Resumed != nil {
		m.resume()
	}
	switch {
	case m.conn().Provider != nil:
	case opt.AutoConnect != "":
		m.startCmd = m.autoConnect(opt.AutoConnect)
	case len(m.transcript) > 0:
		m.needsProvider()
	}
	if !m.session.Trusted() {
		m.askTrust()
	}
	return m
}

// showWorktree says in which folder of muxon the session works, if it does.
func (m *Model) showWorktree() {
	if m.session.NoProject() {
		m.appendLine("[harness] " + m.session.DescribeNoProject())
	}
	if w := m.session.Worktree(); w != nil {
		m.appendLine("[harness] " + w.Describe())
	}
}

func (m *Model) askTrust() {
	m.modal = NewTrustModal(m.opt.Workspace)
	m.modal.Notice = m.session.TrustNotice()
}

func (m Model) conn() app.Connection { return m.session.Connection() }

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.input.Focus(), m.startCmd, m.processes.next)
}

// LastOutcome is the most recent goal result.
func (m Model) LastOutcome() director.Outcome {
	return m.lastOutcome
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.layout()
		return m, nil
	case providerConnected:
		if errors.Is(msg.err, app.ErrNoModels) && msg.chosen {
			m.connecting = ""
			cmd := m.askSource(msg.choice)
			return m, cmd
		}
		m.finishConnect(msg)
		if msg.err == nil && msg.conn.ModelGuessed {
			cmd := m.openModelPicker()
			return m, cmd
		}
		return m, nil
	case addingNote:
		msg.from.note = msg.text
		return m, listen(msg.from.events)
	case modelsAdded:
		cmd := m.finishAdding(msg)
		return m, cmd
	case signInStarted:
		cmd := m.waitForSignIn(msg)
		return m, cmd
	case signInEnded:
		cmd := m.endSignIn(msg)
		return m, cmd
	case signInCopied:
		m.signInCopied(msg)
		return m, nil
	case pasted:
		cmd := m.finishPaste(msg)
		return m, cmd
	case dictationOffered, dictationNote, dictationEnded, dictationReady, dictated:
		cmd := m.updateDictation(msg)
		return m, cmd
	case textCopied:
		m.appendLine(m.sessionText(msg.err))
		return m, nil
	case docsListed:
		m.showDocs(msg)
		return m, nil
	case docFailed:
		m.appendLine("[error] could not open the document: " + shortError(msg.err))
		return m, nil
	case browserStarted:
		m.finishBrowser(msg)
		return m, nil
	case modelsLoaded:
		m.finishModels(msg)
		m.layout()
		return m, nil
	case othersLoaded:
		m.finishOthers(msg)
		m.layout()
		return m, nil
	case tea.MouseMsg:
		if m.overlayOpen() {
			return m, nil
		}
		var cmd tea.Cmd
		m.viewport, cmd = m.viewport.Update(msg)
		return m, cmd
	case tea.KeyMsg:
		if m.signIn != nil {
			return m.updateSignIn(msg)
		}
		if m.awaitingKey != "" {
			return m.updateKeyPrompt(msg)
		}
		if m.addingTo != nil {
			return m.updateSource(msg)
		}
		if m.choosing != nil {
			return m.updateChoosing(msg)
		}
		if m.pickerOpen {
			return m.updatePicker(msg)
		}
		if m.modelPicker {
			return m.updateModelPicker(msg)
		}
		if m.modal != nil && !m.modal.Done {
			m.modal.Press(msg.String())
			if m.modal.Done {
				cmd := m.applyModal()
				return m, cmd
			}
			return m, nil
		}
		if msg.String() == "ctrl+c" {
			if m.dictationPhase() == listening {
				m.stopDictating()
				return m, nil
			}
			m.Interrupt(time.Now())
			return m, nil
		}
		if msg.String() == "ctrl+o" {
			m.expandTools = !m.expandTools
			m.syncViewport()
			return m, nil
		}
		if msg.String() == "shift+tab" && len(m.currentSuggestions()) == 0 {
			m.setAuto(!m.session.Auto())
			return m, nil
		}
		switch msg.String() {
		case "pgup":
			m.viewport.PageUp()
			return m, nil
		case "pgdown":
			m.viewport.PageDown()
			return m, nil
		}
		if m.inputBusy() {
			return m, nil
		}
		if cmd, ok := m.dictationPress(msg.String()); ok {
			return m, cmd
		}
		if cmd := m.pasteKey(msg); cmd != nil {
			return m, cmd
		}
		if model, cmd, ok := m.updateComplete(msg); ok {
			return model, cmd
		}
		if msg.String() == "enter" {
			line := strings.TrimSpace(m.input.Value())
			m.input.Reset()
			m.completeIndex = 0
			m.completeDismissed = false
			return m.submit(line)
		}
		prev := m.input.Value()
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if m.input.Value() != prev {
			cmd = tea.Batch(cmd, m.noteInputChange())
		}
		return m, cmd
	case processesChanged:
		for _, info := range msg.ended {
			m.appendLine("[harness] " + info.Name + " " + app.DescribeProcess(info) + " · /processes " + info.Name + " shows its output")
		}
		return m, m.processes.next
	case pictureOpened:
		m.appendLine(msg.line())
		return m, nil
	case processStopped:
		m.appendLine("[harness] stopped " + msg.name)
		return m, nil
	case picturesTaken:
		m.showTaken(msg.GoalPictures)
		return m, listen(m.events)
	case liveEvent:
		m.applyEvent(msg.ev)
		return m, listen(m.events)
	case assistantLine:
		m.appendLine("[assistant] " + msg.text)
		return m, listen(m.events)
	case replyPiece:
		m.reply = app.Join(m.reply, msg.delta)
		if now := time.Now(); !msg.delta.Reset && now.Sub(m.replyDrawn) >= replyInterval {
			m.replyDrawn = now
			m.syncViewport()
		}
		return m, listen(m.events)
	case toolMsg:
		m.applyTool(msg.act)
		return m, listen(m.events)
	case pageShown:
		if msg.page.Kind.HasPage() {
			m.showPage(msg.page, "/preview opens it in your browser · it follows every change")
		} else {
			m.appendLine(msg.page.Path + " is ready · /preview opens it in its own program")
		}
		return m, listen(m.events)
	case folderShared:
		m.appendLine("[harness] warning: " + msg.text)
		return m, listen(m.events)
	case commandWaits:
		m.appendLine("[harness] " + msg.text)
		return m, listen(m.events)
	case checkStarted:
		m.appendLine(msg.line())
		return m, listen(m.events)
	case worktreeSetup:
		m.appendLine(msg.line())
		return m, listen(m.events)
	case askUserMsg:
		m.asking = &msg
		m.state = director.StateBlocked
		m.appendLine("[question] " + formatQuestion(msg.question, msg.choices))
		return m, tea.Batch(m.input.Focus(), listen(m.events))
	case requestApproved:
		if m.asking != nil && m.asking.id == msg.id {
			m.appendLine("[harness] approved, because auto mode is on")
			m.requestDone()
		}
		return m, listen(m.events)
	case autoPaused:
		m.appendLine("[harness] " + msg.text)
		return m, listen(m.events)
	case goalDone:
		m.asking = nil
		m.lastOutcome = msg.out
		if msg.out.State != "" {
			m.state = msg.out.State
		}
		if msg.out.State == director.StateDone || msg.out.State == director.StateFailed || msg.out.State == director.StatePaused || msg.out.State == director.StateCancelled {
			line := fmt.Sprintf("[%s] %s", msg.out.State, msg.out.Reason)
			if caveat := msg.out.Caveat(); caveat != "" {
				line += ": " + caveat
			}
			m.appendLine(line)
		}
		if msg.err != "" {
			m.appendLine("[error] " + shortText(msg.err))
		}
		m.events = nil
		cmd := m.input.Focus()
		return m, cmd
	}
	return m, nil
}

func (m Model) updateKeyPrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == "ctrl+c" || msg.String() == "esc" {
		m.awaitingKey, m.wanted = "", app.ModelOption{}
		m.keyInput.SetValue("")
		m.appendLine("provider setup cancelled")
		cmd := m.input.Focus()
		return m, cmd
	}
	if msg.String() == "enter" {
		secret := strings.TrimSpace(m.keyInput.Value())
		choice, ok := app.FindProvider(m.awaitingKey)
		m.keyInput.SetValue("")
		m.awaitingKey = ""
		if !ok {
			m.appendLine("[error] unknown provider")
			cmd := m.input.Focus()
			return m, cmd
		}
		if secret == "" && choice.CanSignIn() {
			cmd := m.beginSignIn(choice)
			return m, cmd
		}
		cmd := m.beginConnect(choice, secret)
		return m, tea.Batch(m.input.Focus(), cmd)
	}
	var cmd tea.Cmd
	m.keyInput, cmd = m.keyInput.Update(msg)
	return m, cmd
}

func (m *Model) applyModal() tea.Cmd {
	if m.modal == nil {
		return nil
	}
	decision := m.modal.Decision
	m.notice = decision
	m.modal = nil
	switch decision {
	case closeChat:
		m.session.Cancel()
		return tea.Quit
	case "trust":
		if err := m.session.Trust(); err != nil {
			m.appendLine("[error] trusted for this session only; could not save trust: " + err.Error())
		} else {
			m.appendLine("[harness] trusted " + shortPath(m.opt.Workspace))
		}
	case "trust_once":
		m.session.TrustOnce()
		m.appendLine("[harness] trusted " + shortPath(m.opt.Workspace) + " for this session")
	case "dont_trust":
		m.pending = nil
		m.appendLine("Workspace not trusted · goals need trust · /trust to change")
		return nil
	default:
		return nil
	}
	if m.pending == nil {
		return nil
	}
	start := m.pending
	m.pending = nil
	return start(m)
}

// whenTrusted starts a goal, or asks first whether the user trusts the workspace.
func (m *Model) whenTrusted(start func(*Model) tea.Cmd) tea.Cmd {
	if m.session.Trusted() {
		return start(m)
	}
	m.pending = start
	m.askTrust()
	return nil
}

// needsProvider reports whether no goal can start for want of a provider, and says so.
func (m *Model) needsProvider() bool {
	switch {
	case m.conn().Provider != nil:
		return false
	case m.connecting != "":
		m.appendLine("Still connecting to " + m.connecting + " · try again in a moment")
	default:
		m.appendLine("No provider connected · run /providers")
	}
	return true
}

// designCommand starts the goal that writes or updates the design file.
func (m *Model) designCommand(arg string) tea.Cmd {
	switch {
	case strings.TrimSpace(arg) != "":
		m.appendLine("usage: /design")
		return nil
	case m.session.Running():
		m.appendLine("a goal is running · /abort it before /design")
		return nil
	case m.needsProvider():
		return nil
	}
	return m.whenTrusted(func(m *Model) tea.Cmd {
		m.appendLine("> " + m.session.DesignGoal())
		return m.start(m.session.WriteDesign)
	})
}

func (m Model) submit(line string) (tea.Model, tea.Cmd) {
	m.viewport.GotoBottom()
	if slash, ok := ParseSlash(line); ok {
		switch slash.Name {
		case "help":
			m.appendLine(HelpText())
		case "clear":
			m.transcript, m.attached = nil, nil
			m.showWorktree()
			m.session.CancelEscalation()
			m.usage.ForgetContext()
			if err := m.session.Clear(); err != nil && !errors.Is(err, app.ErrBusy) {
				m.appendLine("[error] cleared, but muxon resume will bring the chat back: " + shortError(err))
			}
			m.syncViewport()
		case "providers":
			cmd := m.providersCommand(slash.Rest)
			return m, cmd
		case "model":
			cmd := m.modelCommand(slash.Rest)
			return m, cmd
		case "abort":
			if !m.session.Running() && (m.stopAdding() || m.stopDictating()) {
				break
			}
			m.appendLine("cancelled")
			m.lastOutcome = director.Outcome{State: director.StateCancelled, Reason: "user_cancel", ExitCode: 130}
			m.state = director.StateCancelled
			m.session.Cancel()
		case "exit":
			return m, m.quit()
		case "undo":
			m.undo()
		case "escalate":
			m.escalateCommand(slash.Rest)
		case "continue":
			if !m.session.CanContinue() {
				m.appendLine("nothing to continue")
				break
			}
			if m.needsProvider() {
				break
			}
			m.appendLine("> " + app.ContinueText)
			return m, m.start(m.session.Continue)
		case "cost":
			m.appendLine(m.statusText())
		case "context":
			m.appendLine(contextText(m.usage))
		case "session":
			return m, copyText(m.opt.SessionID)
		case "trust":
			m.askTrust()
		case "auto":
			m.autoCommand(slash.Rest)
		case "processes":
			return m, m.processesCommand(slash.Rest)
		case "design":
			cmd := m.designCommand(slash.Rest)
			return m, cmd
		case "preview":
			cmd := m.previewCommand(slash.Rest)
			return m, cmd
		case "docs":
			return m, m.docsCommand(slash.Rest)
		case "picture":
			return m, m.pictureCommand(slash.Rest)
		case "paste":
			return m, m.pasteCommand(slash.Rest)
		case "dictate":
			return m, m.dictateCommand(strings.TrimSpace(slash.Rest))
		}
		return m, nil
	}
	if line == "" {
		return m, nil
	}
	if m.asking != nil {
		m.answerQuestion(line)
		return m, nil
	}
	if m.pasting > 0 {
		m.input.SetValue(line)
		m.appendLine("[error] not sent: muxon still reads the clipboard · press enter again in a moment")
		return m, nil
	}
	if m.dictationPhase() == writingDown {
		m.input.SetValue(line)
		m.appendLine("[error] not sent: muxon still writes down what you said · press enter again in a moment")
		return m, nil
	}
	m.appendLine("> " + line)
	if m.needsProvider() {
		return m, nil
	}
	cmd := m.whenTrusted(func(m *Model) tea.Cmd {
		return m.start(func() error { return m.sendAttached(line) })
	})
	return m, cmd
}

// start shows the events of the goal that send starts.
func (m *Model) start(send func() error) tea.Cmd {
	m.state = director.StateActing
	m.input.Blur()
	events := make(chan tea.Msg, 32)
	unused := make(chan struct{})
	var stop func()
	_, stop = m.session.Subscribe(func(ev app.Event) {
		if msg := eventMsg(ev); msg != nil {
			select {
			case events <- msg:
			case <-unused:
			}
		}
		if _, done := ev.(app.GoalFinished); done {
			close(events)
			stop()
		}
	})
	err := send()
	if err != nil {
		stop()
		close(unused)
		m.state = director.StateCancelled
		hint := ""
		if errors.Is(err, app.ErrBusy) {
			hint = " · try again in a moment"
		}
		m.appendLine("[error] not sent: " + shortError(err) + hint)
		return m.input.Focus()
	}
	m.events = events
	return listen(events)
}

// eventMsg turns a session event into the message that shows it. It returns nil for
// events that change nothing on screen.
func eventMsg(ev app.Event) tea.Msg {
	switch ev := ev.(type) {
	case app.GoalPictures:
		return picturesTaken{ev}
	case app.EngineEvent:
		return liveEvent{ev: ev.Event}
	case app.AssistantText:
		return assistantLine{text: ev.Text}
	case app.AssistantDelta:
		return replyPiece{delta: ev.Delta}
	case app.ToolActivity:
		return toolMsg{act: ev.ToolActivity}
	case app.QuestionAsked:
		return askUserMsg{id: ev.ID, question: ev.Text, choices: ev.Choices}
	case app.CommandAsked:
		return askApproval(ev.Describe())
	case app.SiteAsked:
		return askApproval(ev.Describe())
	case app.RequestClosed:
		if ev.Answer == "" {
			return nil
		}
		return requestApproved{id: ev.ID}
	case app.AutoPaused:
		return autoPaused{text: ev.Describe()}
	case app.PreviewOpened:
		return pageShown{page: ev}
	case app.FolderShared:
		return folderShared{text: ev.Describe() + ": muxon --worktree"}
	case app.WorktreeSetup:
		return worktreeSetup{ev}
	case app.CommandWaits:
		return commandWaits{text: ev.Describe()}
	case app.CheckStarted:
		return checkStarted{command: ev.Command}
	case app.GoalFinished:
		return goalDone{out: ev.Outcome, err: ev.Error}
	default:
		return nil
	}
}

func listen(ch <-chan tea.Msg) tea.Cmd {
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (m *Model) applyEvent(ev observability.Event) {
	switch ev.Type {
	case "state.transition":
		if ev.To != "" {
			m.state = ev.To
		}
	case "goal.start":
		if ev.TaskType != "" {
			m.taskType = ev.TaskType
		}
	case "tool.call":
		m.rounds++
	case "verify.run":
		m.verifies++
	case "model.call":
		m.usage.Add(ev)
	}
	if line, ok := FormatEvent(ev); ok {
		m.appendLine(line)
	}
}

func (m Model) inputBusy() bool {
	switch m.state {
	case director.StateActing, director.StateTooling, director.StateVerifying:
		return true
	default:
		return false
	}
}

// Interrupt cancels the in-flight goal. A second call within 2s aborts.
func (m *Model) Interrupt(now time.Time) {
	if !m.lastInterrupt.IsZero() && now.Sub(m.lastInterrupt) < 2*time.Second {
		m.lastOutcome = director.Outcome{State: director.StateCancelled, Reason: "user_cancel", ExitCode: 130}
		m.state = director.StateCancelled
		m.appendLine("cancelled")
	}
	m.lastInterrupt = now
	m.session.Cancel()
}

func (m *Model) appendLine(line string) {
	m.transcript = append(m.transcript, entry{line: line})
	m.syncViewport()
}

func (m *Model) applyTool(act director.ToolActivity) {
	call, ok := app.DescribeTool(act)
	if !ok {
		return
	}
	if act.Done {
		for i := len(m.transcript) - 1; i >= 0; i-- {
			if tc := m.transcript[i].tool; tc != nil && tc.ID == act.ID && !tc.Done {
				m.transcript[i].tool = &call
				m.syncViewport()
				return
			}
		}
	}
	m.transcript = append(m.transcript, entry{tool: &call})
	m.syncViewport()
}

func (m Model) transcriptText() string {
	lines := make([]string, len(m.transcript))
	for i, e := range m.transcript {
		lines[i] = e.line
		if e.tool != nil {
			lines[i] = e.tool.Title
		}
	}
	return strings.Join(lines, "\n")
}

const (
	sideMargin  = 2
	inputLines  = 3
	chromeLines = inputLines + 2 + 1 + 1 + 1
)

// syncViewport re-renders the transcript. It follows new output only when the
// view is already at the bottom, so reading earlier output is not interrupted.
func (m *Model) syncViewport() {
	m.renderViewport(m.viewport.AtBottom())
}

func (m *Model) renderViewport(follow bool) {
	entries := m.transcript
	if m.reply.Text != "" {
		entries = append(slices.Clip(entries), entry{line: "[assistant] " + m.reply.Text})
	}
	m.viewport.SetContent(renderTranscript(entries, m.viewport.Width, m.expandTools))
	if follow {
		m.viewport.GotoBottom()
		return
	}
	m.viewport.SetYOffset(m.viewport.YOffset)
}

func (m Model) overlayOpen() bool {
	return m.pickerOpen || m.modelPicker || m.choosing != nil || (m.modal != nil && !m.modal.Done)
}

func (m Model) contentWidth() int {
	return max(m.width-2*sideMargin, 20)
}

func (m *Model) layout() {
	width := m.contentWidth()
	height := max(m.height, 12)
	follow := m.viewport.AtBottom()
	m.viewport.Width = width
	m.viewport.Height = max(height-chromeLines-m.suggestionRows(), 3)
	m.input.SetWidth(width - 4)
	m.input.SetHeight(inputLines)
	m.keyInput.Width = width - 6
	m.sourceInput.Width = width - 6
	m.modelSearch.Width = m.modelPickerWidth() - lipgloss.Width(m.modelSearch.Prompt) - 1
	m.renderViewport(follow)
}

func (m Model) statusText() string {
	task := m.taskType
	if task == "" {
		task = "—"
	}
	return fmt.Sprintf("goal %s · state %s · rounds %d · verify %d · %s · %s",
		task, m.state, m.rounds, m.verifies, m.usage.Cost(), m.usage.Tokens())
}

func shortError(err error) string { return shortText(err.Error()) }

func shortText(text string) string {
	return truncateRight(strings.Join(strings.Fields(text), " "), 240)
}

// View implements tea.Model.
func (m Model) View() string {
	width := m.contentWidth()
	body := m.viewport.View()
	switch {
	case m.choosing != nil:
		body = lipgloss.Place(width, m.viewport.Height, lipgloss.Center, lipgloss.Center, m.choosingView())
	case m.pickerOpen:
		body = lipgloss.Place(width, m.viewport.Height, lipgloss.Center, lipgloss.Center, m.pickerView())
	case m.modelPicker:
		body = lipgloss.Place(width, m.viewport.Height, lipgloss.Center, lipgloss.Center, m.modelPickerView())
	case m.modal != nil && !m.modal.Done:
		body = lipgloss.Place(width, m.viewport.Height, lipgloss.Center, lipgloss.Center, m.modal.View())
	case len(m.transcript) == 0:
		body = lipgloss.Place(width, m.viewport.Height, lipgloss.Center, lipgloss.Center, m.welcomeView())
	}
	pad := lipgloss.NewStyle().PaddingLeft(sideMargin)
	parts := []string{
		"",
		pad.Render(body),
		pad.Render(m.activityView()),
	}
	if menu := m.suggestionView(width); menu != "" {
		parts = append(parts, pad.Render(menu))
	}
	parts = append(parts, pad.Render(m.inputView(width)), pad.Render(m.footerView(width)))
	return strings.Join(parts, "\n")
}

func (m Model) welcomeView() string {
	parts := []string{
		accentStyle.Bold(true).Render(logo),
		mutedStyle.Render(displayVersion(m.opt.Version)),
		"",
		commandList(textStyle.Bold(true), mutedStyle, len(commandDocs)),
	}
	switch {
	case m.connecting != "":
		parts = append(parts, "", accentStyle.Render("Connecting to "+m.connecting+"…"))
	case m.conn().Provider == nil:
		parts = append(parts, "", warnStyle.Render("No provider connected · run /providers"))
	}
	view := lipgloss.JoinVertical(lipgloss.Center, parts...)
	if lipgloss.Height(view) > m.viewport.Height {
		parts = slices.DeleteFunc(parts, func(part string) bool { return part == "" })
		view = lipgloss.JoinVertical(lipgloss.Center, parts...)
	}
	const logoPart, versionPart = 0, 1
	for _, part := range []int{versionPart, logoPart} {
		if lipgloss.Height(view) <= m.viewport.Height {
			break
		}
		parts = slices.Delete(parts, part, part+1)
		view = lipgloss.JoinVertical(lipgloss.Center, parts...)
	}
	if over := lipgloss.Height(view) - m.viewport.Height; over > 0 {
		parts[0] = commandList(textStyle.Bold(true), mutedStyle, len(commandDocs)-over)
		view = lipgloss.JoinVertical(lipgloss.Center, parts...)
	}
	return view
}

func (m Model) activityView() string {
	if m.modelPicker {
		return mutedStyle.Render(m.modelPickerHint())
	}
	if m.signIn != nil {
		return accentStyle.Render("● ") + textStyle.Render(m.signIn.note)
	}
	if m.connecting != "" {
		return accentStyle.Render("● ") + textStyle.Render("connecting to "+m.connecting+"…")
	}
	if m.addingTo != nil {
		return mutedStyle.Render(truncateRight(app.SourceHint, m.contentWidth()))
	}
	if m.asking != nil {
		return accentStyle.Render("? ") + textStyle.Render("waiting for your answer") + mutedStyle.Render("   enter reply · ctrl+c cancel goal")
	}
	if m.inputBusy() {
		return accentStyle.Render("● ") + textStyle.Render(cmp.Or(app.DescribeReply(m.reply), m.state)+"…") + mutedStyle.Render("   ctrl+c interrupt · "+m.scrollHint())
	}
	if view := m.dictationView(); view != "" {
		return view
	}
	if m.adding != nil {
		const stop = "   /abort stop"
		return accentStyle.Render("● ") + textStyle.Render(truncateRight(m.adding.note, m.contentWidth()-len(stop)-2)) + mutedStyle.Render(stop)
	}
	if m.modelsLoading && wantsModelList(m.input.Value()) {
		return mutedStyle.Render("loading models…")
	}
	if m.noModelSuggestions() {
		return warnStyle.Render("no matching models")
	}
	if m.suggestionRows() > 0 {
		return mutedStyle.Render("↑↓ select · tab complete · enter run · esc close")
	}
	if hint := m.pasteHint(); hint != "" {
		return accentStyle.Render("● ") + textStyle.Render(hint)
	}
	if !m.viewport.AtBottom() {
		return mutedStyle.Render(m.scrollHint())
	}
	return mutedStyle.Render("enter send · alt+enter newline · shift+tab auto · ctrl+o tools · /help")
}

func (m Model) scrollHint() string {
	if m.viewport.AtBottom() {
		return "pgup scroll"
	}
	return "scrolled up · pgdn for latest"
}

func (m Model) inputView(width int) string {
	border := colorAccent
	if m.inputBusy() {
		border = colorBorder
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(border).
		Padding(0, 1).
		Width(width - 2)
	if m.signIn != nil {
		return box.Render(m.signInView())
	}
	if m.addingTo != nil {
		return box.Render(m.sourceView())
	}
	if m.awaitingKey != "" {
		title, keys := "API key · "+m.awaitingKey, "   enter save · esc cancel"
		if c, ok := app.FindProvider(m.awaitingKey); ok {
			title = "API key · " + c.Title
			if c.CanSignIn() && m.keyInput.Value() == "" {
				title, keys = c.SignInLabel(), "   enter opens your browser · or paste an API key · esc cancel"
			}
		}
		label := accentStyle.Render(title) + mutedStyle.Render(keys)
		return box.Render(label + "\n" + m.keyInput.View())
	}
	return box.Render(m.input.View())
}

func (m Model) footerView(width int) string {
	brand := accentStyle.Bold(true).Render("muxon") + " " + mutedStyle.Render(displayVersion(m.opt.Version)) + "  "
	if m.session.Incognito() {
		brand += warnStyle.Bold(true).Render(app.Incognito) + "  "
	}
	model := m.conn().Model
	if model == "" {
		model = "no model"
	}
	if next := m.session.Escalating(); next != "" {
		model = "next goal: " + next
	}
	right := textStyle.Render(model)
	if m.conn().Provider != nil && m.conn().ProviderID != "" {
		right += mutedStyle.Render(" · " + m.conn().ProviderID)
	}
	right += mutedStyle.Render(" · ")
	if m.session.AutoPaused() {
		right += warnStyle.Render("auto paused")
	} else if m.session.Auto() {
		right += warnStyle.Render("auto")
	} else {
		right += mutedStyle.Render(m.session.Permission())
	}
	if n := len(m.session.LiveProcesses()); n > 0 {
		right += mutedStyle.Render(" · ") + accentStyle.Render(fmt.Sprintf("%d running", n))
	}
	right += mutedStyle.Render(" · " + m.usage.Cost())
	if !m.session.Trusted() {
		right += mutedStyle.Render(" · ") + warnStyle.Render("untrusted")
	}
	room := width - lipgloss.Width(brand) - lipgloss.Width(right) - 2
	if room < 8 {
		return brand + textStyle.Render(model)
	}
	left := brand + mutedStyle.Render(truncateLeft(m.place(), room))
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	return left + strings.Repeat(" ", max(gap, 2)) + right
}

// quit ends the program, or asks first when that deletes files that the user may want.
func (m *Model) quit() tea.Cmd {
	if lost := m.session.Closing(context.Background()); lost != "" {
		m.modal = NewCloseModal(lost)
		return nil
	}
	m.session.Cancel()
	return tea.Quit
}

// place says which project the session works on, and on which branch if it has a worktree.
func (m Model) place() string {
	if m.session.Incognito() {
		return "nothing is kept"
	}
	if m.session.NoProject() {
		return app.NoProject
	}
	text := shortPath(m.session.Project())
	if w := m.session.Worktree(); w != nil {
		text += " · " + w.Branch
	}
	return text
}

// Run starts the interactive program. It returns when the user quits or ctx is done, and
// the session is closed then.
func Run(ctx context.Context, opt Options) error {
	return run(ctx, NewModel(opt), tea.WithAltScreen(), tea.WithMouseCellMotion())
}

func run(ctx context.Context, m Model, program ...tea.ProgramOption) error {
	p := tea.NewProgram(m, append(program, tea.WithoutSignalHandler())...)
	defer context.AfterFunc(ctx, p.Quit)()
	final, err := p.Run()
	m.shutdown()
	if m, ok := final.(Model); ok {
		if text := m.exitText(); text != "" {
			fmt.Println(text)
		}
	}
	return err
}
