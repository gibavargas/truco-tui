package ui

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"truco-tui/internal/netp2p"
	"truco-tui/internal/truco"
)

type onlineMode int

const (
	onlineModeHost onlineMode = iota
	onlineModeClient
)

type onlineMatchModel struct {
	mode onlineMode

	host *netp2p.HostSession
	cli  *netp2p.ClientSession

	failoverRunning    bool
	nextCPUPaceAfter   time.Time

	UIModel
}

type hostActionMsg struct {
	action netp2p.ClientAction
	ok     bool
}

type hostEventMsg struct {
	text string
	ok   bool
}

type clientStateMsg struct {
	snapshot truco.Snapshot
	ok       bool
}

type clientEventMsg struct {
	text string
	ok   bool
}

type hostCPUStepMsg struct {
	snapshot truco.Snapshot
	changed  bool
	err      error
}

type clientFailoverMsg struct {
	promoted bool
	host     *netp2p.HostSession
	game     *truco.Game
	cli      *netp2p.ClientSession
	snapshot truco.Snapshot
	note     string
	err      error
}

func newOnlineHostModel(host *netp2p.HostSession, game *truco.Game) onlineMatchModel {
	s := game.Snapshot(0)
	base := UIModel{
		game:           game,
		snapshot:       s,
		activeTab:      "mesa",
		chatLog:        []string{tr("chat_online_started")},
		localPlayerIdx: 0,
		hostSeat:       host.CurrentHostSeat(),
		isOnline:       true,
		isHost:         true,
		visualState:    newVisualState(s),
	}
	if author, question, ok := truco.GenerateCPUQuestion(game, 0, localeCode()); ok {
		base.chatLog = appendChatLine(base.chatLog, author, question)
	}
	return onlineMatchModel{
		mode:             onlineModeHost,
		host:             host,
		nextCPUPaceAfter: time.Now().Add(850 * time.Millisecond),
		UIModel:          base,
	}
}

func newOnlineClientModel(cli *netp2p.ClientSession, initial truco.Snapshot) onlineMatchModel {
	seat := cli.AssignedSeat()
	if initial.CurrentPlayerIdx >= 0 {
		seat = initial.CurrentPlayerIdx
	}
	base := UIModel{
		snapshot:       initial,
		activeTab:      "mesa",
		chatLog:        []string{tr("chat_online_started")},
		localPlayerIdx: seat,
		hostSeat:       cli.CurrentHostSeat(),
		isOnline:       true,
		isHost:         false,
		visualState:    newVisualState(initial),
	}
	return onlineMatchModel{
		mode:    onlineModeClient,
		cli:     cli,
		UIModel: base,
	}
}

func (m onlineMatchModel) Init() tea.Cmd {
	cmds := []tea.Cmd{
		m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
		uiTickCmd(),
	}
	if m.mode == onlineModeHost {
		pushSnapshotsToClients(m.host, m.game)
		cmds = append(cmds, waitHostActionCmd(m.host), waitHostEventCmd(m.host), hostCPUStepCmd(m.game, m.host, m.localPlayerIdx, m.nextCPUPaceAfter))
	}
	if m.mode == onlineModeClient {
		cmds = append(cmds, waitClientStateCmd(m.cli), waitClientEventCmd(m.cli))
	}
	return tea.Batch(cmds...)
}

func (m onlineMatchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		return m.handleWindowSize(msg)

	case clearTrickOverlayMsg:
		return m.handleClearTrickOverlay(msg)

	case clearErrorMsg:
		return m.handleClearError(msg)

	case uiTickMsg:
		return m.handleUITick()

	case playAnimTickMsg:
		return m.handlePlayAnimTick(msg)

	case hostActionMsg:
		return m.handleHostAction(msg)

	case hostEventMsg:
		return m.handleHostEvent(msg)

	case hostCPUStepMsg:
		return m.handleHostCPUStep(msg)

	case clientStateMsg:
		return m.handleClientState(msg)

	case clientEventMsg:
		return m.handleClientEvent(msg)

	case clientFailoverMsg:
		return m.handleClientFailover(msg)

	case tea.KeyMsg:
		return m.handleOnlineKey(msg)
	}
	return m, nil
}

func (m onlineMatchModel) handleWindowSize(msg tea.WindowSizeMsg) (tea.Model, tea.Cmd) {
	m.width = msg.Width
	m.height = msg.Height
	return m, nil
}

func (m onlineMatchModel) handleClearTrickOverlay(msg clearTrickOverlayMsg) (tea.Model, tea.Cmd) {
	m.visualState.onClearTrickOverlay(msg.id)
	return m, nil
}

func (m onlineMatchModel) handleClearError(msg clearErrorMsg) (tea.Model, tea.Cmd) {
	m.visualState.onClearError(msg.id, &m.err)
	return m, nil
}

func (m onlineMatchModel) handleUITick() (tea.Model, tea.Cmd) {
	m.visualState.onUITick()
	if m.mode == onlineModeHost && m.syncProvisionalCPUs() {
		return m, tea.Batch(
			uiTickCmd(),
			m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
			m.visualState.updatePlayAnimation(m.snapshot),
		)
	}
	return m, uiTickCmd()
}

func (m onlineMatchModel) handlePlayAnimTick(msg playAnimTickMsg) (tea.Model, tea.Cmd) {
	if cmd := m.visualState.onPlayAnimTick(msg.id); cmd != nil {
		return m, cmd
	}
	return m, nil
}

func (m *onlineMatchModel) updateCPUPace(prev, next truco.Snapshot) {
	now := time.Now()
	switch {
	case next.LastTrickSeq > prev.LastTrickSeq:
		m.nextCPUPaceAfter = now.Add(1500 * time.Millisecond)
	case next.CurrentHand.Round == 1 && prev.CurrentHand.Round > 1 && len(next.CurrentHand.RoundCards) == 0:
		m.nextCPUPaceAfter = now.Add(1300 * time.Millisecond)
	case next.PendingRaiseFor >= 0 && (next.PendingRaiseFor != prev.PendingRaiseFor || next.PendingRaiseTo != prev.PendingRaiseTo):
		m.nextCPUPaceAfter = now.Add(1150 * time.Millisecond)
	case next.CurrentHand.MaoDeOnzePending && !prev.CurrentHand.MaoDeOnzePending:
		m.nextCPUPaceAfter = now.Add(1150 * time.Millisecond)
	default:
		m.nextCPUPaceAfter = now.Add(900 * time.Millisecond)
	}
}

func (m onlineMatchModel) handleHostAction(msg hostActionMsg) (tea.Model, tea.Cmd) {
	if !msg.ok {
		return m, nil
	}
	prev := m.snapshot
	if err := applyRemoteAction(m.game, msg.action); err != nil {
		m.host.SendSystemToSeat(msg.action.Seat, tr("online_invalid_action_prefix")+err.Error())
	} else {
		pushSnapshotsToClients(m.host, m.game)
	}
	m.snapshot = m.game.Snapshot(m.localPlayerIdx)
	m.hostSeat = m.host.CurrentHostSeat()
	if !m.canFaceDownNow() {
		m.faceDownMode = false
	}
	m.visualState.applySnapshotVisualTransitions(prev, m.snapshot)
	(&m).updateCPUPace(prev, m.snapshot)
	if author, question, ok := truco.GenerateCPUQuestion(m.game, m.localPlayerIdx, localeCode()); ok {
		m.chatLog = appendChatLine(m.chatLog, author, question)
	}
	return m, tea.Batch(
		waitHostActionCmd(m.host),
		m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
		m.visualState.updatePlayAnimation(m.snapshot),
	)
}

func (m onlineMatchModel) handleHostEvent(msg hostEventMsg) (tea.Model, tea.Cmd) {
	if !msg.ok {
		return m, nil
	}
	if m.host != nil {
		m.hostSeat = m.host.CurrentHostSeat()
	}
	if strings.TrimSpace(msg.text) != "" {
		m.chatLog = append(m.chatLog, msg.text)
	}
	return m, waitHostEventCmd(m.host)
}

func (m onlineMatchModel) handleHostCPUStep(msg hostCPUStepMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return m, tea.Batch(m.setTransientError(msg.err), hostCPUStepCmd(m.game, m.host, m.localPlayerIdx, time.Now().Add(1*time.Second)))
	}
	if msg.changed {
		prev := m.snapshot
		m.snapshot = m.game.Snapshot(m.localPlayerIdx)
		if !m.canFaceDownNow() {
			m.faceDownMode = false
		}
		m.visualState.applySnapshotVisualTransitions(prev, m.snapshot)
		(&m).updateCPUPace(prev, m.snapshot)
		if author, question, ok := truco.GenerateCPUQuestion(m.game, m.localPlayerIdx, localeCode()); ok {
			m.chatLog = appendChatLine(m.chatLog, author, question)
		}
		return m, tea.Batch(
			hostCPUStepCmd(m.game, m.host, m.localPlayerIdx, m.nextCPUPaceAfter),
			m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
			m.visualState.updatePlayAnimation(m.snapshot),
		)
	}
	return m, hostCPUStepCmd(m.game, m.host, m.localPlayerIdx, m.nextCPUPaceAfter)
}

func (m onlineMatchModel) handleClientState(msg clientStateMsg) (tea.Model, tea.Cmd) {
	if !msg.ok {
		return m, nil
	}
	prev := m.snapshot
	m.snapshot = msg.snapshot
	if msg.snapshot.CurrentPlayerIdx >= 0 {
		m.localPlayerIdx = msg.snapshot.CurrentPlayerIdx
	}
	if m.cli != nil {
		m.hostSeat = m.cli.CurrentHostSeat()
	}
	if !m.canFaceDownNow() {
		m.faceDownMode = false
	}
	m.visualState.applySnapshotVisualTransitions(prev, m.snapshot)
	return m, tea.Batch(
		waitClientStateCmd(m.cli),
		m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
		m.visualState.updatePlayAnimation(m.snapshot),
	)
}

func (m onlineMatchModel) handleClientEvent(msg clientEventMsg) (tea.Model, tea.Cmd) {
	if !msg.ok {
		return m, nil
	}
	if m.cli != nil {
		m.hostSeat = m.cli.CurrentHostSeat()
	}
	if msg.text == netp2p.ClientEventHostLostFailover {
		if m.failoverRunning || m.cli == nil {
			return m, nil
		}
		m.failoverRunning = true
		return m, attemptClientFailoverCmd(m.cli)
	}
	if msg.text == netp2p.ClientEventHostShutdown {
		err := errors.New(tr("online_host_shutdown"))
		m.err = err
		m.errorLog = append(m.errorLog, err.Error())
		m.chatLog = append(m.chatLog, tr("online_host_shutdown"))
		return m, nil
	}
	if strings.HasPrefix(msg.text, "[replacement_invite] ") {
		rest := strings.TrimSpace(strings.TrimPrefix(msg.text, "[replacement_invite] "))
		if seatStr, keyStr, ok := strings.Cut(rest, " "); ok {
			if seatIdx, err := strconv.Atoi(strings.TrimSpace(seatStr)); err == nil {
				m.replacementKey = strings.TrimSpace(keyStr)
				m.chatLog = append(m.chatLog, fmt.Sprintf(tr("online_replacement_invite_format"), seatIdx+1, m.replacementKey))
				return m, waitClientEventCmd(m.cli)
			}
		}
	}
	if strings.TrimSpace(msg.text) != "" {
		m.chatLog = append(m.chatLog, msg.text)
	}
	if strings.HasPrefix(msg.text, "[erro] ") || strings.HasPrefix(msg.text, "[anticheat] ") || strings.HasPrefix(msg.text, "[system] "+tr("online_invalid_action_prefix")) {
		return m, tea.Batch(waitClientEventCmd(m.cli), m.setTransientError(errors.New(msg.text)))
	}
	return m, waitClientEventCmd(m.cli)
}

func (m onlineMatchModel) handleClientFailover(msg clientFailoverMsg) (tea.Model, tea.Cmd) {
	m.failoverRunning = false
	if msg.err != nil {
		m.err = msg.err
		m.errorLog = append(m.errorLog, msg.err.Error())
		m.chatLog = append(m.chatLog, tr("error_prefix")+msg.err.Error())
		return m, nil
	}
	if strings.TrimSpace(msg.note) != "" {
		m.chatLog = append(m.chatLog, msg.note)
	}
	if msg.promoted {
		if m.cli != nil {
			_ = m.cli.Close()
		}
		m.mode = onlineModeHost
		m.host = msg.host
		m.cli = nil
		m.game = msg.game
		m.snapshot = msg.snapshot
		m.localPlayerIdx = 0
		m.hostSeat = 0
		m.replacementKey = ""
		m.isOnline = true
		m.isHost = true
		if !m.canFaceDownNow() {
			m.faceDownMode = false
		}
		m.visualState = newVisualState(m.snapshot)
		m.nextCPUPaceAfter = time.Now().Add(900 * time.Millisecond)
		return m, tea.Batch(
			waitHostActionCmd(m.host),
			waitHostEventCmd(m.host),
			hostCPUStepCmd(m.game, m.host, m.localPlayerIdx, m.nextCPUPaceAfter),
			m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
			m.visualState.updatePlayAnimation(m.snapshot),
		)
	}
	if msg.cli != nil {
		if m.cli != nil {
			_ = m.cli.Close()
		}
		m.mode = onlineModeClient
		m.cli = msg.cli
		m.localPlayerIdx = msg.cli.AssignedSeat()
		m.hostSeat = msg.cli.CurrentHostSeat()
		m.replacementKey = ""
		m.isOnline = true
		m.isHost = false
		return m, tea.Batch(waitClientStateCmd(m.cli), waitClientEventCmd(m.cli))
	}
	return m, waitClientEventCmd(m.cli)
}

func (m onlineMatchModel) handleOnlineKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if quit, cmd := (&m).handleKey(msg); quit {
		return m, cmd
	}
	return m, nil
}

func (m *onlineMatchModel) handleKey(msg tea.KeyMsg) (bool, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c":
		if m.mode == onlineModeHost && m.host != nil {
			m.host.SendSystem(tr("online_host_closed_match"))
		}
		return true, tea.Quit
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
		return false, nil
	}

	if submitted, handled := m.handleChatInputKey(msg); handled {
		if submitted != "" {
			if consumed, err := m.handleOnlineChatCommand(submitted); consumed {
				if err != nil {
					return false, m.setTransientError(err)
				}
				return false, nil
			}
			if m.mode == onlineModeHost && m.host != nil {
				if err := m.host.SendHostChat(submitted); err != nil {
					return false, m.setTransientError(err)
				}
				if author, reply, ok := truco.HandlePartnerChat(m.game, m.localPlayerIdx, submitted, localeCode()); ok {
					m.chatLog = appendChatLine(m.chatLog, author, reply)
				}
			}
			if m.mode == onlineModeClient && m.cli != nil {
				if err := m.cli.SendChat(submitted); err != nil {
					return false, m.setTransientError(err)
				}
			}
		}
		return false, nil
	}

	key := strings.ToLower(msg.String())
	if key == "q" {
		if m.mode == onlineModeHost && m.host != nil {
			m.host.SendSystem(tr("online_host_closed_match"))
		}
		return true, tea.Quit
	}
	if key == "s" && m.mustRespondNow() {
		key = "t"
	} else if key == "c" && m.mustRespondNow() {
		key = "r"
	}

	switch key {
	case "1", "2", "3", "t", "a", "r", "v":
		if m.trickOverlayMsg != "" {
			return false, nil
		}
		if err := m.applyKeyAction(key); err != nil {
			return false, tea.Batch(
				m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
				m.visualState.updatePlayAnimation(m.snapshot),
				m.setTransientError(err),
			)
		}
		if key == "1" || key == "2" || key == "3" {
			idx := int(key[0] - '1')
			m.visualState.onCardAccepted(idx)
		}
		return false, tea.Batch(
			m.visualState.updateTrickOverlay(m.snapshot, m.localPlayerIdx),
			m.visualState.updatePlayAnimation(m.snapshot),
		)
	default:
		return false, nil
	}
}

func (m *onlineMatchModel) handleOnlineChatCommand(input string) (bool, error) {
	line := strings.TrimSpace(input)
	if !strings.HasPrefix(line, "/") {
		return false, nil
	}
	parts := strings.Fields(line)
	if len(parts) == 0 {
		return true, nil
	}
	switch strings.ToLower(parts[0]) {
	case "/host":
		if len(parts) != 2 {
			return true, errors.New(tr("online_cmd_use_host"))
		}
		slot, err := strconv.Atoi(parts[1])
		if err != nil || slot < 1 || slot > len(m.snapshot.Players) {
			return true, errors.New(tr("online_cmd_invalid_slot"))
		}
		candidate := slot - 1
		if m.mode == onlineModeHost {
			return true, m.host.CastHostVote(0, candidate)
		}
		return true, m.cli.SendHostVote(candidate)
	case "/invite":
		if len(parts) != 2 {
			return true, errors.New(tr("online_cmd_use_invite"))
		}
		slot, err := strconv.Atoi(parts[1])
		if err != nil || slot < 2 || slot > len(m.snapshot.Players) {
			return true, errors.New(tr("online_cmd_invalid_slot"))
		}
		target := slot - 1
		if m.mode == onlineModeHost {
			key, err := m.host.RequestReplacementInvite(0, target)
			if err != nil {
				return true, err
			}
			m.replacementKey = key
			m.chatLog = append(m.chatLog, fmt.Sprintf(tr("online_replacement_invite_format"), slot, key))
			return true, nil
		}
		return true, m.cli.RequestReplacementInvite(target)
	default:
		return false, nil
	}
}

func (m *onlineMatchModel) syncProvisionalCPUs() bool {
	if m.mode != onlineModeHost || m.host == nil || m.game == nil {
		return false
	}
	connected := m.host.ConnectedSeats()
	slots := m.host.Slots()
	changed := false
	for i := range m.snapshot.Players {
		if i < len(slots) && strings.TrimSpace(slots[i]) != "" {
			if m.game.SetPlayerName(m.snapshot.Players[i].ID, slots[i]) {
				changed = true
			}
		}
		if i == 0 {
			continue
		}
		playerID := m.snapshot.Players[i].ID
		_, provisional := m.game.PlayerCPU(playerID)
		seatOnline := connected[i]
		if !seatOnline && !provisional {
			if m.game.SetPlayerCPU(playerID, true, true) {
				changed = true
				m.chatLog = append(m.chatLog, fmt.Sprintf(tr("online_provisional_cpu_on"), m.snapshot.Players[i].Name))
			}
			continue
		}
		if seatOnline && provisional {
			if m.game.SetPlayerCPU(playerID, false, false) {
				changed = true
				m.chatLog = append(m.chatLog, fmt.Sprintf(tr("online_provisional_cpu_off"), m.snapshot.Players[i].Name))
			}
		}
	}
	if changed {
		m.snapshot = m.game.Snapshot(m.localPlayerIdx)
		pushSnapshotsToClients(m.host, m.game)
	}
	return changed
}

func hostCPUStepCmd(game *truco.Game, host *netp2p.HostSession, localSeat int, notBefore time.Time) tea.Cmd {
	delay := 150 * time.Millisecond
	if until := time.Until(notBefore); until > delay {
		delay = until
	}
	return tea.Tick(delay, func(time.Time) tea.Msg {
		if game == nil || host == nil {
			return hostCPUStepMsg{}
		}
		snap := game.Snapshot(localSeat)
		if snap.MatchFinished {
			return hostCPUStepMsg{}
		}
		isCPU, pid := game.IsCPUTurn()
		if !isCPU || pid == 0 {
			return hostCPUStepMsg{}
		}
		act := truco.DecideCPUActionCpp(game, pid)
		if err := applyCPUActionToGame(game, pid, act); err != nil {
			return hostCPUStepMsg{err: err}
		}
		pushSnapshotsToClients(host, game)
		return hostCPUStepMsg{
			snapshot: game.Snapshot(localSeat),
			changed:  true,
		}
	})
}

func (m *onlineMatchModel) applyKeyAction(key string) error {
	if m.snapshot.MatchFinished {
		return nil
	}

	if m.mode == onlineModeHost {
		prev := m.snapshot
		switch key {
		case "v":
			if !m.canFaceDownNow() {
				return errors.New(tr("facedown_unavailable"))
			}
			m.faceDownMode = !m.faceDownMode
			return nil
		case "1", "2", "3":
			idx := int(key[0] - '1')
			var err error
			if m.faceDownMode {
				err = m.game.PlayCardFaceDown(m.localPlayerIdx, idx)
				m.faceDownMode = false
			} else {
				err = m.game.PlayCard(m.localPlayerIdx, idx)
			}
			if err != nil {
				return err
			}
		case "t":
			if err := requestOrRaiseTruco(m.game, m.localPlayerIdx); err != nil {
				return err
			}
		case "a":
			if err := respondPendingAction(m.game, m.localPlayerIdx, true); err != nil {
				return err
			}
		case "r":
			if err := respondPendingAction(m.game, m.localPlayerIdx, false); err != nil {
				return err
			}
		}
		pushSnapshotsToClients(m.host, m.game)
		m.snapshot = m.game.Snapshot(m.localPlayerIdx)
		m.updateCPUPace(prev, m.snapshot)
		if author, question, ok := truco.GenerateCPUQuestion(m.game, m.localPlayerIdx, localeCode()); ok {
			m.chatLog = appendChatLine(m.chatLog, author, question)
		}
		return nil
	}

	if m.mode == onlineModeClient {
		switch key {
		case "v":
			if !m.canFaceDownNow() {
				return errors.New(tr("facedown_unavailable"))
			}
			m.faceDownMode = !m.faceDownMode
			return nil
		case "1", "2", "3":
			idx := int(key[0] - '1')
			faceDown := m.faceDownMode
			m.faceDownMode = false
			return m.cli.SendGameActionWithOptions("play", idx, faceDown)
		case "t":
			return m.cli.SendGameAction("truco", 0)
		case "a":
			return m.cli.SendGameAction("accept", 0)
		case "r":
			return m.cli.SendGameAction("refuse", 0)
		}
	}
	return nil
}

func (m onlineMatchModel) View() string {
	return m.UIModel.View()
}

func selectFailoverSeat(fs netp2p.ClientFailoverState) int {
	if fs.HostSeat > 0 &&
		fs.HostSeat < fs.NumPlayers &&
		fs.HostSeat < len(fs.Slots) &&
		strings.TrimSpace(fs.Slots[fs.HostSeat]) != "" &&
		strings.TrimSpace(fs.PeerHosts[fs.HostSeat]) != "" {
		return fs.HostSeat
	}
	for seat := 1; seat < fs.NumPlayers; seat++ {
		if seat >= len(fs.Slots) || strings.TrimSpace(fs.Slots[seat]) == "" {
			continue
		}
		if strings.TrimSpace(fs.PeerHosts[seat]) != "" {
			return seat
		}
	}
	return -1
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func firstNonZero(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}

func attemptClientFailoverCmd(cli *netp2p.ClientSession) tea.Cmd {
	return func() tea.Msg {
		if cli == nil {
			return clientFailoverMsg{err: errors.New(tr("online_failover_missing_session"))}
		}
		fs := cli.FailoverState()
		if !fs.Ready {
			return clientFailoverMsg{err: errors.New(tr("online_failover_missing_state"))}
		}
		targetSeat := selectFailoverSeat(fs)
		if targetSeat < 0 {
			return clientFailoverMsg{err: errors.New(tr("online_failover_no_candidate"))}
		}
		inv := fs.Invite
		hostAddr := strings.TrimSpace(fs.PeerHosts[targetSeat])
		switch strings.TrimSpace(inv.Transport) {
		case netp2p.TransportRelayQUICV2:
			inv.RelayAuthorityPeer = firstNonEmpty(hostAddr, fs.RouteHint)
		case netp2p.TransportTailnetTSNetV1:
			inv.TailnetAuthorityNode = firstNonEmpty(hostAddr, fs.RouteHint, fs.Relay.TailnetAuthority)
			if fs.Relay.TailnetServicePort > 0 {
				inv.TailnetServicePort = fs.Relay.TailnetServicePort
			}
			if fs.HandoffPort > 0 {
				inv.TailnetServicePort = fs.HandoffPort
			}
		default:
			if hostAddr == "" {
				return clientFailoverMsg{err: errors.New(tr("online_failover_no_addr"))}
			}
			addr := net.JoinHostPort(hostAddr, strconv.Itoa(fs.HandoffPort))
			inv.Addr = addr
		}

		if fs.AssignedSeat == targetSeat {
			rotatedSnap, err := netp2p.RotateFailoverSnapshot(*fs.FullState, targetSeat)
			if err != nil {
				return clientFailoverMsg{err: err}
			}
			rotatedSlots := netp2p.RotateSeatSlice(fs.Slots, targetSeat)
			rotatedPeers := netp2p.RotateSeatMapString(fs.PeerHosts, targetSeat, fs.NumPlayers)
			rotatedSeatIDs := netp2p.RotateSeatMapString(fs.SeatSessionIDs, targetSeat, fs.NumPlayers)

			game, err := truco.NewGameFromSnapshot(rotatedSnap)
			if err != nil {
				return clientFailoverMsg{err: err}
			}
			host, _, err := netp2p.NewRecoveredHostSession(
				net.JoinHostPort("0.0.0.0", strconv.Itoa(fs.HandoffPort)),
				rotatedSlots[0],
				fs.NumPlayers,
				netp2p.RecoveredHostState{
					Token:                 inv.Token,
					TLSSeed:               fs.TLSSeed,
					RelayHostAdminToken:   fs.RelayHostAdminToken,
					RelayHostPeerID:       fmt.Sprintf("seat-%d", targetSeat),
					RelayEpoch:            fs.Epoch + 1,
					TailnetSessionID:      inv.TailnetSessionID,
					TailnetHostAdminToken: fs.TailnetHostAdminToken,
					TailnetNodeName:       fs.Relay.TailnetNodeName,
					TailnetServicePort:    firstNonZero(fs.Relay.TailnetServicePort, inv.TailnetServicePort, fs.HandoffPort),
					Slots:                 rotatedSlots,
					SeatSessionIDs:        rotatedSeatIDs,
					PeerHosts:             rotatedPeers,
					TableHostSeat:         0,
				},
				netp2p.HostConfig{
					Variant:               string(game.Variant()),
					HandoffPort:           fs.HandoffPort,
					AdvertiseHost:         hostAddr,
					RelayURL:              inv.RelayURL,
					RelaySPKIPin:          inv.RelaySPKIPin,
					TransportMode:         inv.Transport,
					RelaySessionID:        inv.RelaySessionID,
					RelayHostAdminToken:   fs.RelayHostAdminToken,
					TailnetCoordinatorURL: inv.TailnetCoordinatorURL,
					TailnetControlURL:     inv.TailnetControlURL,
					TailnetSessionID:      inv.TailnetSessionID,
					TailnetHostAdminToken: fs.TailnetHostAdminToken,
					TailnetNodeName:       fs.Relay.TailnetNodeName,
					TailnetServicePort:    firstNonZero(fs.Relay.TailnetServicePort, inv.TailnetServicePort, fs.HandoffPort),
				},
			)
			if err != nil {
				return clientFailoverMsg{err: err}
			}
			pushSnapshotsToClients(host, game)
			return clientFailoverMsg{
				promoted: true,
				host:     host,
				game:     game,
				snapshot: game.Snapshot(0),
				note:     tr("online_failover_promoted"),
			}
		}

		var lastErr error
		for attempt := 1; attempt <= 16; attempt++ {
			var newCli *netp2p.ClientSession
			var err error
			if inv.Transport == netp2p.TransportRelayQUICV2 || inv.Transport == netp2p.TransportTailnetTSNetV1 {
				rs := fs.Relay
				if inv.RelayAuthorityPeer != "" {
					rs.AuthorityPeer = inv.RelayAuthorityPeer
				}
				if inv.TailnetAuthorityNode != "" {
					rs.TailnetAuthority = inv.TailnetAuthorityNode
				}
				newCli, err = netp2p.RejoinSession(inv, fs.Name, fs.DesiredRole, fs.SessionID, 1, rs)
			} else {
				newCli, err = netp2p.RejoinSession(inv, fs.Name, fs.DesiredRole, fs.SessionID, 1)
			}
			if err == nil {
				return clientFailoverMsg{
					cli:  newCli,
					note: tr("online_failover_rejoined"),
				}
			}
			lastErr = err
			if attempt < 16 {
				time.Sleep(time.Duration(minInt(attempt, 6)) * 300 * time.Millisecond)
			}
		}
		return clientFailoverMsg{err: fmt.Errorf(tr("online_failover_rejoin_failed"), lastErr)}
	}
}

func waitHostActionCmd(host *netp2p.HostSession) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-host.Done():
			return hostActionMsg{ok: false}
		case a, ok := <-host.Actions():
			return hostActionMsg{action: a, ok: ok}
		}
	}
}

func waitHostEventCmd(host *netp2p.HostSession) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-host.Done():
			return hostEventMsg{ok: false}
		case ev, ok := <-host.Events():
			return hostEventMsg{text: ev, ok: ok}
		}
	}
}

func waitClientStateCmd(cli *netp2p.ClientSession) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-cli.Done():
			return clientStateMsg{ok: false}
		case st, ok := <-cli.StateUpdates():
			return clientStateMsg{snapshot: st, ok: ok}
		}
	}
}

func waitClientEventCmd(cli *netp2p.ClientSession) tea.Cmd {
	return func() tea.Msg {
		select {
		case <-cli.Done():
			return clientEventMsg{ok: false}
		case ev, ok := <-cli.Events():
			return clientEventMsg{text: ev, ok: ok}
		}
	}
}
