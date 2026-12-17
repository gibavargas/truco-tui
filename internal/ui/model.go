package ui

import (
	"errors"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"truco-tui/internal/chatguard"
	"truco-tui/internal/truco"
)

const (
	cpuTurnDelay         = 1500 * time.Millisecond
	errorDisplayDuration = 2 * time.Second
	uiTickInterval       = 140 * time.Millisecond
)

// UIModel is the main Bubble Tea model state
type UIModel struct {
	game     *truco.Game
	snapshot truco.Snapshot

	width  int
	height int

	// State management
	activeTab  string
	chatInput  string
	chatCursor int
	chatLog    []string
	errorLog   []string
	chatGuard  *chatguard.Limiter

	err error

	// Game State
	localPlayerIdx int
	isOnline       bool
	isHost         bool
	faceDownMode   bool

	visualState
}

type syncMsg struct {
	snapshot truco.Snapshot
	err      error
}

type clearTrickOverlayMsg struct {
	id int
}

type playAnimTickMsg struct {
	id int
}

type clearErrorMsg struct {
	id int
}

type uiTickMsg struct{}

func InitialModel(g *truco.Game) UIModel {
	snap := g.Snapshot(0)
	chatLog := []string{tr("chat_welcome")}
	if author, question, ok := truco.GenerateCPUQuestion(g, 0, localeCode()); ok {
		chatLog = appendChatLine(chatLog, author, question)
	}
	return UIModel{
		game:           g,
		snapshot:       snap,
		activeTab:      "mesa",
		chatLog:        chatLog,
		chatGuard:      chatguard.NewDefaultLimiter(),
		localPlayerIdx: 0,
		isOnline:       false,
		isHost:         false,
		visualState:    newVisualState(snap),
	}
}

func (m UIModel) Init() tea.Cmd {
	return tea.Batch(
		maybeScheduleCPUCmd(m.game, m.snapshot, m.localPlayerIdx),
		uiTickCmd(),
	)
}

func snapshotCmd(g *truco.Game, localPlayerIdx int) tea.Cmd {
	return func() tea.Msg {
		return syncMsg{snapshot: g.Snapshot(localPlayerIdx)}
	}
}

func cpuStepCmd(g *truco.Game, localPlayerIdx int) tea.Cmd {
	return tea.Tick(cpuTurnDelay, func(time.Time) tea.Msg {
		snap := g.Snapshot(localPlayerIdx)
		if snap.MatchFinished {
			return syncMsg{snapshot: snap}
		}
		isCPU, pid := g.IsCPUTurn()
		if !isCPU {
			return syncMsg{snapshot: snap}
		}
		act := truco.DecideCPUActionCpp(g, pid)
		if err := applyCPUActionToGame(g, pid, act); err != nil {
			return syncMsg{snapshot: g.Snapshot(localPlayerIdx), err: err}
		}
		return syncMsg{snapshot: g.Snapshot(localPlayerIdx)}
	})
}

func maybeScheduleCPUCmd(g *truco.Game, snap truco.Snapshot, localPlayerIdx int) tea.Cmd {
	if snap.MatchFinished {
		return nil
	}
	isCPU, _ := g.IsCPUTurn()
	if !isCPU {
		return nil
	}
	return cpuStepCmd(g, localPlayerIdx)
}

func clearTrickOverlayCmd(id int) tea.Cmd {
	return tea.Tick(1400*time.Millisecond, func(time.Time) tea.Msg {
		return clearTrickOverlayMsg{id: id}
	})
}

func playAnimTickCmd(id int) tea.Cmd {
	return tea.Tick(55*time.Millisecond, func(time.Time) tea.Msg {
		return playAnimTickMsg{id: id}
	})
}

func clearErrorCmd(id int) tea.Cmd {
	return tea.Tick(errorDisplayDuration, func(time.Time) tea.Msg {
		return clearErrorMsg{id: id}
	})
}

func uiTickCmd() tea.Cmd {
	return tea.Tick(uiTickInterval, func(time.Time) tea.Msg {
		return uiTickMsg{}
	})
}

func (m UIModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case syncMsg:
		prev := m.snapshot
		m.snapshot = msg.snapshot
		if !m.canFaceDownNow() {
			m.faceDownMode = false
		}
		m.visualState.applySnapshotVisualTransitions(prev, m.snapshot)
		if author, question, ok := truco.GenerateCPUQuestion(m.game, m.localPlayerIdx, localeCode()); ok {
			m.chatLog = appendChatLine(m.chatLog, author, question)
		}
		cmds := []tea.Cmd{
			m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
			m.visualState.updatePlayAnimation(m.snapshot),
			maybeScheduleCPUCmd(m.game, m.snapshot, m.localPlayerIdx),
		}
		if msg.err != nil {
			if errCmd := m.setTransientError(msg.err); errCmd != nil {
				cmds = append(cmds, errCmd)
			}
		}
		return m, tea.Batch(cmds...)

	case clearTrickOverlayMsg:
		m.visualState.onClearTrickOverlay(msg.id)

	case playAnimTickMsg:
		if cmd := m.visualState.onPlayAnimTick(msg.id); cmd != nil {
			return m, cmd
		}

	case clearErrorMsg:
		m.visualState.onClearError(msg.id, &m.err)

	case uiTickMsg:
		m.visualState.onUITick()
		return m, uiTickCmd()

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "tab":
			if m.activeTab == "mesa" {
				m.activeTab = "chat"
			} else if m.activeTab == "chat" {
				m.activeTab = "log"
			} else {
				m.activeTab = "mesa"
			}
			if m.activeTab == "chat" {
				m.chatCursor = len([]rune(m.chatInput))
			}
			m.snapshot = m.game.Snapshot(m.localPlayerIdx)
			return m, maybeScheduleCPUCmd(m.game, m.snapshot, m.localPlayerIdx)
		}
		if submitted, handled := m.handleChatInputKey(msg); handled {
			if submitted != "" {
				if m.chatGuard == nil {
					m.chatGuard = chatguard.NewDefaultLimiter()
				}
				clean, err := m.chatGuard.CheckAndRecord("local", submitted)
				if err != nil {
					return m, m.setTransientError(err)
				}
				actor := safePlayerName(m.snapshot.Players, m.localPlayerIdx)
				m.chatLog = appendChatLine(m.chatLog, actor, clean)
				if author, reply, ok := truco.HandlePartnerChat(m.game, m.localPlayerIdx, clean, localeCode()); ok {
					m.chatLog = appendChatLine(m.chatLog, author, reply)
				}
			}
			return m, nil
		}
		switch strings.ToLower(msg.String()) {
		case "v":
			if !m.canFaceDownNow() {
				return m, m.setTransientError(errors.New("carta virada indisponível agora"))
			}
			m.faceDownMode = !m.faceDownMode
			return m, nil
		case "1", "2", "3":
			if m.trickOverlayMsg != "" {
				return m, nil
			}
			idx := int(msg.Runes[0] - '1')
			var err error
			if m.faceDownMode {
				err = m.game.PlayCardFaceDown(m.localPlayerIdx, idx)
				m.faceDownMode = false
			} else {
				err = m.game.PlayCard(m.localPlayerIdx, idx)
			}
			if err != nil {
				return m, tea.Batch(snapshotCmd(m.game, m.localPlayerIdx), m.setTransientError(err))
			}
			m.visualState.onCardAccepted(idx)
			return m, snapshotCmd(m.game, m.localPlayerIdx)
		case "t", "s":
			if msg.String() != "t" && msg.String() != "T" && !m.mustRespondNow() {
				return m, nil
			}
			if m.trickOverlayMsg != "" {
				return m, nil
			}
			if err := requestOrRaiseTruco(m.game, m.localPlayerIdx); err != nil {
				return m, tea.Batch(snapshotCmd(m.game, m.localPlayerIdx), m.setTransientError(err))
			}
			return m, snapshotCmd(m.game, m.localPlayerIdx)
		case "a":
			if m.trickOverlayMsg != "" {
				return m, nil
			}
			if err := respondPendingAction(m.game, m.localPlayerIdx, true); err != nil {
				return m, tea.Batch(snapshotCmd(m.game, m.localPlayerIdx), m.setTransientError(err))
			}
			return m, snapshotCmd(m.game, m.localPlayerIdx)
		case "r", "c":
			if msg.String() != "r" && msg.String() != "R" && !m.mustRespondNow() {
				return m, nil
			}
			if m.trickOverlayMsg != "" {
				return m, nil
			}
			if err := respondPendingAction(m.game, m.localPlayerIdx, false); err != nil {
				return m, tea.Batch(snapshotCmd(m.game, m.localPlayerIdx), m.setTransientError(err))
			}
			return m, snapshotCmd(m.game, m.localPlayerIdx)
		}
	}
	return m, cmd
}

func applyCPUActionToGame(g *truco.Game, pid int, a truco.CPUAction) error {
	switch a.Kind {
	case "ask_truco":
		return g.AskTruco(pid)
	case "raise":
		return g.RaiseTruco(pid)
	case "accept":
		return respondPendingAction(g, pid, true)
	case "refuse":
		return respondPendingAction(g, pid, false)
	case "play":
		return g.PlayCard(pid, a.CardIndex)
	case "play_facedown":
		return g.PlayCardFaceDown(pid, a.CardIndex)
	}
	return nil
}
