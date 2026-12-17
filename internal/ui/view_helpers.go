package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"truco-tui/internal/truco"
)

func (m UIModel) renderStatusLine(width int) string {
	segments := []string{m.buildStatusLead()}
	segments = append(segments, m.helpControlHints()...)
	if width > 0 {
		return joinSegmentsWithinWidth(width, segments...)
	}
	return strings.Join(segments, "  │  ")
}

func (m UIModel) buildStatusLead() string {
	s := m.snapshot
	if len(s.Players) == 0 {
		if m.err != nil {
			return m.renderAlert(tr("error_prefix") + m.err.Error())
		}
		return ""
	}
	localIdx := 0
	if s.CurrentPlayerIdx >= 0 {
		localIdx = s.CurrentPlayerIdx
	}
	if localIdx < 0 || localIdx >= len(s.Players) {
		localIdx = 0
	}
	localTeam := s.Players[localIdx].Team

	if m.err != nil {
		return m.renderAlert(tr("error_prefix") + m.err.Error())
	}

	// Priority alerts
	if s.MatchFinished {
		return winnerStyle.Render(fmt.Sprintf(
			tr("status_match_over_format"), s.WinnerTeam+1))
	}

	if s.CurrentHand.MaoDeOnzePending {
		if s.CurrentHand.MaoDeOnzeTeam == localTeam {
			return m.renderAlert(tr("status_mao_de_onze_respond_format"))
		}
		return m.renderAlert(fmt.Sprintf(tr("status_mao_de_onze_wait_format"), s.CurrentHand.MaoDeOnzeTeam+1))
	}

	if s.PendingRaiseFor == localTeam {
		raiseTo := s.PendingRaiseTo
		if raiseTo == 0 {
			raiseTo = nextStakeUI(s.CurrentHand.Stake)
		}
		raiseName := raiseLabelUI(raiseTo)
		raiseBy := safePlayerName(s.Players, s.CurrentHand.RaiseRequester)
		return m.renderAlert(fmt.Sprintf(
			tr("status_truco_response_owner_format"),
			strings.ToUpper(raiseName),
			raiseTo,
			raiseBy,
			tr("ui_role_you"),
		))
	}

	if s.PendingRaiseFor != -1 {
		raiseTo := s.PendingRaiseTo
		if raiseTo == 0 {
			raiseTo = nextStakeUI(s.CurrentHand.Stake)
		}
		raiseBy := safePlayerName(s.Players, s.CurrentHand.RaiseRequester)
		waiting := tr("ui_role_opponent")
		if s.PendingRaiseFor == localTeam {
			waiting = tr("ui_role_partner")
		}
		return m.renderAlert(fmt.Sprintf(
			tr("status_truco_wait_owner_format"),
			strings.ToUpper(raiseLabelUI(raiseTo)),
			raiseTo,
			raiseBy,
			waiting,
		))
	}

	turnName := safePlayerName(s.Players, s.CurrentHand.Turn)
	turnInfo := fmt.Sprintf(tr("status_turn_format"), turnName)
	if s.CurrentHand.IsMaoDeFerro {
		turnInfo = tr("status_mao_de_ferro") + "  │  " + turnInfo
	}

	provisional := make([]string, 0, len(s.Players))
	for _, p := range s.Players {
		if p.ProvisionalCPU {
			provisional = append(provisional, clip(p.Name, 10))
		}
	}
	if len(provisional) > 0 {
		return turnInfo + "  │  " + tr("ui_role_cpu_prov") + ": " + strings.Join(provisional, ", ")
	}
	return turnInfo
}

func (m UIModel) helpControls() string {
	return strings.Join(m.helpControlHints(), "  ")
}

func (m UIModel) helpControlHints() []string {
	parts := []string{}
	if m.canPlayCardNow() {
		parts = append(parts, renderKeyHint("[1-3]", tr("help_play_cards_short")))
	}
	if m.canFaceDownNow() {
		label := tr("help_face_down_short")
		if m.faceDownMode {
			label = tr("help_face_down_armed_short")
		}
		parts = append(parts, renderKeyHint("[v]", label))
	}
	if m.mustRespondNow() {
		parts = append(parts, renderKeyHint("[a]", tr("help_accept_short")))
		if m.canRaisePendingNow() {
			nextTo := nextStakeUI(m.pendingRaiseTarget())
			parts = append(parts, renderKeyHint("[t]", fmt.Sprintf(tr("help_raise_short_format"), strings.ToUpper(raiseLabelUI(nextTo)), nextTo)))
		}
		parts = append(parts, renderKeyHint("[r]", tr("help_fold_short")))
	} else if m.canAskOrRaiseNow() {
		parts = append(parts, renderKeyHint("[t]", tr("help_truco_short")))
	}
	if m.activeTab == "chat" {
		parts = append(parts, renderKeyHint("[enter]", tr("help_send_short")))
	}
	if m.isOnline {
		parts = append(parts, renderKeyHint("[/host n]", tr("help_vote_host_short")))
		if m.isHost {
			parts = append(parts, renderKeyHint("[/invite n]", tr("help_invite_short")))
		} else {
			parts = append(parts, renderKeyHint("[/invite n]", tr("help_invite_request_short")))
		}
	}
	parts = append(parts, renderKeyHint("[tab]", tr("help_tab_short")))
	parts = append(parts, renderKeyHint("[q]", tr("help_quit_short")))
	return parts
}

func (m UIModel) gameplayActionHints() []string {
	parts := []string{}
	if m.canPlayCardNow() {
		parts = append(parts, renderKeyHint("[1-3]", tr("help_play_cards_short")))
	}
	if m.canFaceDownNow() {
		label := tr("help_face_down_short")
		if m.faceDownMode {
			label = tr("help_face_down_armed_short")
		}
		parts = append(parts, renderKeyHint("[v]", label))
	}
	if m.mustRespondNow() {
		parts = append(parts, renderKeyHint("[a]", tr("help_accept_short")))
		if m.canRaisePendingNow() {
			nextTo := nextStakeUI(m.pendingRaiseTarget())
			parts = append(parts, renderKeyHint("[t]", fmt.Sprintf(tr("help_raise_short_format"), strings.ToUpper(raiseLabelUI(nextTo)), nextTo)))
		}
		parts = append(parts, renderKeyHint("[r]", tr("help_fold_short")))
	} else if m.canAskOrRaiseNow() {
		parts = append(parts, renderKeyHint("[t]", tr("help_truco_short")))
	}
	return parts
}

func (m UIModel) panelActionSummary(width int) string {
	if width <= 0 {
		return ""
	}
	segments := []string{chipAccentStyle.Render(tr("panel_actions_prefix"))}
	segments = append(segments, m.gameplayActionHints()...)
	if len(segments) == 1 {
		if m.snapshot.MatchFinished {
			segments = append(segments, winnerStyle.Render(tr("panel_actions_match_over")))
		} else {
			segments = append(segments, keyHintStyle.Render(tr("panel_actions_wait_turn")))
		}
	}
	return joinSegmentsWithinWidth(width, segments...)
}

func (m UIModel) localActionContext() (int, int, bool) {
	if len(m.snapshot.Players) == 0 {
		return -1, -1, false
	}
	localIdx := m.localPlayerIdx
	if m.snapshot.CurrentPlayerIdx >= 0 {
		localIdx = m.snapshot.CurrentPlayerIdx
	}
	if localIdx < 0 || localIdx >= len(m.snapshot.Players) {
		return -1, -1, false
	}
	player := m.snapshot.Players[localIdx]
	return player.ID, player.Team, true
}

func (m UIModel) canPlayCardNow() bool {
	localID, _, ok := m.localActionContext()
	return ok &&
		!m.snapshot.MatchFinished &&
		m.snapshot.PendingRaiseFor == -1 &&
		!m.snapshot.CurrentHand.MaoDeOnzePending &&
		m.snapshot.TurnPlayer == localID
}

func (m UIModel) canFaceDownNow() bool {
	return m.canPlayCardNow() && m.snapshot.CurrentHand.Round >= 2 && !m.snapshot.CurrentHand.IsMaoDeFerro
}

func (m UIModel) mustRespondNow() bool {
	_, localTeam, ok := m.localActionContext()
	if !ok || m.snapshot.MatchFinished {
		return false
	}
	if m.snapshot.CurrentHand.MaoDeOnzePending && m.snapshot.CurrentHand.MaoDeOnzeTeam == localTeam {
		return true
	}
	return m.snapshot.PendingRaiseFor == localTeam
}

func (m UIModel) pendingRaiseTarget() int {
	if m.snapshot.PendingRaiseTo > 0 {
		return m.snapshot.PendingRaiseTo
	}
	return nextStakeUI(m.snapshot.CurrentHand.Stake)
}

func (m UIModel) canRaisePendingNow() bool {
	if m.snapshot.CurrentHand.MaoDeOnzePending {
		return false
	}
	return m.mustRespondNow() && m.pendingRaiseTarget() < matchTargetPoints
}

func (m UIModel) canAskOrRaiseNow() bool {
	localID, _, ok := m.localActionContext()
	return ok &&
		!m.snapshot.MatchFinished &&
		!m.snapshot.CurrentHand.MaoDeOnzePending &&
		((m.snapshot.PendingRaiseFor == -1 && m.snapshot.TurnPlayer == localID && m.snapshot.CanAskTruco) || m.canRaisePendingNow())
}

func (m UIModel) renderTrucoDisputeControls(maxW int) string {
	if !m.mustRespondNow() {
		return keyHintStyle.Render(clip(tr("overlay_truco_wait_response"), maxW))
	}
	pendingTo := m.pendingRaiseTarget()
	nextTo := nextStakeUI(pendingTo)

	acceptKey := lipgloss.NewStyle().Foreground(lipgloss.Color("78")).Bold(true).Render("[A]")
	acceptLbl := lipgloss.NewStyle().Foreground(lgWhite).Bold(true).Render(fmt.Sprintf(" %s (%d)", tr("help_accept_short"), pendingTo))
	acceptFull := acceptKey + acceptLbl
	acceptShort := acceptKey + lipgloss.NewStyle().Foreground(lgWhite).Bold(true).Render(" "+tr("help_accept_short"))

	foldKey := lipgloss.NewStyle().Foreground(lgRed).Bold(true).Render("[R]")
	foldLbl := lipgloss.NewStyle().Foreground(lgWhite).Bold(true).Render(" " + tr("help_fold_short"))
	foldBtn := foldKey + foldLbl

	var fullParts, shortParts []string
	fullParts = append(fullParts, acceptFull)
	shortParts = append(shortParts, acceptShort)

	if m.canRaisePendingNow() {
		raiseKey := lipgloss.NewStyle().Foreground(lgYellow).Bold(true).Render("[T]")
		raiseFull := raiseKey + lipgloss.NewStyle().Foreground(lgWhite).Bold(true).Render(
			fmt.Sprintf(" %s (%s %d)", tr("help_raise_short"), strings.ToUpper(raiseLabelUI(nextTo)), nextTo),
		)
		raiseShort := raiseKey + lipgloss.NewStyle().Foreground(lgWhite).Bold(true).Render(
			fmt.Sprintf(" %s %d", tr("help_raise_short"), nextTo),
		)
		fullParts = append(fullParts, raiseFull)
		shortParts = append(shortParts, raiseShort)
	}
	fullParts = append(fullParts, foldBtn)
	shortParts = append(shortParts, foldBtn)

	full := strings.Join(fullParts, "   ")
	if maxW <= 0 || lipgloss.Width(full) <= maxW {
		return full
	}
	compact := strings.Join(shortParts, "  ")
	if lipgloss.Width(compact) <= maxW {
		return compact
	}
	return fitSingleLine(strings.Join(shortParts, " "), maxW)
}

func (m UIModel) chatCommandsHint() string {
	if m.isOnline {
		if m.isHost {
			return tr("panel_chat_commands_online_host")
		}
		return tr("panel_chat_commands_online_client")
	}
	return tr("panel_chat_commands_offline")
}

func renderMatchProgressBar(points int, fillColor lipgloss.Color, grouped bool) string {
	return renderMatchProgressBarAnimated(points, fillColor, grouped, -1, -1, 0)
}

func renderMatchProgressBarAnimated(points int, fillColor lipgloss.Color, grouped bool, animFrom, animTo, uiFrame int) string {
	clamped := clampInt(points, 0, matchTargetPoints)
	if clamped >= matchTargetPoints-1 {
		fillColor = lgYellow
	}
	filledStyle := lipgloss.NewStyle().Foreground(fillColor).Bold(true)
	animStyle := lipgloss.NewStyle().Foreground(lgYellow).Bold(true)
	emptyStyle := lipgloss.NewStyle().Foreground(lgDim)
	animGlyphs := []string{"✦", "◉", "●", "◈"}

	var b strings.Builder
	for i := 0; i < matchTargetPoints; i++ {
		if grouped && i > 0 && i%3 == 0 {
			b.WriteByte(' ')
		}
		if i < clamped {
			if animFrom >= 0 && i >= animFrom && i < animTo {
				glyph := animGlyphs[(uiFrame+i)%len(animGlyphs)]
				b.WriteString(animStyle.Render(glyph))
			} else {
				b.WriteString(filledStyle.Render("●"))
			}
		} else {
			b.WriteString(emptyStyle.Render("○"))
		}
	}
	return b.String()
}

func renderMatchProgressChipAnimated(teamLabel string, points int, teamColor lipgloss.Color, grouped bool, animFrom, animTo, uiFrame int) string {
	clamped := clampInt(points, 0, matchTargetPoints)
	labelColor := teamColor
	if clamped >= matchTargetPoints-1 || (animFrom >= 0 && animTo > animFrom) {
		labelColor = lgYellow
	}
	label := lipgloss.NewStyle().Foreground(labelColor).Bold(true).Render(teamLabel)
	pips := renderMatchProgressBarAnimated(clamped, teamColor, grouped, animFrom, animTo, uiFrame)
	counterText := fmt.Sprintf("%d/%d", clamped, matchTargetPoints)
	if animFrom >= 0 && animTo > animFrom {
		counterText = fmt.Sprintf("+%d %d/%d", animTo-animFrom, clamped, matchTargetPoints)
	}
	counter := lipgloss.NewStyle().Foreground(labelColor).Bold(true).Render(counterText)
	content := label + " " + pips + " " + counter
	rendered := chipStyle.Render(content)
	return enforceBlockBackground(rendered, currentPalette.ScoreChipBG)
}

func (m UIModel) renderRoleLane(width int) string {
	if width <= 0 || len(m.snapshot.Players) == 0 {
		return ""
	}
	localIdx := m.localPlayerIdx
	if m.snapshot.CurrentPlayerIdx >= 0 {
		localIdx = m.snapshot.CurrentPlayerIdx
	}
	if localIdx < 0 || localIdx >= len(m.snapshot.Players) {
		localIdx = 0
	}
	localID := m.snapshot.Players[localIdx].ID
	roles := deriveSeatRoles(m.snapshot, localIdx, m.isOnline, m.hostSeat)
	localInfo := roles[localID]
	badges := m.roleBadgeLabels(localInfo)
	if len(badges) == 0 {
		badges = []string{tr("ui_role_you")}
	}

	t1Pts := m.snapshot.MatchPoints[0]
	t2Pts := m.snapshot.MatchPoints[1]

	fullRoleChip := chipAccentStyle.Render(fmt.Sprintf("%s %s", tr("role_lane_you_prefix"), strings.Join(badges, " · ")))
	shortRoleChip := chipAccentStyle.Render(fmt.Sprintf("%s %s", tr("role_lane_you_prefix"), badges[0]))

	var extras []string
	if m.snapshot.PendingRaiseFor != -1 {
		raiseBy := safePlayerName(m.snapshot.Players, m.snapshot.CurrentHand.RaiseRequester)
		raiseTo := m.snapshot.PendingRaiseTo
		if raiseTo == 0 {
			raiseTo = nextStakeUI(m.snapshot.CurrentHand.Stake)
		}
		extras = append(extras, alertStyle.Render(
			fmt.Sprintf(tr("role_lane_raise_pending_format"), raiseBy, strings.ToUpper(raiseLabelUI(raiseTo)), raiseTo),
		))
	}
	if m.isOnline {
		extras = append(extras, chipStyle.Render(fmt.Sprintf("%s %s", tr("role_lane_host_prefix"), safePlayerName(m.snapshot.Players, m.hostSeat))))
	}
	provisional := make([]string, 0, len(m.snapshot.Players))
	for _, p := range m.snapshot.Players {
		if p.ProvisionalCPU {
			provisional = append(provisional, clip(p.Name, 10))
		}
	}
	if len(provisional) > 0 {
		extras = append(extras, chipStyle.Render(fmt.Sprintf("%s %s", tr("ui_role_cpu_prov"), strings.Join(provisional, ","))))
	}

	t1AnimFrom, t1AnimTo := -1, -1
	t2AnimFrom, t2AnimTo := -1, -1
	if m.visualState.scoreAnimFrames > 0 {
		if m.visualState.scoreAnimTeam == 0 {
			t1AnimFrom, t1AnimTo = m.visualState.scoreAnimFrom, m.visualState.scoreAnimTo
		} else if m.visualState.scoreAnimTeam == 1 {
			t2AnimFrom, t2AnimTo = m.visualState.scoreAnimFrom, m.visualState.scoreAnimTo
		}
	}

	// Prefer grouped 3·3·3·3 beans/pips when both tracks + role chip fit;
	// step down to compact 12-pip tracks (and shorter role badge if needed)
	// on narrower terminals so both teams' road-to-12 tracks stay visible.
	t1Grouped := renderMatchProgressChipAnimated("T1", t1Pts, teamOneColor, true, t1AnimFrom, t1AnimTo, m.visualState.uiFrame)
	t2Grouped := renderMatchProgressChipAnimated("T2", t2Pts, teamTwoColor, true, t2AnimFrom, t2AnimTo, m.visualState.uiFrame)
	groupedCoreW := lipgloss.Width(t1Grouped) + 1 + lipgloss.Width(t2Grouped) + 1 + lipgloss.Width(fullRoleChip)

	var segments []string
	if groupedCoreW <= width {
		segments = append(segments, t1Grouped, t2Grouped, fullRoleChip)
	} else {
		t1Compact := renderMatchProgressChipAnimated("T1", t1Pts, teamOneColor, false, t1AnimFrom, t1AnimTo, m.visualState.uiFrame)
		t2Compact := renderMatchProgressChipAnimated("T2", t2Pts, teamTwoColor, false, t2AnimFrom, t2AnimTo, m.visualState.uiFrame)
		compactFullRoleW := lipgloss.Width(t1Compact) + 1 + lipgloss.Width(t2Compact) + 1 + lipgloss.Width(fullRoleChip)
		if compactFullRoleW <= width {
			segments = append(segments, t1Compact, t2Compact, fullRoleChip)
		} else {
			segments = append(segments, t1Compact, t2Compact, shortRoleChip)
		}
	}
	segments = append(segments, extras...)
	return joinSegmentsWithinWidth(width, segments...)
}

func (m UIModel) roleBadgeLabels(info SeatRoleInfo) []string {
	keys := roleBadgeKeys(info)
	labels := make([]string, 0, len(keys))
	for _, k := range keys {
		labels = append(labels, strings.ToUpper(tr(k)))
	}
	return labels
}

func renderKeyHint(key, label string) string {
	return keyHintKeyStyle.Render(key) + " " + keyHintStyle.Render(label)
}

func nextStakeUI(s int) int {
	switch s {
	case 1:
		return 3
	case 3:
		return 6
	case 6:
		return 9
	case 9:
		return 12
	default:
		return s
	}
}

func raiseLabelUI(stake int) string {
	switch stake {
	case 3:
		return tr("truco_call_truco")
	case 6:
		return tr("truco_call_six")
	case 9:
		return tr("truco_call_nine")
	case 12:
		return tr("truco_call_twelve")
	default:
		return fmt.Sprintf("%d", stake)
	}
}

func stakeLadderLabel(current, pending int) string {
	steps := []int{1, 3, 6, 9, 12}
	parts := make([]string, 0, len(steps))
	for _, step := range steps {
		switch {
		case pending == step:
			parts = append(parts, fmt.Sprintf("{%d}", step))
		case current == step:
			parts = append(parts, fmt.Sprintf("[%d]", step))
		default:
			parts = append(parts, fmt.Sprintf("%d", step))
		}
	}
	return strings.Join(parts, ">")
}

func joinSegmentsWithinWidth(width int, segments ...string) string {
	if width <= 0 {
		return ""
	}
	out := ""
	for _, seg := range segments {
		if seg == "" {
			continue
		}
		candidate := seg
		if out != "" {
			candidate = out + " " + seg
		}
		if lipgloss.Width(candidate) <= width {
			out = candidate
			continue
		}
		if out == "" {
			out = ansi.Truncate(seg, width, "")
		}
		break
	}
	return fitSingleLine(out, width)
}

func joinHorizontalWithSpacer(pos lipgloss.Position, spacer string, parts ...string) string {
	if len(parts) == 0 {
		return ""
	}
	out := parts[0]
	for i := 1; i < len(parts); i++ {
		out = lipgloss.JoinHorizontal(pos, out, spacer, parts[i])
	}
	return out
}

func fitSingleLine(line string, width int) string {
	if width <= 0 {
		return ""
	}
	line = strings.ReplaceAll(line, "\n", " ")
	line = ansi.Truncate(line, width, "")
	lineW := lipgloss.Width(line)
	if lineW < width {
		line += strings.Repeat(" ", width-lineW)
	}
	return line
}

func (m UIModel) renderCompactFlightRow(width int) string {
	s := m.snapshot
	if width < 8 || m.playAnimFrames <= 0 || m.playAnimCardIndex < 0 || m.playAnimCardIndex >= len(s.CurrentHand.RoundCards) {
		return ""
	}

	pc := s.CurrentHand.RoundCards[m.playAnimCardIndex]
	localIdx := 0
	if s.CurrentPlayerIdx >= 0 {
		localIdx = s.CurrentPlayerIdx
	}
	localPlayerID := localIdx
	if localIdx >= 0 && localIdx < len(s.Players) {
		localPlayerID = s.Players[localIdx].ID
	}
	rel := relativePosition(pc.PlayerID, localPlayerID, s.Players)
	progress := playAnimationProgress(m.playAnimFrames)
	pos := lerp(animSourcePosition(rel), 0.5, progress)

	pName := clip(safePlayerName(s.Players, pc.PlayerID), compactPlayedNameMax)
	label := lipgloss.NewStyle().Foreground(lgCyan).Bold(true).Render(fmt.Sprintf("%s %s", animArrow(rel), pName))
	card := renderCardForTier(pc.Card, false, cardTierInline)
	if pc.FaceDown {
		card = renderCardBackForTier(cardTierInline)
	}
	flight := label + " " + card
	if lipgloss.Width(flight) >= width {
		return fitSingleLine(flight, width)
	}
	return lipgloss.PlaceHorizontal(width, lipgloss.Position(pos), flight)
}

func (m UIModel) matchedTrickPiles(playerID int) []truco.TrickPile {
	s := m.snapshot
	if playerID < 0 || len(s.TrickPiles) == 0 {
		return nil
	}
	matched := make([]truco.TrickPile, 0, len(s.TrickPiles))
	for _, pile := range s.TrickPiles {
		if pile.Winner == playerID {
			matched = append(matched, pile)
		}
	}
	return matched
}

func (m UIModel) renderTrickPilesInline(playerID int) string {
	matched := m.matchedTrickPiles(playerID)
	if len(matched) == 0 {
		return ""
	}
	title := lipgloss.NewStyle().Foreground(lgYellow).Bold(true).Render(tr("trick_pile_label"))
	stacks := make([]string, 0, len(matched))
	for range matched {
		stacks = append(stacks, miniBackCompact.Render("◇◇"))
	}
	return title + " " + strings.Join(stacks, " ")
}

func (m UIModel) renderTrickPilesShort(playerID int, maxW int) string {
	matched := m.matchedTrickPiles(playerID)
	if len(matched) == 0 {
		return ""
	}
	short := fmt.Sprintf(tr("trick_pile_short_format"), len(matched))
	if lipgloss.Width(short) > maxW {
		short = fmt.Sprintf("M×%d", len(matched))
	}
	return lipgloss.NewStyle().Foreground(lgYellow).Bold(true).Render(clip(short, maxW))
}

func relativePosition(playerID, localPlayerID int, players []truco.Player) string {
	n := len(players)
	if n <= 0 {
		return "center"
	}
	playerIdx := playerIndexByID(players, playerID)
	localIdx := playerIndexByID(players, localPlayerID)
	if playerIdx == -1 || localIdx == -1 {
		playerIdx = playerID
		localIdx = localPlayerID
	}
	if playerIdx == localIdx {
		return "bottom"
	}
	dist := (playerIdx - localIdx + n) % n
	if n == 2 {
		if dist == 1 {
			return "top"
		}
		return "center"
	}
	switch dist {
	case 1:
		return "right"
	case 2:
		return "top"
	case 3:
		return "left"
	default:
		return "center"
	}
}

func animArrow(rel string) string {
	switch rel {
	case "left":
		return "→"
	case "right":
		return "←"
	case "top":
		return "↓"
	case "bottom":
		return "↑"
	default:
		return "→"
	}
}

func playerIndexByID(players []truco.Player, id int) int {
	for i := range players {
		if players[i].ID == id {
			return i
		}
	}
	return -1
}

func animSourcePosition(rel string) float64 {
	switch rel {
	case "left":
		return 0.1
	case "right":
		return 0.9
	case "top":
		return 0.5
	case "bottom":
		return 0.5
	default:
		return 0.5
	}
}

func playAnimationProgress(framesLeft int) float64 {
	total := float64(playAnimMaxFrames)
	if total <= 0 {
		return 1
	}
	progress := 1.0 - float64(framesLeft-1)/total
	if progress < 0 {
		return 0
	}
	if progress > 1 {
		return 1
	}
	return easeOutQuad(progress)
}

func easeOutQuad(t float64) float64 {
	return 1 - (1-t)*(1-t)
}

func lerp(from, to, t float64) float64 {
	return from + (to-from)*t
}

func (m UIModel) renderAlert(msg string) string {
	colors := []lipgloss.Color{lgRed, lipgloss.Color("208"), lgYellow, lipgloss.Color("208")}
	c := colors[m.uiFrame%len(colors)]
	return alertStyle.Foreground(c).Render(msg)
}

func cpuSpinnerFrame(frame int) string {
	frames := []string{"▶", "▷", "▹", "▸"}
	return frames[frame%len(frames)]
}

func overlayFadeColor(framesLeft int) lipgloss.Color {
	step := trickOverlayAnimFrames - framesLeft
	if step < 0 {
		step = 0
	}
	const fadeFrames = 3
	if step < fadeFrames {
		switch step {
		case 0:
			return lgGray
		case 1:
			return lipgloss.Color("248")
		default:
			return lgYellow
		}
	}
	if framesLeft <= fadeFrames {
		switch framesLeft {
		case 3:
			return lgYellow
		case 2:
			return lipgloss.Color("248")
		default:
			return lgGray
		}
	}
	return lgYellow
}

func trucoFlashPalette(framesLeft, frame int) (lipgloss.Color, lipgloss.Color, lipgloss.Color) {
	if framesLeft <= 0 {
		return lipgloss.Color("52"), lgYellow, lgRed
	}
	pulse := frame % 4
	switch pulse {
	case 0:
		return lipgloss.Color("52"), lgYellow, lgRed
	case 1:
		return lipgloss.Color("88"), lgWhite, lipgloss.Color("208")
	case 2:
		return lipgloss.Color("124"), lgWhite, lgYellow
	default:
		return lipgloss.Color("88"), lgYellow, lgRed
	}
}

func renderGhostCardForTier(tier cardVisualTier, flash bool) string {
	st := bigCardBlack.Foreground(lgDim)
	if flash {
		st = st.Foreground(lgGreen).Bold(true)
	}
	switch tier {
	case cardTierInline:
		return st.Render(" ·· ")
	case cardTierCompact:
		return st.Render("╭··╮\n╰──╯")
	case cardTierMedium:
		return st.Render(strings.Join([]string{
			"╭───╮",
			"│ · │",
			"╰───╯",
		}, "\n"))
	default:
		return st.Render(strings.Join([]string{
			"╭─────╮",
			"│··   │",
			"│  ·  │",
			"│   ··│",
			"╰─────╯",
		}, "\n"))
	}
}

func cardsRevealed(total, framesLeft int) int {
	if total <= 0 {
		return 0
	}
	if framesLeft <= 0 {
		return total
	}
	elapsed := dealAnimFrames - framesLeft + 1
	if elapsed < 1 {
		elapsed = 1
	}
	step := maxInt(1, dealAnimFrames/total)
	reveal := (elapsed + step - 1) / step
	if reveal < 1 {
		reveal = 1
	}
	if reveal > total {
		reveal = total
	}
	return reveal
}

func formatTrickHistory(results []int) string {
	if len(results) == 0 {
		return tr("table_trick_history_empty")
	}
	parts := make([]string, 0, 3)
	for i := 0; i < 3; i++ {
		if i >= len(results) {
			parts = append(parts, fmt.Sprintf("%s%d: ...", tr("table_trick_prefix"), i+1))
			continue
		}
		switch results[i] {
		case 0:
			parts = append(parts, fmt.Sprintf("%s%d: T1 ✓", tr("table_trick_prefix"), i+1))
		case 1:
			parts = append(parts, fmt.Sprintf("%s%d: T2 ✓", tr("table_trick_prefix"), i+1))
		default:
			parts = append(parts, fmt.Sprintf("%s%d: %s", tr("table_trick_prefix"), i+1, tr("table_tie_word")))
		}
	}
	return strings.Join(parts, " | ")
}

func scoreHistoryFromLogs(logs []string, n int) []string {
	if n <= 0 {
		return nil
	}
	markers := append(
		allTranslationsForKey("log_hand_ended_prefix"),
		allTranslationsForKey("log_match_ended_prefix")...,
	)
	events := make([]string, 0, n)
	for i := len(logs) - 1; i >= 0 && len(events) < n; i-- {
		line := logs[i]
		for _, marker := range markers {
			if strings.Contains(line, marker) {
				events = append(events, clip(line, 48))
				break
			}
		}
	}
	for i, j := 0, len(events)-1; i < j; i, j = i+1, j-1 {
		events[i], events[j] = events[j], events[i]
	}
	return events
}
