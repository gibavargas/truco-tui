package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type layoutProfile struct {
	w          int
	h          int
	compact    bool
	panelLines int
	tableBodyH int
	sideW      int
	centerMinW int
}

type cardVisualTier int

const (
	cardTierFull cardVisualTier = iota
	cardTierMedium
	cardTierCompact
	cardTierInline
)

func stepDownCardTier(t cardVisualTier) (cardVisualTier, bool) {
	if t >= cardTierInline {
		return cardTierInline, false
	}
	return t + 1, true
}

type miniHandStyle int

const (
	miniHandBoxed miniHandStyle = iota
	miniHandCompact
	miniHandCount
)

type tableRenderPlan struct {
	botCardTier cardVisualTier
	botBoxed    bool
	botShowRole bool
	botShowPile bool

	centerCardTier  cardVisualTier
	centerOuterBox  bool
	centerInnerGrid bool

	topBoxed    bool
	topShowRole bool
	topHand     miniHandStyle

	sideBoxed    bool
	sideShowRole bool
	sideHand     miniHandStyle
	sideVertical bool
}

// tableRenderPlans returns an ordered visual-density ladder from richest
// casino-table rendering down to ultra-compact fallbacks. The layout engine
// evaluates plans against the actual rendered heights/widths so the local
// player's hand and the center cards are never clipped.
func tableRenderPlans() []tableRenderPlan {
	return []tableRenderPlan{
		// 0: Plush — full 7x5 cards, framed inner grid, boxed mini-hands everywhere.
		{
			botCardTier: cardTierFull, botBoxed: true, botShowRole: true, botShowPile: true,
			centerCardTier: cardTierFull, centerOuterBox: true, centerInnerGrid: true,
			topBoxed: true, topShowRole: true, topHand: miniHandBoxed,
			sideBoxed: true, sideShowRole: true, sideHand: miniHandBoxed, sideVertical: true,
		},
		// 1: Plush with compact vertical side hands (saves 6 rows in 4p).
		{
			botCardTier: cardTierFull, botBoxed: true, botShowRole: true, botShowPile: true,
			centerCardTier: cardTierFull, centerOuterBox: true, centerInnerGrid: true,
			topBoxed: true, topShowRole: true, topHand: miniHandBoxed,
			sideBoxed: true, sideShowRole: true, sideHand: miniHandCompact, sideVertical: true,
		},
		// 2: FullBalanced — full 7x5 cards everywhere, 1-row top mini-hand.
		{
			botCardTier: cardTierFull, botBoxed: true, botShowRole: true, botShowPile: true,
			centerCardTier: cardTierFull, centerOuterBox: true, centerInnerGrid: true,
			topBoxed: true, topShowRole: true, topHand: miniHandCompact,
			sideBoxed: true, sideShowRole: true, sideHand: miniHandCompact, sideVertical: true,
		},
		// 3: FullSlimCenter — full 7x5 cards everywhere, drops inner center grid border.
		{
			botCardTier: cardTierFull, botBoxed: true, botShowRole: true, botShowPile: true,
			centerCardTier: cardTierFull, centerOuterBox: true, centerInnerGrid: false,
			topBoxed: true, topShowRole: true, topHand: miniHandCompact,
			sideBoxed: true, sideShowRole: true, sideHand: miniHandCompact, sideVertical: true,
		},
		// 4: FullHandMediumCenter — preserves 7x5 hand cards, uses crisp 5x3 center cards.
		{
			botCardTier: cardTierFull, botBoxed: true, botShowRole: true, botShowPile: true,
			centerCardTier: cardTierMedium, centerOuterBox: true, centerInnerGrid: false,
			topBoxed: true, topShowRole: true, topHand: miniHandCompact,
			sideBoxed: true, sideShowRole: false, sideHand: miniHandCompact, sideVertical: false,
		},
		// 5: FullHandTightBoxes — preserves 7x5 boxed hand, trims duplicate role lines.
		{
			botCardTier: cardTierFull, botBoxed: true, botShowRole: false, botShowPile: true,
			centerCardTier: cardTierMedium, centerOuterBox: true, centerInnerGrid: false,
			topBoxed: true, topShowRole: false, topHand: miniHandCompact,
			sideBoxed: true, sideShowRole: false, sideHand: miniHandCompact, sideVertical: false,
		},
		// 6: FullHandOpen — preserves 7x5 hand cards directly on felt (no seat box border).
		{
			botCardTier: cardTierFull, botBoxed: false, botShowRole: false, botShowPile: true,
			centerCardTier: cardTierMedium, centerOuterBox: true, centerInnerGrid: false,
			topBoxed: false, topShowRole: true, topHand: miniHandCompact,
			sideBoxed: false, sideShowRole: true, sideHand: miniHandCompact, sideVertical: false,
		},
		// 7: CompactMedium — crisp 5x3 bordered cards in both hand and center (fits 80x24!).
		{
			botCardTier: cardTierMedium, botBoxed: false, botShowRole: false, botShowPile: true,
			centerCardTier: cardTierMedium, centerOuterBox: true, centerInnerGrid: false,
			topBoxed: false, topShowRole: true, topHand: miniHandCompact,
			sideBoxed: false, sideShowRole: false, sideHand: miniHandCompact, sideVertical: false,
		},
		// 8: CompactMediumSlimCenter — 5x3 hand cards, 4x2 center cards.
		{
			botCardTier: cardTierMedium, botBoxed: false, botShowRole: false, botShowPile: true,
			centerCardTier: cardTierCompact, centerOuterBox: true, centerInnerGrid: false,
			topBoxed: false, topShowRole: false, topHand: miniHandCompact,
			sideBoxed: false, sideShowRole: false, sideHand: miniHandCompact, sideVertical: false,
		},
		// 9: CompactTight — 4x2 cards in hand & center, borderless (fits 64x18!).
		{
			botCardTier: cardTierCompact, botBoxed: false, botShowRole: false, botShowPile: true,
			centerCardTier: cardTierCompact, centerOuterBox: false, centerInnerGrid: false,
			topBoxed: false, topShowRole: false, topHand: miniHandCompact,
			sideBoxed: false, sideShowRole: false, sideHand: miniHandCompact, sideVertical: false,
		},
		// 10: UltraTight — 4x2 hand cards, 1-row inline center.
		{
			botCardTier: cardTierCompact, botBoxed: false, botShowRole: false, botShowPile: false,
			centerCardTier: cardTierInline, centerOuterBox: false, centerInnerGrid: false,
			topBoxed: false, topShowRole: false, topHand: miniHandCount,
			sideBoxed: false, sideShowRole: false, sideHand: miniHandCount, sideVertical: false,
		},
		// 11: EmergencyInline — 1-row inline cards everywhere (5 rows total).
		{
			botCardTier: cardTierInline, botBoxed: false, botShowRole: false, botShowPile: false,
			centerCardTier: cardTierInline, centerOuterBox: false, centerInnerGrid: false,
			topBoxed: false, topShowRole: false, topHand: miniHandCount,
			sideBoxed: false, sideShowRole: false, sideHand: miniHandCount, sideVertical: false,
		},
	}
}

func computeLayout(w, h int) layoutProfile {
	if w < minRenderWidth {
		w = minRenderWidth
	}
	if h < minRenderHeight {
		h = minRenderHeight
	}
	compact := w <= compactMaxWidth || h <= compactMaxHeight
	panelLines := panelLinesFull
	if compact {
		panelLines = panelLinesCompact
	}

	// header + score + role + tabs + panel + help + outer table border
	fixedOutsideTable := headerLines + scoreLines + roleLines + tabLines + panelLines + helpLines + frameBorderLines
	tableBodyH := h - fixedOutsideTable
	if tableBodyH < minTableBodyHeight {
		tableBodyH = minTableBodyHeight
	}

	sideW := clampInt(w/sideWidthDivisor, sideWidthMin, sideWidthMax)
	centerMinW := centerMinWidthFull
	if compact {
		sideW = clampInt(w/compactSideWidthDivisor, compactSideWidthMin, compactSideWidthMax)
		centerMinW = centerMinWidthCompact
	}

	return layoutProfile{
		w:          w,
		h:          h,
		compact:    compact,
		panelLines: panelLines,
		tableBodyH: tableBodyH,
		sideW:      sideW,
		centerMinW: centerMinW,
	}
}

// allocateVerticalZones distributes tableBodyH across top, middle, and bottom
// zones using their actual rendered heights. When all three fit, extra slack is
// distributed cleanly around the table. If somehow over budget, the bottom zone
// (local player hand) gets strict priority so hand cards are never clipped.
func allocateVerticalZones(tableBodyH, actualTopH, actualMidH, actualBotH int) (int, int, int) {
	if tableBodyH < 3 {
		tableBodyH = 3
	}
	actualTopH = maxInt(1, actualTopH)
	actualMidH = maxInt(1, actualMidH)
	actualBotH = maxInt(1, actualBotH)

	total := actualTopH + actualMidH + actualBotH
	if total <= tableBodyH {
		slack := tableBodyH - total
		topPad := minInt(slack/5, 2)
		botPad := minInt((slack-topPad)/4, 1)
		midPad := slack - topPad - botPad
		return actualTopH + topPad, actualMidH + midPad, actualBotH + botPad
	}

	// Emergency priority allocation: reserve bottom hand first, then center, then top.
	botH := minInt(actualBotH, maxInt(1, tableBodyH-2))
	rem := tableBodyH - botH
	midH := minInt(actualMidH, maxInt(1, rem-1))
	topH := tableBodyH - botH - midH
	if topH < 1 {
		topH = 1
		if midH > 1 {
			midH--
		} else if botH > 1 {
			botH--
		}
	}
	return topH, midH, botH
}

func computeMiddleColumnWidths(innerW int, hasSides bool, lp layoutProfile) (int, int) {
	if !hasSides {
		return 0, maxInt(1, innerW)
	}
	sideW := lp.sideW
	centerW := innerW - sideW*2
	if centerW < lp.centerMinW {
		centerW = minInt(innerW, lp.centerMinW)
		sideW = maxInt(1, (innerW-centerW)/2)
		centerW = maxInt(1, innerW-sideW*2)
	}
	if sideW < 1 {
		sideW = 1
		centerW = maxInt(1, innerW-sideW*2)
	}
	return sideW, centerW
}

func blockHeight(block string) int {
	if block == "" {
		return 0
	}
	return strings.Count(strings.ReplaceAll(block, "\r\n", "\n"), "\n") + 1
}

func blockWidth(block string) int {
	if block == "" {
		return 0
	}
	return lipgloss.Width(block)
}

func fitBlock(block string, width, height int, hAlign, vAlign lipgloss.Position, bg lipgloss.Color) string {
	if width <= 0 {
		width = 1
	}
	if height <= 0 {
		height = 1
	}

	var lines []string
	if block == "" {
		lines = []string{strings.Repeat(" ", width)}
	} else {
		lines = strings.Split(strings.ReplaceAll(block, "\r\n", "\n"), "\n")
		for i := range lines {
			lines[i] = alignLine(lines[i], width, hAlign)
		}
	}

	if len(lines) > height {
		start := 0
		switch alignBucket(vAlign) {
		case alignMiddle:
			start = (len(lines) - height) / 2
		case alignEnd:
			start = len(lines) - height
		}
		lines = lines[start : start+height]
	}

	if len(lines) < height {
		missing := height - len(lines)
		blank := strings.Repeat(" ", width)
		topPad, bottomPad := 0, missing
		switch alignBucket(vAlign) {
		case alignMiddle:
			topPad = missing / 2
			bottomPad = missing - topPad
		case alignEnd:
			topPad = missing
			bottomPad = 0
		}
		withPad := make([]string, 0, height)
		for i := 0; i < topPad; i++ {
			withPad = append(withPad, blank)
		}
		withPad = append(withPad, lines...)
		for i := 0; i < bottomPad; i++ {
			withPad = append(withPad, blank)
		}
		lines = withPad
	}

	bgANSI := renderBackgroundANSI(bg)
	if bgANSI == "" {
		return strings.Join(lines, "\n")
	}
	for i := range lines {
		lines[i] = enforceLineBackground(lines[i], bgANSI)
	}
	return strings.Join(lines, "\n")
}

func renderBackgroundANSI(bg lipgloss.Color) string {
	if strings.TrimSpace(string(bg)) == "" {
		return ""
	}
	sample := lipgloss.NewStyle().Background(bg).Render(" ")
	idx := strings.IndexByte(sample, ' ')
	if idx <= 0 {
		return ""
	}
	return sample[:idx]
}

func enforceLineBackground(line, bgANSI string) string {
	if line == "" || bgANSI == "" || isNoColor() {
		return line
	}
	out := strings.ReplaceAll(line, "\x1b[0m", "\x1b[0m"+bgANSI)
	out = strings.ReplaceAll(out, "\x1b[m", "\x1b[m"+bgANSI)
	out = strings.ReplaceAll(out, "\x1b[49m", "\x1b[49m"+bgANSI)
	out = strings.TrimSuffix(out, bgANSI)
	if !strings.HasPrefix(out, bgANSI) {
		out = bgANSI + out
	}
	if !strings.HasSuffix(out, ansiReset) {
		out += ansiReset
	}
	return out
}

func enforceBlockBackground(block string, bg lipgloss.Color) string {
	bgANSI := renderBackgroundANSI(bg)
	if block == "" || bgANSI == "" {
		return block
	}
	lines := strings.Split(strings.ReplaceAll(block, "\r\n", "\n"), "\n")
	for i, line := range lines {
		lines[i] = enforceLineBackground(line, bgANSI)
	}
	return strings.Join(lines, "\n")
}

// renderBoxWithBG renders a lipgloss box with consistent background color on
// its borders, padding, and internal whitespace even when child styles emit
// ANSI resets.
func renderBoxWithBG(style lipgloss.Style, content string, bg lipgloss.Color) string {
	styled := style.Background(bg).BorderBackground(bg)
	prepared := enforceBlockBackground(content, bg)
	return enforceBlockBackground(styled.Render(prepared), bg)
}

func alignLine(line string, width int, align lipgloss.Position) string {
	if width <= 0 {
		return ""
	}
	line = strings.ReplaceAll(line, "\n", " ")
	line = ansi.Truncate(line, width, "")
	lineW := lipgloss.Width(line)
	if lineW >= width {
		return line
	}

	pad := width - lineW
	leftPad, rightPad := 0, pad
	switch alignBucket(align) {
	case alignMiddle:
		leftPad = pad / 2
		rightPad = pad - leftPad
	case alignEnd:
		leftPad = pad
		rightPad = 0
	}
	return strings.Repeat(" ", leftPad) + line + strings.Repeat(" ", rightPad)
}

func alignBucket(pos lipgloss.Position) int {
	switch {
	case pos >= 0.75:
		return alignEnd
	case pos >= 0.25:
		return alignMiddle
	default:
		return alignStart
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}
