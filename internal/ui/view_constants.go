package ui

import "github.com/charmbracelet/lipgloss"

const (
	matchTargetPoints = 12

	minRenderWidth  = 64
	minRenderHeight = 18

	compactMaxWidth  = 104
	compactMaxHeight = 32

	headerLines      = 1
	scoreLines       = 1
	roleLines        = 1
	tabLines         = 1
	helpLines        = 1
	frameBorderLines = 2

	panelLinesCompact = 1
	panelLinesFull    = 3

	minTableBodyHeight = 8

	sideWidthDivisor        = 6
	sideWidthMin            = 11
	sideWidthMax            = 26
	compactSideWidthDivisor = 7
	compactSideWidthMin     = 8
	compactSideWidthMax     = 14
	centerMinWidthFull      = 34
	centerMinWidthCompact   = 24

	headerHorizontalPadding = 4
	scoreHorizontalPadding  = 2
	statusHorizontalPadding = 2
	tabHorizontalPadding    = 2
	panelHorizontalPadding  = 2

	compactTurnNameMax   = 8
	defaultTurnNameMax   = 12
	defaultPlayerNameMax = 18
	compactBottomNameMax = 16
	defaultBottomNameMax = 24
	compactPlayedNameMax = 7
	mediumPlayedNameMax  = 9
	defaultPlayedNameMax = 12

	compactCardIndexWidth = 4
	mediumCardIndexWidth  = 5
	defaultCardIndexWidth = 7

	compactGap     = " "
	mediumGap      = "  "
	defaultGap     = "   "
	compactCardGap = " "
	mediumCardGap  = "  "
	defaultCardGap = "  "

	animShiftStep          = 2
	playAnimMaxFrames      = 12
	trickOverlayAnimFrames = 10
	trickSweepAnimFrames   = 3
	trucoFlashAnimFrames   = 12
	dealAnimFrames         = 8
	ghostAnimFrames        = 6
	inputConfirmFrames     = 3

	alignStart  = 0
	alignMiddle = 1
	alignEnd    = 2
)

var (
	feltEdgeColor   lipgloss.Color
	feltMiddleColor lipgloss.Color
	feltCenterColor lipgloss.Color
)
