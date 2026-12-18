package ui

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"truco-tui/internal/netp2p"
)

const onlineLobbyTickInterval = 220 * time.Millisecond

type onlineLobbyTickMsg struct{}

type onlineLobbyHostEventMsg struct {
	text string
	ok   bool
}

type onlineLobbyClientEventMsg struct {
	text string
	ok   bool
}

type lobbyMode int

const (
	lobbyModeHost lobbyMode = iota
	lobbyModeClient
)

type onlineLobbyModel struct {
	mode lobbyMode

	host *netp2p.HostSession
	cli  *netp2p.ClientSession
	key  string

	startMatch bool
	back       bool
	done       chan struct{}
	closeOnce  *sync.Once

	input      string
	cursor     int
	events     []string
	lastInvite string
	err        error
	frame      int
	width      int
	height     int
}

func newOnlineLobbyHostModel(host *netp2p.HostSession, key string) onlineLobbyModel {
	return onlineLobbyModel{
		mode:      lobbyModeHost,
		host:      host,
		key:       key,
		done:      make(chan struct{}),
		closeOnce: &sync.Once{},
		events:    []string{},
	}
}

func newOnlineLobbyClientModel(cli *netp2p.ClientSession) onlineLobbyModel {
	return onlineLobbyModel{
		mode:      lobbyModeClient,
		cli:       cli,
		done:      make(chan struct{}),
		closeOnce: &sync.Once{},
		events:    []string{},
	}
}

func (m *onlineLobbyModel) stopListeners() {
	if m.closeOnce != nil && m.done != nil {
		m.closeOnce.Do(func() {
			close(m.done)
		})
	}
}

func (m onlineLobbyModel) Init() tea.Cmd {
	cmds := []tea.Cmd{onlineLobbyTickCmd()}
	if m.mode == lobbyModeHost {
		cmds = append(cmds, waitHostLobbyEventCmd(m.host, m.done))
	} else {
		cmds = append(cmds, waitClientLobbyEventCmd(m.cli, m.done))
	}
	return tea.Batch(cmds...)
}

func onlineLobbyTickCmd() tea.Cmd {
	return tea.Tick(onlineLobbyTickInterval, func(time.Time) tea.Msg {
		return onlineLobbyTickMsg{}
	})
}

func waitHostLobbyEventCmd(host *netp2p.HostSession, done <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-done:
			return onlineLobbyHostEventMsg{ok: false}
		case <-host.Done():
			return onlineLobbyHostEventMsg{ok: false}
		case ev, ok := <-host.Events():
			return onlineLobbyHostEventMsg{text: ev, ok: ok}
		}
	}
}

func waitClientLobbyEventCmd(cli *netp2p.ClientSession, done <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-done:
			return onlineLobbyClientEventMsg{ok: false}
		case <-cli.Done():
			return onlineLobbyClientEventMsg{ok: false}
		case ev, ok := <-cli.Events():
			return onlineLobbyClientEventMsg{text: ev, ok: ok}
		}
	}
}

func (m onlineLobbyModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case onlineLobbyTickMsg:
		m.frame++
		if m.mode == lobbyModeClient && m.cli != nil && m.cli.GameStarted() {
			m.startMatch = true
			(&m).stopListeners()
			return m, tea.Quit
		}
		return m, onlineLobbyTickCmd()

	case onlineLobbyHostEventMsg:
		if !msg.ok {
			return m, nil
		}
		if strings.TrimSpace(msg.text) != "" {
			m.events = append(m.events, msg.text)
		}
		return m, waitHostLobbyEventCmd(m.host, m.done)

	case onlineLobbyClientEventMsg:
		if !msg.ok {
			return m, nil
		}
		if msg.text == netp2p.ClientEventHostLostFailover {
			m.err = errors.New(tr("online_host_lost_failover"))
			(&m).stopListeners()
			return m, nil
		}
		if msg.text == netp2p.ClientEventHostShutdown {
			m.err = errors.New(tr("online_host_shutdown"))
			(&m).stopListeners()
			return m, nil
		}
		if strings.HasPrefix(msg.text, "[replacement_invite] ") {
			rest := strings.TrimSpace(strings.TrimPrefix(msg.text, "[replacement_invite] "))
			if seatStr, keyStr, ok := strings.Cut(rest, " "); ok {
				if seatIdx, err := strconv.Atoi(strings.TrimSpace(seatStr)); err == nil {
					m.lastInvite = strings.TrimSpace(keyStr)
					m.events = append(m.events, fmt.Sprintf(tr("online_replacement_invite_format"), seatIdx+1, m.lastInvite))
				}
			}
		} else if strings.TrimSpace(msg.text) != "" {
			m.events = append(m.events, msg.text)
		}
		if m.cli != nil && m.cli.GameStarted() {
			m.startMatch = true
			(&m).stopListeners()
			return m, tea.Quit
		}
		return m, waitClientLobbyEventCmd(m.cli, m.done)

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			m.back = true
			(&m).stopListeners()
			return m, tea.Quit
		case "esc":
			if strings.TrimSpace(m.input) == "" {
				m.back = true
				(&m).stopListeners()
				return m, tea.Quit
			}
			m.input = ""
			m.cursor = 0
			return m, nil
		case "enter":
			line := strings.TrimSpace(m.input)
			m.input = ""
			m.cursor = 0
			return m, m.handleSubmit(line)
		case "left":
			if m.cursor > 0 {
				m.cursor--
			}
			return m, nil
		case "right":
			if m.cursor < len([]rune(m.input)) {
				m.cursor++
			}
			return m, nil
		case "home", "ctrl+a":
			m.cursor = 0
			return m, nil
		case "end", "ctrl+e":
			m.cursor = len([]rune(m.input))
			return m, nil
		case "backspace", "ctrl+h":
			rs := []rune(m.input)
			if m.cursor > 0 && len(rs) > 0 {
				rs = append(rs[:m.cursor-1], rs[m.cursor:]...)
				m.input = string(rs)
				m.cursor--
			}
			return m, nil
		case "delete", "ctrl+d":
			rs := []rune(m.input)
			if m.cursor >= 0 && m.cursor < len(rs) {
				rs = append(rs[:m.cursor], rs[m.cursor+1:]...)
				m.input = string(rs)
			}
			return m, nil
		}
		if len(msg.Runes) > 0 {
			rs := []rune(m.input)
			in := msg.Runes
			out := make([]rune, 0, len(rs)+len(in))
			out = append(out, rs[:m.cursor]...)
			out = append(out, in...)
			out = append(out, rs[m.cursor:]...)
			m.input = string(out)
			m.cursor += len(in)
		}
		return m, nil
	}
	return m, nil
}

func (m *onlineLobbyModel) handleSubmit(line string) tea.Cmd {
	lower := strings.ToLower(strings.TrimSpace(line))
	if lower == "" || lower == "refresh" {
		return nil
	}
	if lower == "back" {
		m.back = true
		m.stopListeners()
		return tea.Quit
	}
	m.err = nil
	switch m.mode {
	case lobbyModeHost:
		if lower == "start" {
			if err := m.host.StartGame(); err != nil {
				m.err = err
				return nil
			}
			m.startMatch = true
			m.stopListeners()
			return tea.Quit
		}
		if strings.HasPrefix(lower, "chat ") {
			if err := m.host.SendHostChat(strings.TrimSpace(line[len("chat "):])); err != nil {
				m.err = err
			}
			return nil
		}
		if strings.HasPrefix(lower, "vote ") {
			seat, err := strconv.Atoi(strings.TrimSpace(line[len("vote "):]))
			if err != nil || seat <= 0 {
				m.err = errors.New(tr("online_cmd_invalid_slot"))
				return nil
			}
			if verr := m.host.CastHostVote(0, seat-1); verr != nil {
				m.err = verr
			}
			return nil
		}
		if strings.HasPrefix(lower, "invite ") {
			seat, err := strconv.Atoi(strings.TrimSpace(line[len("invite "):]))
			if err != nil || seat <= 0 {
				m.err = errors.New(tr("online_cmd_invalid_slot"))
				return nil
			}
			key, errReq := m.host.RequestReplacementInvite(0, seat-1)
			if errReq != nil {
				m.err = errReq
			} else {
				m.lastInvite = key
				m.events = append(m.events, fmt.Sprintf(tr("online_replacement_invite_format"), seat, key))
			}
			return nil
		}
	case lobbyModeClient:
		if strings.HasPrefix(lower, "chat ") {
			if err := m.cli.SendChat(strings.TrimSpace(line[len("chat "):])); err != nil {
				m.err = err
			}
			return nil
		}
		if strings.HasPrefix(lower, "vote ") {
			seat, err := strconv.Atoi(strings.TrimSpace(line[len("vote "):]))
			if err != nil || seat <= 0 {
				m.err = errors.New(tr("online_cmd_invalid_slot"))
				return nil
			}
			if verr := m.cli.SendHostVote(seat - 1); verr != nil {
				m.err = verr
			}
			return nil
		}
		if strings.HasPrefix(lower, "invite ") {
			seat, err := strconv.Atoi(strings.TrimSpace(line[len("invite "):]))
			if err != nil || seat <= 0 {
				m.err = errors.New(tr("online_cmd_invalid_slot"))
				return nil
			}
			if verr := m.cli.RequestReplacementInvite(seat - 1); verr != nil {
				m.err = verr
			}
			return nil
		}
	}
	m.err = errors.New(tr("lobby_unknown_command"))
	return nil
}

func (m onlineLobbyModel) renderInputWithCursor() string {
	rs := []rune(m.input)
	cursor := m.cursor
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(rs) {
		cursor = len(rs)
	}
	caret := "│"
	if (m.frame/2)%2 == 1 {
		caret = " "
	}
	return fmt.Sprintf("%s%s%s", string(rs[:cursor]), caret, string(rs[cursor:]))
}

func (m onlineLobbyModel) View() string {
	ensureThemeStyles()
	titleKey := tr("join_lobby_title")
	cmdKey := tr("join_commands")
	prompt := tr("join_prompt")
	lines := []string{}
	if m.mode == lobbyModeHost {
		titleKey = tr("host_lobby_title")
		cmdKey = tr("host_commands")
		prompt = tr("host_prompt")
	}

	contentW := 72
	if m.width > 0 {
		contentW = maxInt(28, m.width-10)
	}
	lines = append(lines, headerStyle.AlignHorizontal(0.5).Render(tr("online_title")))
	lines = append(lines, lobbyHelpStyle.Render(tr("lobby_help")))
	lines = append(lines, "")
	lines = append(lines, titleKey)
	// Variante da mesa: host vê a que escolheu; convidado vê a anunciada
	// pelo host (join_ok/lobby), antes mesmo da partida começar.
	if m.mode == lobbyModeHost && m.host != nil {
		lines = append(lines, fmt.Sprintf(tr("variant_label_format"), variantDisplayName(m.host.Variant())))
	}
	if m.mode == lobbyModeClient && m.cli != nil {
		lines = append(lines, fmt.Sprintf(tr("variant_label_format"), variantDisplayName(m.cli.Variant())))
	}
	if m.mode == lobbyModeHost {
		lines = append(lines, tr("host_share_key"))
		lines = append(lines, lipgloss.NewStyle().Width(contentW).Render(m.key))
	}
	if m.lastInvite != "" {
		lines = append(lines, lipgloss.NewStyle().Width(contentW).Render(m.lastInvite))
	}
	lines = append(lines, tr("line_sep"))

	var slots []string
	if m.mode == lobbyModeHost && m.host != nil {
		slots = m.host.Slots()
		lines = append(lines, fmt.Sprintf(tr("lobby_full_format"), m.host.IsFull()))
	}
	if m.mode == lobbyModeClient && m.cli != nil {
		slots = m.cli.Slots()
		lines = append(lines, fmt.Sprintf(tr("join_slot_format"), m.cli.AssignedSeat()+1))
	}
	for i, s := range slots {
		if s == "" {
			s = tr("slot_empty")
		}
		lines = append(lines, fmt.Sprintf(tr("slot_format"), i+1, s))
	}
	lines = append(lines, "")
	lines = append(lines, cmdKey)
	for _, line := range tail(m.events, 6) {
		lines = append(lines, "  "+clip(line, contentW-2))
	}
	if m.err != nil {
		lines = append(lines, "")
		lines = append(lines, alertStyle.Foreground(lgRed).Render(tr("error_prefix")+m.err.Error()))
	}
	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf("%s %s", prompt, m.renderInputWithCursor()))

	body := lipgloss.JoinVertical(lipgloss.Left, lines...)
	return "\n" + lobbyFrameStyle.Render(body) + "\n"
}
