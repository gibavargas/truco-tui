package ui

import (
	"fmt"
	"os"
	"strings"

	"truco-tui/internal/truco"

	"github.com/charmbracelet/lipgloss"
)

const (
	ansiReset = "\x1b[0m"
)

type uiPalette struct {
	FeltEdge       lipgloss.Color
	FeltMiddle     lipgloss.Color
	FeltCenter     lipgloss.Color
	TextPrimary    lipgloss.Color
	TextMuted      lipgloss.Color
	TextDim        lipgloss.Color
	TextDanger     lipgloss.Color
	TextWarning    lipgloss.Color
	TextAccent     lipgloss.Color
	TextCardDark   lipgloss.Color
	TextCardRed    lipgloss.Color
	CardBackground lipgloss.Color
	FrameBorder    lipgloss.Color
	ScoreBarBG     lipgloss.Color
	ScoreChipBG    lipgloss.Color
	AccentChipBG   lipgloss.Color
	HelpBarBG      lipgloss.Color
	TabBarBG       lipgloss.Color
	TabActiveBG    lipgloss.Color
	TurnBadgeBG    lipgloss.Color
	TeamOne        lipgloss.Color
	TeamTwo        lipgloss.Color
	GridBorder     lipgloss.Color
}

var (
	darkPalette = uiPalette{
		FeltEdge:       lipgloss.Color("22"),
		FeltMiddle:     lipgloss.Color("23"),
		FeltCenter:     lipgloss.Color("23"),
		TextPrimary:    lipgloss.Color("230"),
		TextMuted:      lipgloss.Color("109"),
		TextDim:        lipgloss.Color("244"),
		TextDanger:     lipgloss.Color("203"),
		TextWarning:    lipgloss.Color("220"),
		TextAccent:     lipgloss.Color("221"),
		TextCardDark:   lipgloss.Color("236"),
		TextCardRed:    lipgloss.Color("160"),
		CardBackground: lipgloss.Color("230"),
		FrameBorder:    lipgloss.Color("94"),
		ScoreBarBG:     lipgloss.Color("235"),
		ScoreChipBG:    lipgloss.Color("23"),
		AccentChipBG:   lipgloss.Color("58"),
		HelpBarBG:      lipgloss.Color("236"),
		TabBarBG:       lipgloss.Color("237"),
		TabActiveBG:    lipgloss.Color("58"),
		TurnBadgeBG:    lipgloss.Color("136"),
		TeamOne:        lipgloss.Color("81"),
		TeamTwo:        lipgloss.Color("215"),
		GridBorder:     lipgloss.Color("94"),
	}
	lightPalette = uiPalette{
		FeltEdge:       lipgloss.Color("115"),
		FeltMiddle:     lipgloss.Color("108"),
		FeltCenter:     lipgloss.Color("107"),
		TextPrimary:    lipgloss.Color("236"),
		TextMuted:      lipgloss.Color("59"),
		TextDim:        lipgloss.Color("95"),
		TextDanger:     lipgloss.Color("124"),
		TextWarning:    lipgloss.Color("136"),
		TextAccent:     lipgloss.Color("94"),
		TextCardDark:   lipgloss.Color("236"),
		TextCardRed:    lipgloss.Color("124"),
		CardBackground: lipgloss.Color("230"),
		FrameBorder:    lipgloss.Color("95"),
		ScoreBarBG:     lipgloss.Color("187"),
		ScoreChipBG:    lipgloss.Color("151"),
		AccentChipBG:   lipgloss.Color("229"),
		HelpBarBG:      lipgloss.Color("188"),
		TabBarBG:       lipgloss.Color("187"),
		TabActiveBG:    lipgloss.Color("229"),
		TurnBadgeBG:    lipgloss.Color("222"),
		TeamOne:        lipgloss.Color("31"),
		TeamTwo:        lipgloss.Color("166"),
		GridBorder:     lipgloss.Color("101"),
	}
)

// ── Colour Palette ──────────────────────────────────────────────────────────
var (
	lgGreen  lipgloss.Color
	lgWhite  lipgloss.Color
	lgRed    lipgloss.Color
	lgBlack  lipgloss.Color
	lgYellow lipgloss.Color
	lgCyan   lipgloss.Color
	lgGray   lipgloss.Color
	lgPurple lipgloss.Color
	lgDim    lipgloss.Color

	cardRedColor lipgloss.Color
	teamOneColor lipgloss.Color
	teamTwoColor lipgloss.Color
)

// ── Reusable Styles ─────────────────────────────────────────────────────────
var (
	frameBorderStyle      lipgloss.Style
	bigCardBlack          lipgloss.Style
	miniBack              lipgloss.Style
	miniBackCompact       lipgloss.Style
	headerStyle             lipgloss.Style
	scoreStyle              lipgloss.Style
	chipStyle               lipgloss.Style
	chipAccentStyle         lipgloss.Style
	chipTeamOneStyle        lipgloss.Style
	chipTeamTwoStyle        lipgloss.Style
	helpStyle               lipgloss.Style
	tabBarStyle             lipgloss.Style
	tabActiveStyle          lipgloss.Style
	tabInactiveStyle        lipgloss.Style
	nameLabelStyle          lipgloss.Style
	nameTeamOneStyle        lipgloss.Style
	nameTeamTwoStyle        lipgloss.Style
	indexStyle              lipgloss.Style
	viraLabelStyle          lipgloss.Style
	roundLabelStyle         lipgloss.Style
	alertStyle              lipgloss.Style
	winnerStyle             lipgloss.Style
	playerBoxStyle          lipgloss.Style
	activePlayerBoxStyle    lipgloss.Style
	activeNameStyle       lipgloss.Style
	centerPanelStyle      lipgloss.Style
	turnBadgeStyle        lipgloss.Style
	leadingCardLabelStyle   lipgloss.Style
	keyHintStyle            lipgloss.Style
	keyHintKeyStyle         lipgloss.Style
	tableGridCellStyle      lipgloss.Style
)

var currentThemeKey string
var currentPalette uiPalette

func isNoColor() bool {
	return os.Getenv("NO_COLOR") != "" || os.Getenv("CLICOLOR") == "0"
}

func isReducedMotion() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("TRUCO_REDUCED_MOTION")))
	return v == "1" || v == "true" || v == "yes" || strings.TrimSpace(os.Getenv("TRUCO_PLAIN")) == "1"
}

func ensureThemeStyles() {
	themeKey := strings.ToLower(strings.TrimSpace(os.Getenv("TRUCO_THEME")))
	if themeKey == "" {
		themeKey = "dark"
	}
	if themeKey == currentThemeKey {
		return
	}
	currentThemeKey = themeKey
	p := darkPalette
	if themeKey == "light" {
		p = lightPalette
	}
	applyThemeStyles(p)
}

func applyThemeStyles(p uiPalette) {
	currentPalette = p
	lgGreen = p.FeltEdge
	lgWhite = p.TextPrimary
	lgRed = p.TextDanger
	lgBlack = p.TextCardDark
	lgYellow = p.TextWarning
	lgCyan = p.TextAccent
	lgGray = p.TextMuted
	lgPurple = p.FrameBorder
	lgDim = p.TextDim
	cardRedColor = p.TextCardRed

	feltEdgeColor = p.FeltEdge
	feltMiddleColor = p.FeltMiddle
	feltCenterColor = p.FeltCenter

	frameBorderStyle = lipgloss.NewStyle().Border(lipgloss.DoubleBorder()).BorderForeground(p.FrameBorder)
	bigCardBlack = lipgloss.NewStyle().Background(p.CardBackground).Foreground(p.TextCardDark).Bold(true)
	miniBack = lipgloss.NewStyle().
		Background(p.FeltMiddle).
		Foreground(p.TextAccent).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(p.TextAccent).
		BorderBackground(p.FeltMiddle).
		Width(4).
		Height(1).
		Align(lipgloss.Center, lipgloss.Center)
	miniBackCompact = lipgloss.NewStyle().Foreground(p.TextAccent).Bold(true)
	headerStyle = lipgloss.NewStyle().Background(p.FrameBorder).Foreground(p.TextPrimary).Bold(true).Padding(0, 2)
	scoreStyle = lipgloss.NewStyle().Background(p.ScoreBarBG).Foreground(p.TextPrimary).Padding(0, 1)
	chipStyle = lipgloss.NewStyle().Background(p.ScoreChipBG).Foreground(p.TextPrimary).Padding(0, 1).Bold(true)
	chipAccentStyle = chipStyle.Background(p.AccentChipBG).Foreground(p.TextAccent)
	chipTeamOneStyle = chipStyle.Foreground(p.TeamOne)
	chipTeamTwoStyle = chipStyle.Foreground(p.TeamTwo)
	teamOneColor = p.TeamOne
	teamTwoColor = p.TeamTwo
	helpStyle = lipgloss.NewStyle().Background(p.HelpBarBG).Foreground(p.TextDim).Padding(0, 1)
	tabBarStyle = lipgloss.NewStyle().Background(p.TabBarBG).Foreground(p.TextPrimary).Padding(0, 1)
	tabActiveStyle = lipgloss.NewStyle().Background(p.TabActiveBG).Foreground(p.TextWarning).Bold(true).Padding(0, 1)
	tabInactiveStyle = lipgloss.NewStyle().Foreground(p.TextDim).Padding(0, 1)
	nameLabelStyle = lipgloss.NewStyle().Foreground(p.TextPrimary).Bold(true)
	nameTeamOneStyle = nameLabelStyle.Foreground(p.TeamOne)
	nameTeamTwoStyle = nameLabelStyle.Foreground(p.TeamTwo)
	indexStyle = lipgloss.NewStyle().Foreground(p.TextWarning).Bold(true).Align(lipgloss.Center)
	viraLabelStyle = lipgloss.NewStyle().Foreground(p.TextAccent).Bold(true)
	roundLabelStyle = lipgloss.NewStyle().Foreground(p.TextWarning).Bold(true)
	alertStyle = lipgloss.NewStyle().Foreground(p.TextDanger).Bold(true)
	winnerStyle = lipgloss.NewStyle().Foreground(p.TextWarning).Bold(true)
	playerBoxStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(p.GridBorder).
		BorderBackground(p.FeltMiddle).
		Background(p.FeltMiddle).
		Padding(0, 1)
	activePlayerBoxStyle = playerBoxStyle.BorderForeground(p.TextWarning).Bold(true)
	activeNameStyle = lipgloss.NewStyle().Foreground(p.TextWarning).Bold(true)
	centerPanelStyle = lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(p.TextMuted).
		BorderBackground(p.FeltCenter).
		Background(p.FeltCenter).
		Padding(0, 1)
	turnBadgeStyle = lipgloss.NewStyle().Background(p.TurnBadgeBG).Foreground(p.TextWarning).Bold(true).Padding(0, 1)
	leadingCardLabelStyle = lipgloss.NewStyle().Foreground(p.TextWarning).Bold(true)
	keyHintStyle = lipgloss.NewStyle().Foreground(p.TextDim)
	keyHintKeyStyle = lipgloss.NewStyle().Foreground(p.TextAccent).Bold(true)
	tableGridCellStyle = lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(p.GridBorder).
		BorderBackground(p.FeltCenter).
		Background(p.FeltCenter).
		Padding(0, 1)
}

func init() {
	ensureThemeStyles()
}

// ═══════════════════════════════════════════════════════════════════════════════
// View
// ═══════════════════════════════════════════════════════════════════════════════

func (m UIModel) View() string {
	ensureThemeStyles()
	if m.width == 0 {
		return tr("ui_loading")
	}
	if m.width < minRenderWidth || m.height < minRenderHeight {
		title := tr("terminal_too_small_title")
		desc := fmt.Sprintf(tr("terminal_too_small_desc"), minRenderWidth, minRenderHeight, m.width, m.height)
		boxW := minInt(52, maxInt(12, m.width-2))
		warningBox := lipgloss.NewStyle().
			Border(lipgloss.DoubleBorder()).
			BorderForeground(lgRed).
			BorderBackground(lgBlack).
			Background(lgBlack).
			Width(boxW).
			Padding(0, 1).
			Align(lipgloss.Center).
			Render(fmt.Sprintf("%s\n\n%s", title, desc))
		return fitBlock(warningBox, maxInt(1, m.width), maxInt(1, m.height), lipgloss.Center, lipgloss.Center, lgBlack)
	}
	return m.renderTable()
}

func (m UIModel) renderHeader(w int) string {
	headerTitle := tr("header_title")
	if m.isMineiro() {
		headerTitle = tr("header_title_mineiro")
	}
	maxTitleW := maxInt(1, w-headerHorizontalPadding)
	return headerStyle.Width(w).Align(lipgloss.Center).Render(clip(headerTitle, maxTitleW))
}

func (m UIModel) renderTableArea(w int, lp layoutProfile, playersMap map[string]*truco.Player, turnID int, turnName string, localIdx int) string {
	innerW := w - 2
	if innerW < 1 {
		innerW = 1
	}

	if m.trucoFlashFrames > 0 {
		return m.renderTrucoOverlay(innerW, lp.tableBodyH)
	}
	if m.tableSweepFrames > 0 {
		return m.renderTrickSweepOverlay(innerW, lp.tableBodyH)
	}
	if m.trickOverlayMsg != "" {
		return m.renderTrickOverlay(innerW, lp.tableBodyH, m.trickOverlayMsg)
	}

	plans := tableRenderPlans()
	var topSection, centerSection, botSection string
	for i, plan := range plans {
		topSection = m.renderTopPlayer(playersMap["top"], turnID, innerW, plan)
		centerSection = m.renderMiddle(playersMap["left"], playersMap["right"], turnID, turnName, innerW, lp, plan)
		botSection = m.renderBottomPlayer(localIdx, turnID, innerW, plan)

		needH := blockHeight(topSection) + blockHeight(centerSection) + blockHeight(botSection)
		maxW := maxInt(blockWidth(topSection), maxInt(blockWidth(centerSection), blockWidth(botSection)))
		if (needH <= lp.tableBodyH && maxW <= innerW) || i == len(plans)-1 {
			break
		}
	}

	allocTopH, allocMidH, allocBotH := allocateVerticalZones(
		lp.tableBodyH,
		blockHeight(topSection),
		blockHeight(centerSection),
		blockHeight(botSection),
	)

	// Anchor the local player's hand to the bottom when it fits; if ever forced
	// to truncate, preserve the top of botSection where the hand cards live.
	botVAlign := lipgloss.Bottom
	if blockHeight(botSection) > allocBotH {
		botVAlign = lipgloss.Top
	}

	topBlock := fitBlock(topSection, innerW, allocTopH, lipgloss.Center, lipgloss.Center, feltEdgeColor)
	midBlock := fitBlock(centerSection, innerW, allocMidH, lipgloss.Center, lipgloss.Center, feltEdgeColor)
	botBlock := fitBlock(botSection, innerW, allocBotH, lipgloss.Center, botVAlign, feltEdgeColor)

	tableBody := lipgloss.JoinVertical(lipgloss.Center, topBlock, midBlock, botBlock)
	return frameBorderStyle.Render(tableBody)
}

func (m UIModel) renderFooter(w int, lp layoutProfile) (string, string, string) {
	tabBar := enforceBlockBackground(
		tabBarStyle.Width(w).Render(fitSingleLine(m.renderTabs(), maxInt(1, w-tabHorizontalPadding))),
		currentPalette.TabBarBG,
	)
	tabPanel := m.renderTabPanel(w, lp.panelLines)

	// ─── 4. Status / Help bar ───────────────────────────────────────────
	statusLine := fitSingleLine(m.renderStatusLine(maxInt(1, w-statusHorizontalPadding)), maxInt(1, w-statusHorizontalPadding))
	helpBar := enforceBlockBackground(
		helpStyle.Width(w).Render(statusLine),
		currentPalette.HelpBarBG,
	)
	return tabBar, tabPanel, helpBar
}

func (m UIModel) renderScoreAndRoleBars(w int, lp layoutProfile, turnName string) (string, string) {
	scoreTurnName := clip(turnName, defaultTurnNameMax)
	if lp.compact {
		scoreTurnName = clip(turnName, compactTurnNameMax)
	}

	t1Score := fmt.Sprintf("T1 %d/%d", m.snapshot.MatchPoints[0], matchTargetPoints)
	t2Score := fmt.Sprintf("T2 %d/%d", m.snapshot.MatchPoints[1], matchTargetPoints)
	stake := fmt.Sprintf("%s %d", tr("score_stake"), m.snapshot.CurrentHand.Stake)
	stakeLadder := fmt.Sprintf("%s %s", tr("score_stake_ladder"), m.stakeLadderLabelFor(m.snapshot.CurrentHand.Stake, m.snapshot.PendingRaiseTo))
	viraStr := suitSymbol(m.snapshot.CurrentHand.Vira)
	manilha := string(m.snapshot.CurrentHand.Manilha)
	roundInfo := fmt.Sprintf("R%d/3", m.snapshot.CurrentHand.Round)
	turnInfo := fmt.Sprintf("%s %s", tr("score_turn"), scoreTurnName)
	scoreInnerW := maxInt(1, w-scoreHorizontalPadding)
	// Mineiro has no vira/dynamic manilha: the trump chips show the
	// variant and the fixed manilhas instead.
	trumpChipCompact := chipStyle.Render("M " + manilha)
	trumpChips := []string{
		chipStyle.Render(tr("score_flip_prefix") + viraStr),
		chipStyle.Render(tr("score_trump_prefix") + manilha),
	}
	if m.isMineiro() {
		trumpChipCompact = chipStyle.Render(variantDisplayName(m.variant()))
		trumpChips = []string{
			chipStyle.Render(fmt.Sprintf(tr("variant_label_format"), variantDisplayName(m.variant()))),
			chipStyle.Render(tr("score_fixed_trumps_prefix") + strings.ReplaceAll(fixedManilhasLabel(), " > ", ">")),
		}
	}
	var scoreSegments []string
	if lp.compact {
		scoreSegments = []string{
			chipTeamOneStyle.Render(t1Score),
			chipStyle.Render("x"),
			chipTeamTwoStyle.Render(t2Score),
			chipAccentStyle.Render(stake),
			chipStyle.Render(stakeLadder),
			trumpChipCompact,
			chipAccentStyle.Render(turnInfo),
		}
	} else {
		scoreSegments = []string{
			chipTeamOneStyle.Render(t1Score),
			chipStyle.Render("x"),
			chipTeamTwoStyle.Render(t2Score),
			chipAccentStyle.Render(stake),
			chipStyle.Render(stakeLadder),
		}
		scoreSegments = append(scoreSegments, trumpChips...)
		scoreSegments = append(scoreSegments,
			chipStyle.Render(roundInfo),
			chipAccentStyle.Render(turnInfo),
		)
	}
	scoreLine := joinSegmentsWithinWidth(scoreInnerW, scoreSegments...)
	scoreBar := enforceBlockBackground(scoreStyle.Width(w).Render(scoreLine), currentPalette.ScoreBarBG)
	roleBar := enforceBlockBackground(
		helpStyle.Width(w).Render(
			fitSingleLine(m.renderRoleLane(maxInt(1, w-statusHorizontalPadding)), maxInt(1, w-statusHorizontalPadding)),
		),
		currentPalette.HelpBarBG,
	)
	return scoreBar, roleBar
}

// ── Main renderer ───────────────────────────────────────────────────────────

func (m UIModel) renderTable() string {
	lp := computeLayout(m.width, m.height)
	w := lp.w

	localIdx := 0
	if m.snapshot.CurrentPlayerIdx >= 0 {
		localIdx = m.snapshot.CurrentPlayerIdx
	}
	playersMap := getRelativePlayers(m.snapshot.Players, localIdx)
	turnID := m.snapshot.TurnPlayer
	turnName := safePlayerName(m.snapshot.Players, turnID)

	// ─── 1. Header ──────────────────────────────────────────────────────
	header := m.renderHeader(w)

	// ─── 2. Score bar ───────────────────────────────────────────────────
	scoreBar, roleBar := m.renderScoreAndRoleBars(w, lp, turnName)

	// ─── 3. Table area ──────────────────────────────────────────────────
	framedTable := m.renderTableArea(w, lp, playersMap, turnID, turnName, localIdx)

	tabBar, tabPanel, helpBar := m.renderFooter(w, lp)

	// ─── Assemble ───────────────────────────────────────────────────────
	return lipgloss.JoinVertical(lipgloss.Left,
		header,
		scoreBar,
		roleBar,
		framedTable,
		tabBar,
		tabPanel,
		helpBar,
	)
}

func (m UIModel) renderTrickOverlay(innerW, bodyH int, msg string) string {
	tone := overlayFadeColor(m.trickOverlayFrames)
	title := roundLabelStyle.Foreground(tone).Render(tr("overlay_trick_end_title"))
	info := winnerStyle.Foreground(tone).Render(msg)
	content := lipgloss.JoinVertical(lipgloss.Center, title, "", info)
	panel := fitBlock(content, innerW, bodyH, lipgloss.Center, lipgloss.Center, feltEdgeColor)
	frame := frameBorderStyle.BorderForeground(tone)
	return frame.Render(panel)
}

func (m UIModel) renderTrucoOverlay(innerW, bodyH int) string {
	bg, fg, border := trucoFlashPalette(m.trucoFlashFrames, m.uiFrame)
	pendingTo := m.pendingRaiseTarget()
	callLabel := strings.ToUpper(m.raiseLabel(pendingTo))
	raiseBy := safePlayerName(m.snapshot.Players, m.snapshot.CurrentHand.RaiseRequester)

	title := lipgloss.NewStyle().Foreground(fg).Bold(true).Render(fmt.Sprintf("%s! (%d)", callLabel, pendingTo))
	sub := lipgloss.NewStyle().Foreground(fg).Render(fmt.Sprintf(tr("overlay_truco_dispute_by_format"), tr("overlay_truco_dispute_title"), pendingTo, raiseBy))
	controls := m.renderTrucoDisputeControls(maxInt(16, innerW-4))

	rows := []string{title, sub}
	if bodyH >= 7 {
		rows = []string{title, "", sub, "", controls}
	} else {
		rows = append(rows, controls)
	}
	content := lipgloss.JoinVertical(lipgloss.Center, rows...)
	panel := fitBlock(content, innerW, bodyH, lipgloss.Center, lipgloss.Center, bg)
	frame := frameBorderStyle.BorderForeground(border)
	return frame.Render(panel)
}

func (m UIModel) renderTrickSweepOverlay(innerW, bodyH int) string {
	progress := float64(trickSweepAnimFrames-m.tableSweepFrames+1) / float64(trickSweepAnimFrames)
	if progress < 0 {
		progress = 0
	}
	if progress > 1 {
		progress = 1
	}

	localIdx := 0
	if m.snapshot.CurrentPlayerIdx >= 0 {
		localIdx = m.snapshot.CurrentPlayerIdx
	}
	localPlayerID := localIdx
	if localIdx >= 0 && localIdx < len(m.snapshot.Players) {
		localPlayerID = m.snapshot.Players[localIdx].ID
	}

	rel := "center"
	if m.snapshot.LastTrickWinner >= 0 {
		rel = relativePosition(m.snapshot.LastTrickWinner, localPlayerID, m.snapshot.Players)
	}

	cardBacks := strings.TrimSpace(strings.Repeat("▒▒  ", maxInt(2, m.snapshot.NumPlayers)))
	pileWidth := lipgloss.Width(cardBacks)
	startX := maxInt(0, (innerW-pileWidth)/2)
	targetX := startX
	switch rel {
	case "left":
		targetX = 0
	case "right":
		targetX = maxInt(0, innerW-pileWidth)
	}
	x := int(lerp(float64(startX), float64(targetX), progress) + 0.5)
	x = clampInt(x, 0, maxInt(0, innerW-pileWidth))

	startY := maxInt(1, bodyH/2)
	targetY := startY
	switch rel {
	case "top":
		targetY = 1
	case "bottom":
		targetY = maxInt(1, bodyH-2)
	}
	y := int(lerp(float64(startY), float64(targetY), progress) + 0.5)
	y = clampInt(y, 1, maxInt(1, bodyH-1))

	lines := make([]string, bodyH)
	for i := range lines {
		lines[i] = fitSingleLine("", innerW)
	}
	titleText := tr("overlay_collecting_trick")
	if m.snapshot.LastTrickWinner >= 0 {
		titleText = fmt.Sprintf(tr("overlay_collecting_trick_by_format"), safePlayerName(m.snapshot.Players, m.snapshot.LastTrickWinner))
	}
	lines[0] = fitSingleLine(lipgloss.NewStyle().Foreground(lgGray).Bold(true).Render(titleText), innerW)

	pile := lipgloss.NewStyle().Foreground(lgDim).Render(cardBacks)
	lines[y] = fitSingleLine(strings.Repeat(" ", x)+pile, innerW)

	panel := fitBlock(strings.Join(lines, "\n"), innerW, bodyH, lipgloss.Left, lipgloss.Top, feltEdgeColor)
	frame := frameBorderStyle.BorderForeground(lgDim)
	return frame.Render(panel)
}

func (m UIModel) renderTabs() string {
	tabs := []string{"mesa", "chat", "log"}
	tabLabels := map[string]string{
		"mesa": tr("tab_mesa"),
		"chat": tr("tab_chat"),
		"log":  tr("tab_log"),
	}
	rendered := make([]string, 0, len(tabs))
	for _, t := range tabs {
		label := strings.ToUpper(tabLabels[t])
		if t == m.activeTab {
			rendered = append(rendered, tabActiveStyle.Render("["+label+"]"))
		} else {
			rendered = append(rendered, tabInactiveStyle.Render(label))
		}
	}
	return tr("tabs_label") + strings.Join(rendered, " ")
}

func (m UIModel) renderTabPanel(w int, linesLimit int) string {
	panelBG := currentPalette.HelpBarBG
	panel := lipgloss.NewStyle().
		Background(panelBG).
		Foreground(lgWhite).
		Padding(0, 1).
		Width(w)
	contentW := maxInt(1, w-panelHorizontalPadding)

	var lines []string
	switch m.activeTab {
	case "chat":
		lines = m.buildChatPanelLines(linesLimit, contentW)
	case "log":
		lines = m.buildLogPanelLines(linesLimit)
	default:
		lines = m.buildTablePanelLines(linesLimit, contentW)
	}
	if linesLimit < 1 {
		linesLimit = 1
	}
	for len(lines) < linesLimit {
		lines = append(lines, "")
	}
	for i := range lines {
		if m.activeTab == "chat" && m.replacementKey != "" && strings.Contains(lines[i], m.replacementKey) {
			lines[i] = lipgloss.NewStyle().Width(contentW).Render(lines[i])
			continue
		}
		lines[i] = fitSingleLine(lines[i], contentW)
	}
	return enforceBlockBackground(panel.Render(strings.Join(lines[:linesLimit], "\n")), panelBG)
}

func (m UIModel) buildChatPanelLines(linesLimit, width int) []string {
	chatDesc := tr("panel_chat_desc_offline")
	if m.isOnline {
		chatDesc = tr("panel_chat_desc_online")
	}
	composer := chatDesc + " " + tr("panel_chat_message_prefix") + m.renderChatInputWithCursor()
	recentChats := tail(m.chatLog, 2)
	latestChat := lastLine(m.chatLog)
	if linesLimit <= 1 {
		if strings.TrimSpace(m.chatInput) != "" {
			return []string{composer}
		}
		if m.replacementKey != "" {
			return []string{m.replacementKey}
		}
		if latestChat != "" {
			return []string{strings.ToUpper(tr("tab_chat")) + ": " + styleEventLine(latestChat)}
		}
		return []string{chatDesc + " " + tr("panel_chat_hint")}
	}

	lines := []string{composer}
	secondLine := joinSegmentsWithinWidth(width, tr("panel_chat_hint"), m.chatCommandsHint())
	if strings.TrimSpace(m.chatInput) != "" {
		secondLine = m.chatCommandsHint()
	}
	lines = append(lines, secondLine)
	if m.replacementKey != "" {
		lines = append(lines, m.replacementKey)
	}
	for _, entry := range recentChats {
		lines = append(lines, styleEventLine(entry))
	}
	return lines
}

func (m UIModel) buildLogPanelLines(linesLimit int) []string {
	scoreEvents := scoreHistoryFromLogs(m.snapshot.Logs, 2)
	scoreLine := ""
	if len(scoreEvents) > 0 {
		scoreLine = tr("panel_recent_score_prefix") + strings.Join(scoreEvents, " | ")
	}
	latestErr := lastLine(m.errorLog)
	latestLog := lastLine(m.snapshot.Logs)

	if linesLimit <= 1 {
		return []string{firstNonEmpty(scoreLine, latestErr, latestLog, tr("panel_log_empty"))}
	}

	header := tr("panel_log_title")
	if scoreLine != "" {
		header += " " + scoreLine
	}
	lines := []string{header}
	if latestErr != "" {
		lines = append(lines, styleEventLine(tr("panel_error_log_title")+" "+latestErr))
	}
	if latestLog != "" {
		lines = append(lines, styleEventLine(latestLog))
	}
	if len(lines) == 1 {
		lines = append(lines, tr("panel_log_empty"))
	}
	return lines
}

func (m UIModel) buildTablePanelLines(linesLimit, width int) []string {
	wins := m.snapshot.CurrentHand.TrickWins
	summary := fmt.Sprintf("%s: %s T1 %d x %d T2 | %s %d | %s %d",
		tr("panel_table_label"),
		tr("panel_tricks_label"),
		wins[0],
		wins[1],
		tr("panel_round_label"),
		m.snapshot.CurrentHand.Round,
		tr("panel_stake_label"),
		m.snapshot.CurrentHand.Stake,
	)
	history := tr("panel_history_prefix") + formatTrickHistory(m.snapshot.CurrentHand.TrickResults)
	trumpLine := fmt.Sprintf("%s %s | %s %s",
		tr("panel_trump_label"),
		m.snapshot.CurrentHand.Manilha,
		tr("panel_flip_label"),
		suitSymbol(m.snapshot.CurrentHand.Vira),
	)
	if m.isMineiro() {
		trumpLine = fmt.Sprintf("%s %s | %s %s",
			tr("panel_fixed_trumps_label"),
			fixedManilhasLabel(),
			tr("panel_variant_label"),
			variantDisplayName(m.variant()),
		)
	}
	if m.snapshot.PendingRaiseFor != -1 {
		raiseBy := safePlayerName(m.snapshot.Players, m.snapshot.CurrentHand.RaiseRequester)
		history = fmt.Sprintf(tr("panel_raise_pending_format"), strings.ToUpper(m.raiseLabel(m.snapshot.PendingRaiseTo)), m.snapshot.PendingRaiseTo, raiseBy)
	}

	actionSummary := m.panelActionSummary(width)
	if linesLimit <= 1 {
		return []string{joinSegmentsWithinWidth(width, actionSummary, summary)}
	}
	lines := []string{summary, actionSummary}
	if history != "" {
		lines = append(lines, history)
	} else {
		lines = append(lines, trumpLine)
	}
	return lines
}

func lastLine(items []string) string {
	if len(items) == 0 {
		return ""
	}
	return items[len(items)-1]
}

func styleEventLine(line string) string {
	trimmed := strings.TrimSpace(strings.ToLower(line))
	errPrefix := strings.TrimSpace(strings.ToLower(tr("error_prefix")))
	switch {
	case strings.HasPrefix(trimmed, "[system]"):
		return keyHintStyle.Render(line)
	case errPrefix != "" && strings.HasPrefix(trimmed, errPrefix):
		return alertStyle.Render(line)
	default:
		return line
	}
}

// ── Sections ────────────────────────────────────────────────────────────────

func (m UIModel) renderTopPlayer(p *truco.Player, turnID int, availW int, plan tableRenderPlan) string {
	if p == nil {
		return ""
	}
	visibleCards := len(p.Hand)
	if m.dealFrames > 0 {
		visibleCards = cardsRevealed(visibleCards, m.dealFrames)
	}
	return m.renderOpponentPlayer(p, turnID, availW, plan.topBoxed, plan.topShowRole, plan.topHand, false, "top", visibleCards)
}

func (m UIModel) renderMiddle(left, right *truco.Player, turnID int, turnName string, w int, lp layoutProfile, plan tableRenderPlan) string {
	hasSides := left != nil || right != nil
	sideW, centerW := computeMiddleColumnWidths(w, hasSides, lp)

	if !hasSides {
		return m.renderCenter(centerW, turnName, plan)
	}

	leftBlock := m.renderSidePlayer(left, turnID, sideW, plan, "left")
	rightBlock := m.renderSidePlayer(right, turnID, sideW, plan, "right")
	centerBlock := m.renderCenter(centerW, turnName, plan)

	rowH := maxInt(1, maxInt(blockHeight(leftBlock), maxInt(blockHeight(centerBlock), blockHeight(rightBlock))))
	leftCell := fitBlock(leftBlock, sideW, rowH, lipgloss.Center, lipgloss.Center, feltEdgeColor)
	centerCell := fitBlock(centerBlock, centerW, rowH, lipgloss.Center, lipgloss.Center, feltEdgeColor)
	rightCell := fitBlock(rightBlock, sideW, rowH, lipgloss.Center, lipgloss.Center, feltEdgeColor)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftCell, centerCell, rightCell)
}

func (m UIModel) renderSidePlayer(p *truco.Player, turnID, availW int, plan tableRenderPlan, side string) string {
	if p == nil {
		return ""
	}
	visibleCards := len(p.Hand)
	if m.dealFrames > 0 {
		visibleCards = cardsRevealed(visibleCards, m.dealFrames)
	}
	return m.renderOpponentPlayer(p, turnID, availW, plan.sideBoxed, plan.sideShowRole, plan.sideHand, plan.sideVertical, side, visibleCards)
}

func turnMarkerForPosition(pos string) string {
	switch pos {
	case "top":
		return "▼"
	case "bottom":
		return "▲"
	case "left":
		return "▶"
	case "right":
		return "◀"
	default:
		return "▶"
	}
}

func (m UIModel) renderOpponentPlayer(
	p *truco.Player,
	turnID int,
	availW int,
	boxed bool,
	showRole bool,
	handStyle miniHandStyle,
	verticalHand bool,
	pos string,
	visibleCards int,
) string {
	if p == nil {
		return ""
	}
	if boxed && availW < 10 {
		boxed = false
	}
	boxChrome := 0
	if boxed {
		boxChrome = 4
	}
	maxContentW := maxInt(4, availW-boxChrome)

	nameCap := defaultPlayerNameMax
	if pos == "left" || pos == "right" {
		nameCap = minInt(nameCap, maxContentW)
	} else {
		nameCap = minInt(nameCap, maxContentW)
	}

	labelStyle := teamNameStyleForTeam(p.Team)
	boxStyle := playerBoxStyle
	var nameText string
	if p.ID == turnID {
		marker := turnMarkerForPosition(pos)
		turnSuffix := " (" + tr("ui_turn_short") + ")"
		reserved := lipgloss.Width(marker) + 1 + lipgloss.Width(turnSuffix)
		if maxContentW > reserved+3 {
			clipped := fitPlayerNameTag(*p, minInt(nameCap, maxContentW-reserved))
			nameText = fmt.Sprintf("%s %s%s", marker, clipped, turnSuffix)
		} else {
			clipped := fitPlayerNameTag(*p, maxInt(2, maxContentW-lipgloss.Width(marker)-1))
			nameText = fmt.Sprintf("%s %s", marker, clipped)
		}
		labelStyle = activeNameStyle.Foreground(teamColorForTeam(p.Team))
		boxStyle = activePlayerBoxStyle
	} else {
		nameText = fitPlayerNameTag(*p, minInt(nameCap, maxContentW))
	}
	label := labelStyle.Render(nameText)

	localIdx := m.localPlayerIdx
	if m.snapshot.CurrentPlayerIdx >= 0 {
		localIdx = m.snapshot.CurrentPlayerIdx
	}
	roleInfo := deriveSeatRoles(m.snapshot, localIdx, m.isOnline, m.hostSeat)[p.ID]
	roleText := strings.Join(m.roleBadgeLabels(roleInfo), " · ")
	pileInline := m.renderTrickPilesInline(p.ID)

	revealPartnerCards := pos == "top" &&
		m.snapshot.NumPlayers == 4 &&
		m.snapshot.CurrentHand.IsMaoDeOnze &&
		!m.snapshot.CurrentHand.IsMaoDeFerro &&
		len(p.Hand) > 0 &&
		p.Hand[0].Rank != ""
	var hand string
	if revealPartnerCards {
		tier := cardTierInline
		if handStyle == miniHandBoxed && maxContentW >= 18 {
			tier = cardTierCompact
		}
		revealed := make([]string, 0, len(p.Hand))
		limit := minInt(visibleCards, len(p.Hand))
		for i := 0; i < limit; i++ {
			c := p.Hand[i]
			if c.Rank != "" && c.Suit != "" {
				revealed = append(revealed, renderCardForTier(c, false, tier))
			}
		}
		hand = joinHorizontalWithSpacer(lipgloss.Center, " ", revealed...)
	} else {
		hand = renderMiniHandStyled(visibleCards, handStyle, verticalHand, maxContentW)
	}

	rows := []string{label}
	if showRole && roleText != "" {
		if pileInline != "" && lipgloss.Width(roleText)+3+lipgloss.Width(pileInline) <= maxContentW {
			rows = append(rows, keyHintStyle.Render(roleText)+" · "+pileInline)
			pileInline = ""
		} else {
			rows = append(rows, keyHintStyle.Render(clip(roleText, maxContentW)))
		}
	}
	if hand != "" {
		rows = append(rows, hand)
	}
	if pileInline != "" {
		if lipgloss.Width(pileInline) > maxContentW {
			pileInline = m.renderTrickPilesShort(p.ID, maxContentW)
		}
		if pileInline != "" {
			rows = append(rows, pileInline)
		}
	}

	body := lipgloss.JoinVertical(lipgloss.Center, rows...)
	if boxed {
		return renderBoxWithBG(boxStyle, body, feltMiddleColor)
	}
	return body
}

func (m UIModel) renderCenter(availW int, turnName string, plan tableRenderPlan) string {
	tier := plan.centerCardTier
	outerBox := plan.centerOuterBox
	innerGrid := plan.centerInnerGrid

	for {
		rendered := m.buildCenterPanel(availW, turnName, tier, outerBox, innerGrid)
		if blockWidth(rendered) <= availW {
			return rendered
		}
		if innerGrid {
			innerGrid = false
			continue
		}
		if nextTier, ok := stepDownCardTier(tier); ok {
			tier = nextTier
			continue
		}
		if outerBox {
			outerBox = false
			continue
		}
		return rendered
	}
}

func (m UIModel) buildCenterPanel(availW int, turnName string, tier cardVisualTier, outerBox bool, innerGrid bool) string {
	s := m.snapshot

	boxChrome := 0
	if outerBox {
		boxChrome = 4
	}
	contentW := maxInt(10, availW-boxChrome)

	turnCap := defaultTurnNameMax
	if tier >= cardTierCompact {
		turnCap = compactTurnNameMax
	}
	badgeName := clip(turnName, turnCap)
	turnBadgeText := tr("turn_badge_prefix") + badgeName
	if s.TurnPlayer >= 0 && s.TurnPlayer < len(s.Players) && s.Players[s.TurnPlayer].CPU && !s.MatchFinished && s.PendingRaiseFor == -1 {
		turnBadgeText = fmt.Sprintf("%s %s", turnBadgeText, cpuSpinnerFrame(m.uiFrame))
	}
	turnBadgeText = clip(turnBadgeText, maxInt(6, contentW-2))
	tbStyle := turnBadgeStyle
	if tier >= cardTierCompact {
		tbStyle = turnBadgeStyle.Padding(0, 0)
	}
	turnBadge := tbStyle.Render(turnBadgeText)

	// Vira & played cards
	leading := leadingCardIndexesForVariant(snapshotVariant(s), s.CurrentHand.RoundCards, s.CurrentHand.Manilha)
	gap := centerGapForTier(tier)
	cardGap := cardGapForTier(tier)
	playedNameMax := playedNameMaxForTier(tier)

	var content string
	if tier == cardTierInline {
		viraChip := m.trumpChipInline()
		if len(s.CurrentHand.RoundCards) == 0 {
			emptyMsg := lipgloss.NewStyle().Foreground(lgGray).Render(tr("table_empty"))
			content = viraChip + "  " + emptyMsg
		} else {
			parts := []string{viraChip}
			for i, pc := range s.CurrentHand.RoundCards {
				pName := clip(safePlayerName(s.Players, pc.PlayerID), 5)
				prefix := lipgloss.NewStyle().Foreground(lgDim).Render(pName + ":")
				if leading[i] {
					prefix = leadingCardLabelStyle.Render("★" + pName + ":")
				}
				card := renderCardForTier(pc.Card, leading[i], cardTierInline)
				if pc.FaceDown {
					card = renderCardBackForTier(cardTierInline)
				}
				parts = append(parts, prefix+card)
			}
			content = strings.Join(parts, " ")
		}
	} else {
		viraBlock := m.trumpBlock(tier)

		var playedCards []string
		for i, pc := range s.CurrentHand.RoundCards {
			pName := clip(safePlayerName(s.Players, pc.PlayerID), playedNameMax)
			label := lipgloss.NewStyle().Foreground(lgDim).Render(pName)
			card := renderCardForTier(pc.Card, leading[i], tier)
			if pc.FaceDown {
				card = renderCardBackForTier(tier)
			}
			if leading[i] {
				label = leadingCardLabelStyle.Render("★ " + pName)
			}
			cardBlock := lipgloss.JoinVertical(lipgloss.Center, label, card)
			if m.playAnimFrames > 0 && i == m.playAnimCardIndex {
				cardBlock = lipgloss.NewStyle().Bold(true).Render(cardBlock)
			}
			playedCards = append(playedCards, cardBlock)
		}

		if len(playedCards) == 0 {
			emptyMsg := lipgloss.NewStyle().Foreground(lgGray).Render(tr("table_empty"))
			if innerGrid {
				viraCell := renderBoxWithBG(tableGridCellStyle, viraBlock, feltCenterColor)
				playedCell := renderBoxWithBG(tableGridCellStyle, emptyMsg, feltCenterColor)
				content = lipgloss.JoinHorizontal(lipgloss.Center, viraCell, " ", playedCell)
			} else {
				content = lipgloss.JoinHorizontal(lipgloss.Center, viraBlock, gap, emptyMsg)
			}
		} else {
			played := joinHorizontalWithSpacer(lipgloss.Top, cardGap, playedCards...)
			if innerGrid {
				viraCell := renderBoxWithBG(tableGridCellStyle, viraBlock, feltCenterColor)
				playedCell := renderBoxWithBG(tableGridCellStyle, played, feltCenterColor)
				content = lipgloss.JoinHorizontal(lipgloss.Top, viraCell, " ", playedCell)
			} else {
				content = lipgloss.JoinHorizontal(lipgloss.Top, viraBlock, gap, played)
			}
		}
	}

	rows := []string{turnBadge}
	if s.CurrentHand.MaoDeOnzePending && !s.MatchFinished {
		disputeHead := alertStyle.Render(clip(
			m.centerSpecialHandLabel(s.CurrentHand.MaoDeOnzeTeam+1),
			contentW,
		))
		controls := m.renderTrucoDisputeControls(contentW)
		if tier <= cardTierMedium && contentW >= 32 {
			rows = append(rows, disputeHead, controls)
		} else {
			rows = append(rows, controls)
		}
	} else if s.CurrentHand.IsMaoDeFerro && !s.MatchFinished {
		rows = append(rows, alertStyle.Render(clip(m.centerFerroLabel(), contentW)))
	} else if s.PendingRaiseFor != -1 && !s.MatchFinished {
		pendingTo := m.pendingRaiseTarget()
		raiseBy := safePlayerName(s.Players, s.CurrentHand.RaiseRequester)
		disputeHead := alertStyle.Render(clip(
			fmt.Sprintf("⚠ %s (%d) · %s", strings.ToUpper(m.raiseLabel(pendingTo)), pendingTo, raiseBy),
			contentW,
		))
		controls := m.renderTrucoDisputeControls(contentW)
		if tier <= cardTierMedium && contentW >= 32 {
			rows = append(rows, disputeHead, controls)
		} else {
			rows = append(rows, controls)
		}
	}
	if m.dealFrames > 0 {
		rows = append(rows, lipgloss.NewStyle().Foreground(lgCyan).Render(clip(tr("table_shuffling_dealing"), contentW)))
	}
	if flight := m.renderCompactFlightRow(minInt(contentW, maxInt(blockWidth(content), 24))); flight != "" {
		rows = append(rows, flight)
	}
	rows = append(rows, content)

	panel := lipgloss.JoinVertical(lipgloss.Center, rows...)
	if outerBox {
		return renderBoxWithBG(centerPanelStyle, panel, feltCenterColor)
	}
	return panel
}

func (m UIModel) renderBottomPlayer(localIdx int, turnID int, availW int, plan tableRenderPlan) string {
	if len(m.snapshot.Players) == 0 {
		return ""
	}
	if localIdx < 0 || localIdx >= len(m.snapshot.Players) {
		localIdx = 0
	}
	me := m.snapshot.Players[localIdx]

	boxed := plan.botBoxed
	if boxed && availW < 14 {
		boxed = false
	}
	boxChrome := 0
	if boxed {
		boxChrome = 4
	}
	maxContentW := maxInt(8, availW-boxChrome)

	hand := me.Hand
	if m.dealFrames > 0 {
		reveal := cardsRevealed(len(hand), m.dealFrames)
		if reveal < len(hand) {
			hand = hand[:reveal]
		}
	}

	tier := plan.botCardTier
	var handBlock string
	for {
		handBlock = m.renderLocalHandBlock(hand, tier)
		if blockWidth(handBlock) <= maxContentW {
			break
		}
		nextTier, ok := stepDownCardTier(tier)
		if !ok {
			break
		}
		tier = nextTier
	}

	// Name with turn indicator
	nameCap := defaultBottomNameMax
	if tier >= cardTierCompact {
		nameCap = compactBottomNameMax
	}
	youSuffix := " (" + tr("ui_you_label") + ")"
	boxStyle := playerBoxStyle
	nameStyle := teamNameStyleForTeam(me.Team)
	var nameText string
	if turnID == me.ID {
		marker := turnMarkerForPosition("bottom")
		turnSuffix := " (" + tr("ui_turn_short") + ")"
		reserved := lipgloss.Width(marker) + 1 + lipgloss.Width(youSuffix) + lipgloss.Width(turnSuffix)
		clipped := fitPlayerNameTag(me, maxInt(4, minInt(nameCap, maxContentW-reserved)))
		nameText = fmt.Sprintf("%s %s%s%s", marker, clipped, youSuffix, turnSuffix)
		nameStyle = activeNameStyle.Foreground(teamColorForTeam(me.Team))
		boxStyle = activePlayerBoxStyle
	} else {
		reserved := lipgloss.Width(youSuffix)
		clipped := fitPlayerNameTag(me, maxInt(4, minInt(nameCap, maxContentW-reserved)))
		nameText = clipped + youSuffix
	}
	nameLabel := nameStyle.Render(clip(nameText, maxContentW))

	roleText := strings.Join(m.roleBadgeLabels(deriveSeatRoles(m.snapshot, localIdx, m.isOnline, m.hostSeat)[me.ID]), " · ")
	pileInline := ""
	if plan.botShowPile {
		pileInline = m.renderTrickPilesInline(me.ID)
	}

	rows := []string{handBlock}
	if plan.botShowRole && roleText != "" {
		rows = append(rows, nameLabel)
		if pileInline != "" && lipgloss.Width(roleText)+3+lipgloss.Width(pileInline) <= maxContentW {
			rows = append(rows, keyHintStyle.Render(roleText)+" · "+pileInline)
			pileInline = ""
		} else {
			rows = append(rows, keyHintStyle.Render(clip(roleText, maxContentW)))
			if pileInline != "" {
				rows = append(rows, m.fitPileInline(me.ID, pileInline, maxContentW))
				pileInline = ""
			}
		}
	} else {
		if pileInline != "" && lipgloss.Width(nameLabel)+3+lipgloss.Width(pileInline) <= maxContentW {
			rows = append(rows, nameLabel+" · "+pileInline)
			pileInline = ""
		} else {
			rows = append(rows, nameLabel)
			if pileInline != "" {
				rows = append(rows, m.fitPileInline(me.ID, pileInline, maxContentW))
				pileInline = ""
			}
		}
	}

	body := lipgloss.JoinVertical(lipgloss.Center, rows...)
	if boxed {
		return renderBoxWithBG(boxStyle, body, feltMiddleColor)
	}
	return body
}

func (m UIModel) fitPileInline(playerID int, pileInline string, maxW int) string {
	if lipgloss.Width(pileInline) <= maxW {
		return pileInline
	}
	return m.renderTrickPilesShort(playerID, maxW)
}

func (m UIModel) renderLocalHandBlock(hand []truco.Card, tier cardVisualTier) string {
	ghostActive := m.ghostFrames > 0 && m.ghostCardSlot >= 0
	totalSlots := len(hand)
	if ghostActive {
		totalSlots++
	}
	if totalSlots == 0 {
		return lipgloss.NewStyle().Foreground(lgGray).Render(tr("table_no_cards"))
	}

	if tier == cardTierInline {
		var pills []string
		playableIdx := 1
		for slot := 0; slot < totalSlots; slot++ {
			if ghostActive && slot == m.ghostCardSlot {
				flash := m.inputFlashFrames > 0 && m.inputFlashSlot == m.ghostCardSlot
				pills = append(pills, renderGhostCardForTier(cardTierInline, flash))
				continue
			}
			handIdx := slot
			if ghostActive && slot > m.ghostCardSlot {
				handIdx--
			}
			if handIdx < 0 || handIdx >= len(hand) {
				continue
			}
			idx := indexStyle.Render(fmt.Sprintf("[%d]", playableIdx))
			card := renderCardForTier(hand[handIdx], false, cardTierInline)
			pills = append(pills, idx+" "+card)
			playableIdx++
		}
		return strings.Join(pills, "  ")
	}

	idxWidth := cardIndexWidthForTier(tier)
	gap := cardGapForTier(tier)
	slots := make([]string, 0, totalSlots)
	playableIdx := 1
	for slot := 0; slot < totalSlots; slot++ {
		if ghostActive && slot == m.ghostCardSlot {
			flash := m.inputFlashFrames > 0 && m.inputFlashSlot == m.ghostCardSlot
			card := renderGhostCardForTier(tier, flash)
			idx := indexStyle.Width(idxWidth).Render(" ")
			slots = append(slots, lipgloss.JoinVertical(lipgloss.Center, card, idx))
			continue
		}
		handIdx := slot
		if ghostActive && slot > m.ghostCardSlot {
			handIdx--
		}
		if handIdx < 0 || handIdx >= len(hand) {
			continue
		}
		card := renderCardForTier(hand[handIdx], false, tier)
		idx := indexStyle.Width(idxWidth).Render(fmt.Sprintf("[%d]", playableIdx))
		slots = append(slots, lipgloss.JoinVertical(lipgloss.Center, card, idx))
		playableIdx++
	}
	return joinHorizontalWithSpacer(lipgloss.Top, gap, slots...)
}

func cardIndexWidthForTier(tier cardVisualTier) int {
	switch tier {
	case cardTierFull:
		return defaultCardIndexWidth
	case cardTierMedium:
		return mediumCardIndexWidth
	default:
		return compactCardIndexWidth
	}
}

func cardGapForTier(tier cardVisualTier) string {
	switch tier {
	case cardTierFull:
		return defaultCardGap
	case cardTierMedium:
		return mediumCardGap
	default:
		return compactCardGap
	}
}

func centerGapForTier(tier cardVisualTier) string {
	switch tier {
	case cardTierFull:
		return defaultGap
	case cardTierMedium:
		return mediumGap
	default:
		return compactGap
	}
}

func playedNameMaxForTier(tier cardVisualTier) int {
	switch tier {
	case cardTierFull:
		return defaultPlayedNameMax
	case cardTierMedium:
		return mediumPlayedNameMax
	default:
		return compactPlayedNameMax
	}
}

// ── Cards ───────────────────────────────────────────────────────────────────

func renderCardForTier(c truco.Card, leading bool, tier cardVisualTier) string {
	if c.Rank == "" {
		return renderCardBackForTier(tier)
	}
	sym := cardSuitGlyph(c.Suit)
	rank := string(c.Rank)
	fg := lgBlack
	if c.Suit == "Ouros" || c.Suit == "Copas" {
		fg = cardRedColor
	}

	style := bigCardBlack.Foreground(fg)
	if leading {
		style = style.Bold(true)
	}

	switch tier {
	case cardTierInline:
		if leading {
			return style.Render(fmt.Sprintf("[%s%s]", rank, sym))
		}
		return style.Render(fmt.Sprintf(" %s%s ", rank, sym))

	case cardTierCompact:
		if leading {
			return style.Render(fmt.Sprintf("╔%s%s╗\n╚══╝", rank, sym))
		}
		return style.Render(fmt.Sprintf("╭%s%s╮\n╰──╯", rank, sym))

	case cardTierMedium:
		if leading {
			lines := []string{
				"╔═══╗",
				fmt.Sprintf("║%s %s║", rank, sym),
				"╚═══╝",
			}
			return style.Render(strings.Join(lines, "\n"))
		}
		lines := []string{
			"╭───╮",
			fmt.Sprintf("│%s %s│", rank, sym),
			"╰───╯",
		}
		return style.Render(strings.Join(lines, "\n"))

	default:
		topLeft := rank + sym
		botRight := sym + rank
		if leading {
			lines := []string{
				"╔═════╗",
				fmt.Sprintf("║%-2s   ║", topLeft),
				fmt.Sprintf("║  %s  ║", sym),
				fmt.Sprintf("║   %-2s║", botRight),
				"╚═════╝",
			}
			return style.Render(strings.Join(lines, "\n"))
		}
		lines := []string{
			"╭─────╮",
			fmt.Sprintf("│%-2s   │", topLeft),
			fmt.Sprintf("│  %s  │", sym),
			fmt.Sprintf("│   %-2s│", botRight),
			"╰─────╯",
		}
		return style.Render(strings.Join(lines, "\n"))
	}
}

func renderCardBackForTier(tier cardVisualTier) string {
	style := bigCardBlack.Foreground(lgGray).Background(lgPurple)
	switch tier {
	case cardTierInline:
		return style.Render(" ◇◇ ")
	case cardTierCompact:
		return style.Render("╭◇◇╮\n╰──╯")
	case cardTierMedium:
		return style.Render(strings.Join([]string{
			"╭───╮",
			"│◇╳◇│",
			"╰───╯",
		}, "\n"))
	default:
		return style.Render(strings.Join([]string{
			"╭─────╮",
			"│◇ ╳ ◇│",
			"│ ╳◇╳ │",
			"│◇ ╳ ◇│",
			"╰─────╯",
		}, "\n"))
	}
}

func renderMiniHandStyled(n int, style miniHandStyle, vertical bool, maxW int) string {
	if n <= 0 {
		return ""
	}
	if style == miniHandCount {
		return miniBackCompact.Render(fmt.Sprintf("◇×%d", n))
	}
	if style == miniHandBoxed && !vertical && n*6 > maxW {
		style = miniHandCompact
	}
	if style == miniHandBoxed && maxW < 6 {
		style = miniHandCompact
	}
	if style == miniHandCompact && !vertical && n*3-1 > maxW {
		return miniBackCompact.Render(fmt.Sprintf("◇×%d", n))
	}

	if vertical {
		if style == miniHandBoxed {
			return renderMiniHandVertical(n, false)
		}
		return renderMiniHandVertical(n, true)
	}
	if style == miniHandBoxed {
		return renderMiniHand(n, false)
	}
	return renderMiniHand(n, true)
}

// renderMiniHand renders N compact card‑backs horizontally (for top opponent).
func renderMiniHand(n int, compact bool) string {
	if n <= 0 {
		return ""
	}
	cardStyle := miniBack
	gap := ""
	if compact {
		cardStyle = miniBackCompact
		gap = " "
	}
	var cards []string
	for i := 0; i < n; i++ {
		cards = append(cards, cardStyle.Render("◇◇"))
	}
	if gap != "" {
		return joinHorizontalWithSpacer(lipgloss.Center, gap, cards...)
	}
	return lipgloss.JoinHorizontal(lipgloss.Center, cards...)
}

// renderMiniHandVertical renders N compact card‑backs stacked vertically (for side opponents).
func renderMiniHandVertical(n int, compact bool) string {
	if n <= 0 {
		return ""
	}
	cardStyle := miniBack
	if compact {
		cardStyle = miniBackCompact
	}
	var cards []string
	for i := 0; i < n; i++ {
		cards = append(cards, cardStyle.Render("◇◇"))
	}
	return lipgloss.JoinVertical(lipgloss.Center, cards...)
}

func suitSymbol(c truco.Card) string {
	sym := cardSuitGlyph(c.Suit)
	return fmt.Sprintf("%s%s", string(c.Rank), sym)
}

func cardSuitGlyph(suit truco.Suit) string {
	switch suit {
	case "Ouros":
		return "♦"
	case "Copas":
		return "♥"
	case "Espadas":
		return "♠"
	case "Paus":
		return "♣"
	default:
		return "?"
	}
}

func playerNameTag(p truco.Player) string {
	tag := fmt.Sprintf("%s [T%d]", p.Name, p.Team+1)
	if p.CPU && p.ProvisionalCPU {
		return tag + " [CPU*]"
	}
	if p.CPU {
		return tag + " [CPU]"
	}
	return tag
}

// fitPlayerNameTag progressively drops secondary tags ([CPU], [T1]) before
// ellipsizing the player's actual name in narrow side seats.
func fitPlayerNameTag(p truco.Player, maxW int) string {
	if maxW <= 0 {
		return ""
	}
	full := playerNameTag(p)
	if lipgloss.Width(full) <= maxW {
		return full
	}
	withTeam := fmt.Sprintf("%s [T%d]", p.Name, p.Team+1)
	if lipgloss.Width(withTeam) <= maxW {
		return withTeam
	}
	return clip(p.Name, maxW)
}

func teamColorForTeam(team int) lipgloss.Color {
	if team%2 == 0 {
		return teamOneColor
	}
	return teamTwoColor
}

func teamNameStyleForTeam(team int) lipgloss.Style {
	if team%2 == 0 {
		return nameTeamOneStyle
	}
	return nameTeamTwoStyle
}

func safePlayerName(players []truco.Player, id int) string {
	if id >= 0 && id < len(players) {
		return players[id].Name
	}
	return "?"
}

// trumpChipInline is the compact trump indicator in the table center:
// the vira card in paulista, the fixed manilhas in mineiro (no vira).
func (m UIModel) trumpChipInline() string {
	if m.isMineiro() {
		return viraLabelStyle.Render(tr("panel_fixed_trumps_label")+":") + " " +
			strings.ReplaceAll(fixedManilhasLabel(), " > ", ">")
	}
	return viraLabelStyle.Render(tr("score_flip_label")+":") + " " +
		renderCardForTier(m.snapshot.CurrentHand.Vira, false, cardTierInline)
}

// trumpBlock is the table-center trump block: vira label + card in
// paulista; fixed-manilha label + ranked list in mineiro.
func (m UIModel) trumpBlock(tier cardVisualTier) string {
	if m.isMineiro() {
		label := viraLabelStyle.Render(tr("panel_fixed_trumps_label"))
		manilhas := truco.MineiroManilhas()
		top := suitSymbol(manilhas[0]) + " > " + suitSymbol(manilhas[1])
		bottom := suitSymbol(manilhas[2]) + " > " + suitSymbol(manilhas[3])
		return lipgloss.JoinVertical(lipgloss.Center, label, top, bottom)
	}
	label := viraLabelStyle.Render(tr("score_flip_label"))
	card := renderCardForTier(m.snapshot.CurrentHand.Vira, false, tier)
	return lipgloss.JoinVertical(lipgloss.Center, label, card)
}

// leadingCardIndexes is the paulista leading-card computation, kept for
// callers/tests without a snapshot. Table rendering uses
// leadingCardIndexesForVariant with the match variant.
func leadingCardIndexes(played []truco.PlayedCard, manilha truco.Rank) map[int]bool {
	return leadingCardIndexesForVariant(truco.VariantPaulista, played, manilha)
}
