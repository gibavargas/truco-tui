package ui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"truco-tui/internal/netp2p"
	"truco-tui/internal/netroom"
	"truco-tui/internal/truco"
)

// TUI concentra toda a interface textual em ASCII.
//
// Observação importante de frontend:
// Este arquivo é intencionalmente comentado em maior detalhe porque os fluxos de
// tela + input em terminal costumam ser a área com mais manutenção e regressão.
type TUI struct {
	in  *bufio.Reader
	out *os.File
}

func New() *TUI {
	return &TUI{
		in:  bufio.NewReader(os.Stdin),
		out: os.Stdout,
	}
}

func (t *TUI) Run() error {
	for {
		menu := newLobbyMenuModel()
		p := tea.NewProgram(menu)
		finalModel, err := p.Run()
		if err != nil {
			return err
		}
		choice := finalModel.(lobbyMenuModel).selected

		switch choice {
		case tr("lobby_choose_offline"):
			if err := t.runOffline(); err != nil {
				t.waitErr(err)
			}
		case tr("lobby_choose_online"):
			if err := t.runOnlineLobby(); err != nil {
				t.waitErr(err)
			}
		case tr("lobby_choose_language"):
			t.switchLocaleFlow()
		case tr("lobby_choose_exit"):
			return nil
		default:
			t.wait(tr("menu_invalid_option"))
		}
	}
}

func (t *TUI) switchLocaleFlow() {
	choice := strings.TrimSpace(t.ask(tr("language_prompt")))
	if !setLocale(choice) {
		t.wait(tr("language_invalid"))
		return
	}
	t.wait(fmt.Sprintf(tr("language_changed"), localeCode()))
}

func (t *TUI) runOffline() error {
	numPlayers, names, cpus, variant, err := t.collectOfflineSetup()
	if err != nil {
		return err
	}
	_ = numPlayers

	game, err := truco.NewGameWithVariant(names, cpus, variant)
	if err != nil {
		return err
	}

	// Initialize Bubble Tea Model
	model := InitialModel(game)
	p := tea.NewProgram(model, tea.WithAltScreen())

	if _, err := p.Run(); err != nil {
		return fmt.Errorf(tr("bubble_tea_run_error"), err)
	}
	return nil
}

func (t *TUI) collectOfflineSetup() (int, []string, []bool, truco.Variant, error) {
	playersRaw := t.ask(tr("prompt_players_count"))
	numPlayers, err := strconv.Atoi(playersRaw)
	if err != nil || (numPlayers != 2 && numPlayers != 4) {
		return 0, nil, nil, truco.VariantPaulista, errors.New(tr("error_invalid_player_count"))
	}

	variant, ok := parseVariantChoice(t.ask(tr("prompt_variant")))
	if !ok {
		return 0, nil, nil, truco.VariantPaulista, errors.New(tr("error_invalid_variant"))
	}

	localName := strings.TrimSpace(t.ask(tr("prompt_your_name")))
	if localName == "" {
		localName = tr("default_you")
	}

	names := make([]string, numPlayers)
	cpus := make([]bool, numPlayers)
	names[0] = localName
	cpus[0] = false

	for i := 1; i < numPlayers; i++ {
		ans := strings.ToLower(strings.TrimSpace(t.ask(fmt.Sprintf(tr("prompt_player_cpu"), i+1))))
		if ans == "s" || ans == "sim" || ans == "y" || ans == "yes" || ans == "" {
			switch i {
			case 1:
				names[i] = tr("cpu_name_opp1")
			case 2:
				names[i] = tr("cpu_name_partner")
			case 3:
				names[i] = tr("cpu_name_opp2")
			default:
				names[i] = fmt.Sprintf("CPU-%d", i+1)
			}
			cpus[i] = true
			continue
		}
		names[i] = strings.TrimSpace(t.ask(fmt.Sprintf(tr("prompt_player_name"), i+1)))
		if names[i] == "" {
			names[i] = fmt.Sprintf(tr("default_player_name"), i+1)
		}
	}
	return numPlayers, names, cpus, variant, nil
}

func (t *TUI) runOnlineLobby() error {
	t.clear()
	fmt.Fprintln(t.out, tr("online_title"))
	fmt.Fprintln(t.out, "1) "+tr("online_create_room"))
	fmt.Fprintln(t.out, "2) "+tr("online_join_room"))
	fmt.Fprintln(t.out, "3) "+tr("online_lan_direct"))
	fmt.Fprintln(t.out, "4) "+tr("online_lan_join"))
	fmt.Fprintln(t.out, "0) "+tr("online_back"))
	choice := t.ask(tr("online_choice"))

	switch choice {
	case "1":
		return t.hostRoomFlow()
	case "2":
		return t.joinRoomFlow()
	case "3":
		return t.hostLANFlow()
	case "4":
		return t.joinLANFlow()
	default:
		return nil
	}
}

func (t *TUI) hostRoomFlow() error {
	hostName := strings.TrimSpace(t.ask(tr("host_name_prompt")))
	if hostName == "" {
		hostName = tr("host_default_name")
	}
	nRaw := strings.TrimSpace(t.ask(tr("host_players_prompt")))
	n, err := strconv.Atoi(nRaw)
	if err != nil || (n != 2 && n != 4) {
		return errors.New(tr("error_invalid_player_count"))
	}
	variant, ok := parseVariantChoice(t.ask(tr("host_variant_prompt")))
	if !ok {
		return errors.New(tr("error_invalid_variant"))
	}

	cli := netroom.NewClient("")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer cli.Close()

	if err := cli.CreateSession(ctx, localeCode()); err != nil {
		return err
	}
	_, _, u, err := cli.HostRoom(ctx, hostName, n, string(variant))
	if err != nil {
		return err
	}
	cli.StartStream(ctx)

	model := newOnlineRoomModel(cli, true, u)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err = p.Run()
	return err
}

func (t *TUI) joinRoomFlow() error {
	name := strings.TrimSpace(t.ask(tr("join_name_prompt")))
	if name == "" {
		name = tr("join_default_name")
	}
	code := strings.TrimSpace(t.ask(tr("join_room_code_prompt")))
	if code == "" {
		return errors.New(tr("error_invalid_room_code"))
	}
	role := strings.ToLower(strings.TrimSpace(t.ask(tr("join_role_prompt"))))
	if role == "" {
		role = "auto"
	}

	cli := netroom.NewClient("")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer cli.Close()

	if err := cli.CreateSession(ctx, localeCode()); err != nil {
		return err
	}
	u, err := cli.JoinRoom(ctx, code, name, role)
	if err != nil {
		return err
	}
	cli.StartStream(ctx)

	model := newOnlineRoomModel(cli, false, u)
	p := tea.NewProgram(model, tea.WithAltScreen())
	_, err = p.Run()
	return err
}

func (t *TUI) hostLANFlow() error {
	hostName := strings.TrimSpace(t.ask(tr("host_name_prompt")))
	if hostName == "" {
		hostName = tr("host_default_name")
	}
	nRaw := strings.TrimSpace(t.ask(tr("host_players_prompt")))
	n, err := strconv.Atoi(nRaw)
	if err != nil || (n != 2 && n != 4) {
		return errors.New(tr("error_invalid_player_count"))
	}
	variant, ok := parseVariantChoice(t.ask(tr("host_variant_prompt")))
	if !ok {
		return errors.New(tr("error_invalid_variant"))
	}
	hostCfg := netp2p.HostConfig{TransportMode: netp2p.TransportTCPTLS, Variant: string(variant)}
	host, key, err := netp2p.NewHostSessionWithConfig("0.0.0.0:0", hostName, n, hostCfg)
	if err != nil {
		return err
	}
	defer host.Close()

	model := newOnlineLobbyHostModel(host, key)
	p := tea.NewProgram(model, tea.WithAltScreen())
	fm, err := p.Run()
	if err != nil {
		return err
	}
	final := fm.(onlineLobbyModel)
	if final.startMatch {
		return t.runHostMatch(host)
	}
	return nil
}

func (t *TUI) joinLANFlow() error {
	name := strings.TrimSpace(t.ask(tr("join_name_prompt")))
	if name == "" {
		name = tr("join_default_name")
	}
	key := strings.TrimSpace(t.ask(tr("join_key_prompt")))
	role := strings.ToLower(strings.TrimSpace(t.ask(tr("join_role_prompt"))))
	if role == "" {
		role = "auto"
	}

	cli, err := netp2p.JoinSession(key, name, role)
	if err != nil {
		return err
	}
	defer cli.Close()

	model := newOnlineLobbyClientModel(cli)
	p := tea.NewProgram(model, tea.WithAltScreen())
	fm, err := p.Run()
	if err != nil {
		return err
	}
	final := fm.(onlineLobbyModel)
	if final.startMatch {
		return t.runClientMatch(cli)
	}
	return nil
}

func parseHostTransportChoice(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "direct", "direto", "tcp", "tcp_tls", "tcp/tls":
		return netp2p.TransportTCPTLS
	case "2", "tailnet", "tailscale", "tsnet", "tailnet_tsnet_v1":
		return netp2p.TransportTailnetTSNetV1
	case "3", "relay", "relay_quic", "relay_quic_v2", "quic":
		return netp2p.TransportRelayQUICV2
	default:
		return netp2p.TransportAuto
	}
}

func (t *TUI) runHostMatch(host *netp2p.HostSession) error {
	slots := host.Slots()
	cpu := make([]bool, len(slots))
	// A variante é a anunciada no lobby (escolha do host); convidados
	// recebem a mesma no snapshot da partida.
	game, err := truco.NewGameWithVariant(slots, cpu, host.Variant())
	if err != nil {
		return err
	}
	model := newOnlineHostModel(host, game)
	p := tea.NewProgram(model, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		return err
	}
	return nil
}

func applyRemoteAction(game *truco.Game, a netp2p.ClientAction) error {
	switch a.Action {
	case "play":
		if a.FaceDown {
			return game.PlayCardFaceDown(a.Seat, a.CardIndex)
		}
		return game.PlayCard(a.Seat, a.CardIndex)
	case "truco":
		return requestOrRaiseTruco(game, a.Seat)
	case "accept":
		return respondPendingAction(game, a.Seat, true)
	case "refuse":
		return respondPendingAction(game, a.Seat, false)
	default:
		return fmt.Errorf(tr("online_unknown_action_format"), a.Action)
	}
}

func pushSnapshotsToClients(host *netp2p.HostSession, game *truco.Game) {
	slots := host.Slots()
	full := game.AuthoritativeSnapshot()
	full.Logs = nil
	full.CurrentPlayerIdx = -1
	for seat := 1; seat < len(slots); seat++ {
		s := maskedSnapshotForSeat(game.Snapshot(seat), seat)
		host.SendGameStateToSeat(seat, netp2p.Message{Type: "game_state", State: &s, FullState: &full})
	}
}

func maskedSnapshotForSeat(s truco.Snapshot, seat int) truco.Snapshot {
	out := s
	out.Players = append([]truco.Player(nil), s.Players...)
	seatTeam := -1
	if seat >= 0 && seat < len(s.Players) {
		seatTeam = s.Players[seat].Team
	}
	revealPartnerMaoDeOnze := s.NumPlayers == 4 &&
		s.CurrentHand.IsMaoDeOnze &&
		!s.CurrentHand.IsMaoDeFerro &&
		seatTeam >= 0 &&
		seatTeam == s.CurrentHand.MaoDeOnzeTeam
	for i := range out.Players {
		if i == seat || (revealPartnerMaoDeOnze && out.Players[i].Team == seatTeam) {
			out.Players[i].Hand = append([]truco.Card(nil), s.Players[i].Hand...)
			continue
		}
		out.Players[i].Hand = make([]truco.Card, len(s.Players[i].Hand))
	}
	return out
}

func (t *TUI) runClientMatch(cli *netp2p.ClientSession) error {
	var initial *truco.Snapshot
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	for initial == nil {
		select {
		case st := <-cli.StateUpdates():
			s := st
			initial = &s
		case ev := <-cli.Events():
			if ev == netp2p.ClientEventHostShutdown {
				return errors.New(tr("online_host_shutdown"))
			}
			if ev == netp2p.ClientEventHostLostFailover {
				return errors.New(tr("online_host_lost_failover"))
			}
		case <-cli.Done():
			return errors.New(tr("online_host_shutdown"))
		case <-timer.C:
			return fmt.Errorf("%s", tr("timeout_initial_state"))
		}
	}
	model := newOnlineClientModel(cli, *initial)
	p := tea.NewProgram(model, tea.WithAltScreen())
	fm, err := p.Run()
	if final, ok := fm.(onlineMatchModel); ok {
		if final.host != nil {
			_ = final.host.Close()
		}
		if final.cli != nil && final.cli != cli {
			_ = final.cli.Close()
		}
	}
	if err != nil {
		return err
	}
	return nil
}

func (t *TUI) clear() {
	fmt.Fprint(t.out, "\033[2J\033[H")
}

func (t *TUI) ask(label string) string {
	fmt.Fprintf(t.out, "%s: ", label)
	line, _ := t.in.ReadString('\n')
	return strings.TrimSpace(line)
}

func (t *TUI) wait(msg string) {
	fmt.Fprintln(t.out, msg)
	fmt.Fprintln(t.out, tr("press_enter_continue"))
	_, _ = t.in.ReadString('\n')
}

func (t *TUI) waitErr(err error) {
	t.wait(tr("error_prefix") + err.Error())
}
