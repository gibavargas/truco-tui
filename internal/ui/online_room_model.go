package ui

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"truco-tui/internal/netroom"
	"truco-tui/internal/truco"
)

type roomUpdateMsg struct {
	update netroom.Update
	ok     bool
}

type roomErrMsg struct {
	err error
}

type roomTickMsg struct{}

type onlineRoomModel struct {
	cli    *netroom.Client
	isHost bool
	done   chan struct{}
	once   *sync.Once

	state   netroom.Update
	inMatch bool
	err     error
	status  string
	width   int
	height  int
	UIModel
}

func newOnlineRoomModel(cli *netroom.Client, isHost bool, initial netroom.Update) onlineRoomModel {
	seat := initial.AssignedSeat
	if seat < 0 {
		seat = 0
	}
	base := UIModel{
		activeTab:      "mesa",
		chatLog:        []string{},
		localPlayerIdx: seat,
		hostSeat:       initial.HostSeat,
		isOnline:       true,
		isHost:         isHost,
	}
	if initial.Match != nil {
		base.snapshot = *initial.Match
		base.visualState = newVisualState(*initial.Match)
	}
	return onlineRoomModel{
		cli:     cli,
		isHost:  isHost,
		done:    make(chan struct{}),
		once:    &sync.Once{},
		state:   initial,
		inMatch: initial.Match != nil,
		UIModel: base,
	}
}

func (m *onlineRoomModel) stop() {
	if m.once != nil && m.done != nil {
		m.once.Do(func() {
			close(m.done)
		})
	}
}

func (m onlineRoomModel) Init() tea.Cmd {
	return tea.Batch(waitRoomUpdateCmd(m.cli, m.done), roomTickCmd())
}

func roomTickCmd() tea.Cmd {
	return tea.Tick(500*time.Millisecond, func(time.Time) tea.Msg {
		return roomTickMsg{}
	})
}

func waitRoomUpdateCmd(cli *netroom.Client, done <-chan struct{}) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-done:
			return roomUpdateMsg{ok: false}
		case u, ok := <-cli.Updates():
			return roomUpdateMsg{update: u, ok: ok}
		}
	}
}

func (m onlineRoomModel) runRoomCmd(fn func(ctx context.Context) error) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := fn(ctx); err != nil {
			return roomErrMsg{err: err}
		}
		return nil
	}
}

func (m *onlineRoomModel) applyUpdate(u netroom.Update) {
	if u.Closed {
		m.err = u.Err
		return
	}
	m.state = u
	if u.AssignedSeat >= 0 {
		m.localPlayerIdx = u.AssignedSeat
	}
	if u.HostSeat >= 0 {
		m.hostSeat = u.HostSeat
	}
	for _, ev := range u.Events {
		if ev.Kind == "chat" {
			author, _ := ev.Payload["author"].(string)
			text, _ := ev.Payload["text"].(string)
			if text != "" {
				line := text
				if author != "" {
					line = author + ": " + text
				}
				m.chatLog = append(m.chatLog, line)
			}
		}
	}
	if u.Match != nil {
		prev := m.snapshot
		first := !m.inMatch
		m.inMatch = true
		m.status = ""
		m.snapshot = *u.Match
		if u.Match.CurrentPlayerIdx >= 0 {
			m.localPlayerIdx = u.Match.CurrentPlayerIdx
		}
		if first || prev.CurrentHand.Round != u.Match.CurrentHand.Round || prev.LastTrickSeq != u.Match.LastTrickSeq {
			m.visualState = newVisualState(*u.Match)
		}
	}
}

func (m onlineRoomModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.UIModel.width = msg.Width
		m.UIModel.height = msg.Height
		return m, nil

	case roomTickMsg:
		return m, roomTickCmd()

	case roomErrMsg:
		if msg.err != nil {
			m.status = ""
			m.err = msg.err
			m.UIModel.err = msg.err
		}
		return m, nil

	case roomUpdateMsg:
		if !msg.ok {
			return m, nil
		}
		m.applyUpdate(msg.update)
		if msg.update.Closed {
			m.stop()
			return m, tea.Quit
		}
		return m, waitRoomUpdateCmd(m.cli, m.done)

	case tea.KeyMsg:
		key := strings.ToLower(msg.String())
		if key == "ctrl+c" {
			m.stop()
			return m, tea.Quit
		}
		if !m.inMatch {
			switch key {
			case "q", "esc":
				m.stop()
				return m, tea.Quit
			case "enter":
				if m.isHost {
					m.err = nil
					m.status = tr("room_starting")
					return m, m.runRoomCmd(func(ctx context.Context) error {
						_, err := m.cli.StartMatch(ctx, false, "")
						return err
					})
				}
			case "f":
				if m.isHost {
					m.err = nil
					m.status = tr("room_starting")
					return m, m.runRoomCmd(func(ctx context.Context) error {
						_, err := m.cli.StartMatch(ctx, true, "")
						return err
					})
				}
			}
			return m, nil
		}

		// In-match controls (same shortcuts as local/P2P TUI).
		switch key {
		case "q", "esc":
			m.stop()
			return m, tea.Quit
		case "1", "2", "3":
			idx := int(key[0] - '1')
			return m, m.runRoomCmd(func(ctx context.Context) error {
				_, err := m.cli.Play(ctx, idx, false)
				return err
			})
		case "t":
			return m, m.runRoomCmd(func(ctx context.Context) error {
				_, err := m.cli.Truco(ctx)
				return err
			})
		case "a":
			return m, m.runRoomCmd(func(ctx context.Context) error {
				_, err := m.cli.Accept(ctx)
				return err
			})
		case "r", "c":
			return m, m.runRoomCmd(func(ctx context.Context) error {
				_, err := m.cli.Refuse(ctx)
				return err
			})
		case "n":
			if m.snapshot.MatchFinished {
				return m, m.runRoomCmd(func(ctx context.Context) error {
					_, err := m.cli.RequestRematch(ctx)
					return err
				})
			}
			return m, m.runRoomCmd(func(ctx context.Context) error {
				_, err := m.cli.NewHand(ctx)
				return err
			})
		}
	}
	return m, nil
}

func (m onlineRoomModel) View() string {
	if m.inMatch && len(m.snapshot.Players) > 0 {
		return m.UIModel.View()
	}

	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("220"))
	codeStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("46"))
	dimStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	errStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("196"))

	var b strings.Builder
	b.WriteString(titleStyle.Render(tr("room_lobby_title")))
	b.WriteString("\n\n")

	if m.state.RoomCode != "" {
		fmt.Fprintf(&b, "%s %s\n", tr("room_code_label"), codeStyle.Render(m.state.RoomCode))
	}
	if m.state.ShareURL != "" {
		fmt.Fprintf(&b, "%s %s\n", tr("room_link_label"), m.state.ShareURL)
	}
	variantName := truco.Variant(m.state.Variant).Normalize()
	fmt.Fprintf(&b, "%s %s · %dP\n\n", tr("panel_variant_label"), string(variantName), max(2, m.state.NumPlayers))

	b.WriteString(titleStyle.Render(tr("room_slots_label")))
	b.WriteString("\n")
	slots := m.state.Slots
	if len(slots) == 0 && m.state.NumPlayers > 0 {
		slots = make([]string, m.state.NumPlayers)
	}
	for i, name := range slots {
		label := strings.TrimSpace(name)
		if label == "" {
			label = dimStyle.Render("—")
		}
		mark := ""
		if i == m.state.AssignedSeat {
			mark = " (" + tr("ui_role_you") + ")"
		}
		fmt.Fprintf(&b, "  [%d] %s%s\n", i+1, label, mark)
	}
	b.WriteString("\n")

	if m.status != "" {
		b.WriteString(dimStyle.Render(m.status))
		b.WriteString("\n")
	}
	if m.err != nil {
		b.WriteString(errStyle.Render(tr("error_prefix") + m.err.Error()))
		b.WriteString("\n")
	}

	if m.isHost {
		b.WriteString(dimStyle.Render(tr("room_host_controls")))
	} else {
		b.WriteString(dimStyle.Render(tr("room_guest_controls")))
	}
	b.WriteString("\n")
	return b.String()
}
