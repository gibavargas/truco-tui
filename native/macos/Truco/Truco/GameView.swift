import SwiftUI

struct GameView: View {
    let snapshot: MatchSnapshot?
    @EnvironmentObject var store: TrucoAppStore

    @State private var lastTrickSeqViewed: Int = -1
    @State private var showingTrickEndAnimation = false
    @State private var trickAnimOffset: CGSize = .zero
    @State private var trickAnimProgress: CGFloat = 0
    @State private var trickWinnerTeam: Int = -1
    @State private var trickTie: Bool = false
    @State private var chatMessage = ""
    @FocusState private var isChatFocused: Bool

    private var copy: TrucoCopy {
        TrucoCopy(locale: store.bundle?.locale)
    }

    private var canStartNewHand: Bool {
        store.bundle?.ui?.actions?.can_new_hand == true && snapshot?.MatchFinished != true
    }

    private struct MatchLayout {
        let size: CGSize
        let showsSidePanelInline: Bool
        let sidePanelWidth: CGFloat
        let compactPanelHeight: CGFloat
        let tableScale: CGFloat
        let chromePadding: CGFloat
        let headerTopPadding: CGFloat
        let playerBottomPadding: CGFloat
        let sideSeatPadding: CGFloat
        let logWidth: CGFloat
        let sectionSpacing: CGFloat

        init(size: CGSize, showSidePanel: Bool) {
            self.size = size
            showsSidePanelInline = showSidePanel && size.width >= 1360 && size.height >= 820
            sidePanelWidth = min(360, max(300, size.width * 0.25))
            compactPanelHeight = min(320, max(220, size.height * 0.3))
            chromePadding = size.width < 1100 ? 22 : 36
            headerTopPadding = size.height < 820 ? 34 : 58
            playerBottomPadding = size.height < 820 ? 24 : 48
            sideSeatPadding = size.width < 1180 ? 22 : 44
            logWidth = size.width < 1100 ? 200 : 250
            sectionSpacing = size.width < 1100 ? 16 : 24

            let reservedWidth = showsSidePanelInline ? sidePanelWidth + sectionSpacing + chromePadding * 2 : chromePadding * 2
            let tableWidth = max(720, size.width - reservedWidth)
            let widthScale = min(1, tableWidth / (size.width < 1100 ? 980 : 1100))
            let heightScale = min(1, max(620, size.height - compactPanelHeight) / 860)
            tableScale = max(0.74, min(widthScale, heightScale))
        }
    }

    fileprivate enum TrickPilePlacement {
        case top
        case bottom
        case leading
        case trailing

        var panelSize: CGSize {
            switch self {
            case .top, .bottom:
                return CGSize(width: 248, height: 132)
            case .leading, .trailing:
                return CGSize(width: 132, height: 248)
            }
        }

        var cardSize: CGSize {
            switch self {
            case .top, .bottom:
                return CGSize(width: 58, height: 84)
            case .leading, .trailing:
                return CGSize(width: 54, height: 78)
            }
        }

        func offset(for index: Int, count: Int) -> CGSize {
            let step = CGFloat(index)
            let total = CGFloat(max(count - 1, 1))
            switch self {
            case .top:
                return CGSize(width: (step - total / 2) * 42, height: step * 11)
            case .bottom:
                return CGSize(width: (step - total / 2) * 42, height: step * -11)
            case .leading:
                return CGSize(width: step * 11, height: (step - total / 2) * 42)
            case .trailing:
                return CGSize(width: step * -11, height: (step - total / 2) * 42)
            }
        }

        func rotation(for index: Int, count: Int) -> Double {
            let step = Double(index)
            let total = Double(max(count - 1, 1))
            let bias = step - total / 2
            switch self {
            case .top:
                return bias * 5.5
            case .bottom:
                return bias * -5.5
            case .leading:
                return bias * 4.5
            case .trailing:
                return bias * -4.5
            }
        }
    }

    private func seatPlayer(_ snap: MatchSnapshot, offset: Int) -> Player? {
        guard let players = snap.Players, let localID = snap.CurrentPlayerIdx, let count = snap.NumPlayers, count > 0 else { return nil }
        let seatID = ((localID + offset) % count + count) % count
        return players.first(where: { $0.playerID == seatID })
    }

    private func trickPiles(for snap: MatchSnapshot, playerID: Int) -> [TrickPile] {
        (snap.TrickPiles ?? [])
            .filter { ($0.Winner ?? -1) == playerID }
            .sorted {
                let leftRound = $0.Round ?? Int.max
                let rightRound = $1.Round ?? Int.max
                if leftRound == rightRound {
                    return ($0.Cards?.count ?? 0) < ($1.Cards?.count ?? 0)
                }
                return leftRound < rightRound
            }
    }

    fileprivate enum SeatRelation {
        case partner
        case opponent

        var label: String {
            switch self {
            case .partner:
                return "(PARCEIRO)"
            case .opponent:
                return "(ADVERSÁRIO)"
            }
        }

        var tint: Color {
            switch self {
            case .partner:
                return .green
            case .opponent:
                return .orange
            }
        }
    }

    private func seatRelation(for player: Player, localPlayerID: Int, localTeam: Int) -> SeatRelation {
        if player.playerID == localPlayerID {
            return .partner
        }
        return player.Team == localTeam ? .partner : .opponent
    }
    
    private func raiseLabel(for stake: Int) -> String {
        switch stake {
        case 3: return copy.text("SEIS!", "SIX!")
        case 6: return copy.text("NOVE!", "NINE!")
        case 9: return copy.text("DOZE!", "TWELVE!")
        case 12: return copy.text("DOZE!", "TWELVE!")
        default: return "TRUCO!"
        }
    }

    private func nextStake(after stake: Int) -> Int {
        switch stake {
        case 1: return 3
        case 3: return 6
        case 6: return 9
        default: return 12
        }
    }
    
    var body: some View {
        if let snap = snapshot {
            GeometryReader { geometry in
                let actions = store.bundle?.ui?.actions
                let slotStates = store.bundle?.ui?.lobby_slots ?? []
                let connection = store.bundle?.connection
                let diagnostics = store.bundle?.diagnostics
                let isOnline = store.mode == "host_match" || store.mode == "client_match"
                let localPlayer = snap.Players?.first(where: { $0.playerID == snap.CurrentPlayerIdx })
                let localTeam = actions?.local_team ?? localPlayer?.Team ?? 0
                let hasCPUPartner = (snap.NumPlayers ?? 2) == 4 && (snap.Players ?? []).contains {
                    $0.playerID != (localPlayer?.playerID ?? -1) && $0.Team == localTeam && $0.CPU == true
                }
                let showSidePanel = isOnline || hasCPUPartner
                let layout = MatchLayout(size: geometry.size, showSidePanel: showSidePanel)

                ZStack {
                    backgroundView

                    if layout.showsSidePanelInline {
                        HStack(alignment: .top, spacing: layout.sectionSpacing) {
                            matchTableContent(
                                snap: snap,
                                actions: actions,
                                localPlayer: localPlayer,
                                localTeam: localTeam,
                                layout: layout,
                                isOnline: isOnline
                            )
                            .frame(maxWidth: .infinity, maxHeight: .infinity)

                            if showSidePanel {
                                matchSidePanel(
                                    connection: connection,
                                    diagnostics: diagnostics,
                                    slotStates: slotStates,
                                    isHost: connection?.is_host == true,
                                    isOnline: isOnline,
                                    hasCPUPartner: hasCPUPartner
                                )
                                .frame(width: layout.sidePanelWidth)
                                .padding(.top, layout.headerTopPadding + 18)
                            }
                        }
                        .padding(.horizontal, layout.chromePadding)
                        .padding(.vertical, layout.chromePadding)
                    } else {
                        VStack(spacing: layout.sectionSpacing) {
                            matchTableContent(
                                snap: snap,
                                actions: actions,
                                localPlayer: localPlayer,
                                localTeam: localTeam,
                                layout: layout,
                                isOnline: isOnline
                            )
                            .frame(maxWidth: .infinity, maxHeight: .infinity)

                            if showSidePanel {
                                matchSidePanel(
                                    connection: connection,
                                    diagnostics: diagnostics,
                                    slotStates: slotStates,
                                    isHost: connection?.is_host == true,
                                    isOnline: isOnline,
                                    hasCPUPartner: hasCPUPartner
                                )
                                .frame(maxWidth: .infinity)
                                .frame(height: layout.compactPanelHeight)
                            }
                        }
                        .padding(layout.chromePadding)
                    }

                    if showingTrickEndAnimation {
                        ZStack {
                            TrickTravelDeckView(
                                offset: trickAnimOffset,
                                progress: trickAnimProgress,
                                tie: trickTie
                            )
                            .zIndex(1)

                            TrickResultToast(
                                localTeam: localTeam,
                                winnerTeam: trickWinnerTeam,
                                tie: trickTie
                            )
                            .zIndex(10)
                        }
                        .zIndex(100)
                        .allowsHitTesting(false)
                        .transition(.opacity.animation(.easeInOut(duration: 0.2)))
                    }
                }
            }
            .onChange(of: snap.LastTrickSeq) {
                let newSeq = snap.LastTrickSeq
                guard let seq = newSeq, seq > 0 else { return }
                if lastTrickSeqViewed == -1 {
                    lastTrickSeqViewed = seq
                    return
                }
                if seq > lastTrickSeqViewed {
                    lastTrickSeqViewed = seq
                    triggerTrickAnimation(snap: snap)
                }
            }
        } else {
            ProgressView("Carregando snapshot...")
                .scaleEffect(1.5)
        }
    }

    private var backgroundView: some View {
        ZStack {
            HStack(spacing: 0) {
                ForEach(0..<8, id: \.self) { i in
                    Rectangle()
                        .fill(LinearGradient(
                            colors: [
                                Color(red: 0.38 - Double(i % 3) * 0.02, green: 0.24 - Double(i % 3) * 0.02, blue: 0.14 - Double(i % 3) * 0.01),
                                Color(red: 0.28, green: 0.16, blue: 0.08)
                            ],
                            startPoint: .top,
                            endPoint: .bottom
                        ))
                        .overlay(
                            Rectangle()
                                .fill(
                                    LinearGradient(
                                        colors: [Color.white.opacity(i % 2 == 0 ? 0.05 : 0), Color.clear],
                                        startPoint: .leading,
                                        endPoint: .trailing
                                    )
                                )
                        )
                        .overlay(
                            HStack {
                                Spacer()
                                Rectangle().fill(Color.black.opacity(0.3)).frame(width: 2)
                            }
                        )
                }
            }
            .ignoresSafeArea()

            RoundedRectangle(cornerRadius: 120, style: .continuous)
                .fill(RadialGradient(
                    colors: [Color(red: 0.12, green: 0.45, blue: 0.22), Color(red: 0.05, green: 0.20, blue: 0.10)],
                    center: .center,
                    startRadius: 50,
                    endRadius: 500
                ))
                .padding(32)
                .shadow(color: .black.opacity(0.6), radius: 40, x: 0, y: 20)
                .overlay(
                    RoundedRectangle(cornerRadius: 120, style: .continuous)
                        .strokeBorder(Color.white.opacity(0.15), lineWidth: 2)
                        .padding(32)
                )
                .overlay(
                    RoundedRectangle(cornerRadius: 120, style: .continuous)
                        .stroke(Color.black.opacity(0.4), lineWidth: 20)
                        .blur(radius: 12)
                        .clipShape(RoundedRectangle(cornerRadius: 120, style: .continuous))
                        .padding(32)
                )
        }
    }

    @ViewBuilder
    private func matchTableContent(
        snap: MatchSnapshot,
        actions: ActionSnapshot?,
        localPlayer: Player?,
        localTeam: Int,
        layout: MatchLayout,
        isOnline: Bool
    ) -> some View {
        let lastTrickCards = snap.LastTrickCards ?? []
        let showLastTrickMonte = !lastTrickCards.isEmpty

        ZStack {
            VStack {
                let headerScores = snap.teamScores(localTeam: localTeam)
                HStack(alignment: .top) {
                    ScoreView(
                        teamName: copy.text("Nós", "Us"),
                        points: headerScores.us,
                        accentColor: Color(red: 0.31, green: 0.82, blue: 0.58)
                    )
                    Spacer()
                    StakeInfoView(stake: snap.CurrentHand?.Stake ?? 1)
                    ScoreView(
                        teamName: copy.text("Eles", "Them"),
                        points: headerScores.them,
                        accentColor: Color(red: 0.96, green: 0.49, blue: 0.39)
                    )
                }
                .padding(.horizontal, layout.chromePadding)
                .padding(.top, layout.headerTopPadding)
                Spacer()
            }
            .zIndex(50)
            .overlay(
                VStack {
                    HStack {
                        Button(action: {
                            store.closeSession()
                        }) {
                            HStack {
                                Image(systemName: "chevron.left")
                                Text(copy.text("Sair da mesa", "Leave table"))
                                    .fontWeight(.bold)
                            }
                        }
                        .disabled(!store.canCloseSession)
                        .buttonStyle(.plain)
                        .padding(.horizontal, 16)
                        .padding(.vertical, 8)
                        .background(Color.white.opacity(0.15))
                        .foregroundColor(.white)
                        .clipShape(Capsule())
                        .overlay(Capsule().stroke(Color.white.opacity(0.3), lineWidth: 1))
                        .shadow(radius: 4)
                        .padding(.leading, layout.chromePadding)
                        .padding(.top, max(18, layout.headerTopPadding - 12))
                        .help(copy.text("Fechar a sessão atual", "Close the current session"))

                        Spacer()
                    }
                    Spacer()
                },
                alignment: .topLeading
            )

            VStack {
                HStack {
                    Spacer()
                    LogView(logs: snap.Logs ?? [])
                        .frame(maxWidth: layout.logWidth)
                }
                .padding(.top, layout.headerTopPadding + 96)
                .padding(.trailing, layout.chromePadding)
                Spacer()
            }

            VStack(spacing: 0) {
                if let opponent = seatPlayer(snap, offset: snap.NumPlayers == 4 ? 2 : 1) {
                    let revealPartner = opponent.Team == localTeam
                        && (snap.NumPlayers ?? 2) == 4
                        && snap.CurrentHand?.IsMaoDeOnze == true
                        && snap.CurrentHand?.IsMaoDeFerro != true
                        && snap.CurrentHand?.MaoDeOnzeTeam == localTeam
                    OpponentView(
                        player: opponent,
                        relation: seatRelation(
                            for: opponent,
                            localPlayerID: localPlayer?.playerID ?? opponent.playerID,
                            localTeam: localTeam
                        ),
                        trickPiles: trickPiles(for: snap, playerID: opponent.playerID),
                        placement: .top,
                        revealHand: revealPartner
                    )
                    .padding(.top, 96)
                }

                Spacer()

                if let center = snap.CurrentHand {
                    CenterTableView(hand: center, players: snap.Players ?? [], copy: copy)
                }

                if showLastTrickMonte && snap.LastTrickTie == true {
                    MontePileView(title: copy.text("EMPATE", "TIE"), count: lastTrickCards.count)
                        .padding(.top, 10)
                }

                Spacer()

                if let me = snap.Players?.first(where: { $0.playerID == snap.CurrentPlayerIdx }) {
                    let isMaoDeFerro = snap.CurrentHand?.IsMaoDeFerro == true
                    let canFaceDown = actions?.can_play_face_down ?? ((snap.CurrentHand?.Round ?? 1) >= 2 && !isMaoDeFerro)
                    VStack(spacing: 24) {
                        if canStartNewHand {
                            Button(copy.text("Nova mão", "New hand")) {
                                store.newHand()
                            }
                            .buttonStyle(.borderedProminent)
                            .controlSize(.large)
                        }

                        actionButtons(snap: snap, actions: actions, localTeam: localTeam)

                        PlayerHandView(
                            player: me,
                            isMyTurn: actions?.can_play_card == true,
                            isMaoDeFerro: isMaoDeFerro,
                            canFaceDown: canFaceDown,
                            copy: copy,
                            trickPiles: trickPiles(for: snap, playerID: me.playerID),
                            placement: .bottom
                        )
                    }
                    .padding(.bottom, layout.playerBottomPadding)
                }
            }
            .scaleEffect(layout.tableScale, anchor: .center)

            if snap.NumPlayers == 4 {
                HStack {
                    if let left = seatPlayer(snap, offset: 3) {
                        SideOpponentView(
                            player: left,
                            relation: seatRelation(
                                for: left,
                                localPlayerID: localPlayer?.playerID ?? left.playerID,
                                localTeam: localTeam
                            ),
                            labelOnTrailingSide: true,
                            trickPiles: trickPiles(for: snap, playerID: left.playerID),
                            placement: .leading
                        )
                        .frame(maxWidth: 150)
                        .padding(.leading, layout.sideSeatPadding)
                    }
                    Spacer()
                    if let right = seatPlayer(snap, offset: 1) {
                        SideOpponentView(
                            player: right,
                            relation: seatRelation(
                                for: right,
                                localPlayerID: localPlayer?.playerID ?? right.playerID,
                                localTeam: localTeam
                            ),
                            labelOnTrailingSide: false,
                            trickPiles: trickPiles(for: snap, playerID: right.playerID),
                            placement: .trailing
                        )
                        .frame(maxWidth: 150)
                        .padding(.trailing, layout.sideSeatPadding)
                    }
                }
                .padding(.vertical, max(150, 220 * layout.tableScale))
                .scaleEffect(layout.tableScale, anchor: .center)
            }

            if snap.MatchFinished == true {
                Color.black.opacity(0.7)
                    .ignoresSafeArea()

                VStack(spacing: 24) {
                    Text(copy.text("Fim de jogo", "Match over"))
                        .font(.system(size: 48, weight: .black, design: .rounded))
                        .foregroundColor(.yellow)

                    let scores = snap.teamScores(localTeam: localTeam)
                    Text("\(scores.us) x \(scores.them)")
                        .font(.system(size: 36, weight: .bold, design: .rounded))
                        .foregroundColor(.white)

                    let didWinMatch = snap.WinnerTeam == localTeam
                    Text(didWinMatch ? copy.text("Você venceu! 🏆", "You won! 🏆") : copy.text("Você perdeu 😢", "You lost 😢"))
                        .font(.system(size: 28, weight: .bold, design: .rounded))
                        .foregroundColor(didWinMatch ? .yellow : .red)

                    if isOnline {
                        Button(copy.text("Sair da mesa", "Leave table")) {
                            store.closeSession()
                        }
                        .disabled(!store.canCloseSession)
                        .buttonStyle(.borderedProminent)
                        .tint(.yellow)
                        .foregroundColor(.black)
                        .controlSize(.large)
                        .font(.headline.weight(.black))
                    } else {
                        Button(copy.text("Nova mesa", "New table")) {
                            store.replayOfflineMatch()
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(.yellow)
                        .foregroundColor(.black)
                        .controlSize(.large)
                        .font(.headline.weight(.black))
                    }
                }
            }
        }
    }

    @ViewBuilder
    private func actionButtons(snap: MatchSnapshot, actions: ActionSnapshot?, localTeam: Int) -> some View {
        let isAt11 = snap.teamScores(localTeam: localTeam).us >= 11
        if actions?.must_respond == true {
            let isMaoDeOnzePending = snap.CurrentHand?.MaoDeOnzePending == true
            let currentStake = snap.CurrentHand?.Stake ?? 1
            let pendingTo = isMaoDeOnzePending ? 3 : ((snap.PendingRaiseTo ?? 0) > 0 ? snap.PendingRaiseTo! : nextStake(after: currentStake))
            let nextTo = nextStake(after: pendingTo)
            let canEscalate = !isMaoDeOnzePending && actions?.can_ask_or_raise == true && pendingTo < 12 && nextTo > pendingTo
            let requesterName = snap.Players?.first(where: { $0.playerID == snap.CurrentHand?.RaiseRequester })?.Name
                ?? copy.text("Adversário", "Opponent")
            let callName = raiseLabel(for: currentStake)

            VStack(spacing: 10) {
                if isMaoDeOnzePending {
                    Text("⚡ \(copy.text("MÃO DE 11 (VALE 3)", "HAND OF 11 (WORTH 3)"))")
                        .font(.caption.weight(.black))
                        .foregroundColor(.yellow)
                } else {
                    Text("🔥 \(copy.text("TRUCO EM DISPUTA", "TRUCO IN DISPUTE")): \(callName) (\(pendingTo)) · \(requesterName)")
                        .font(.caption.weight(.black))
                        .foregroundColor(.yellow)
                }

                HStack(spacing: 14) {
                    if actions?.can_accept == true {
                        let acceptTitle = isMaoDeOnzePending
                            ? "[A] \(copy.text("JOGAR (3)", "PLAY (3)"))"
                            : "[A] \(copy.text("ACEITAR", "ACCEPT")) (\(pendingTo))"
                        Button(acceptTitle) {
                            store.dispatchGameAction(action: "accept")
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(.green)
                        .controlSize(.large)
                        .font(.headline.weight(.black))
                        .keyboardShortcut("a", modifiers: isChatFocused ? [.command, .control] : [])
                    }

                    if canEscalate {
                        Button("[T] \(copy.text("SUBIR", "RAISE")) (\(raiseLabel(for: pendingTo)) \(nextTo))") {
                            store.dispatchGameAction(action: "truco")
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(.yellow)
                        .foregroundColor(.black)
                        .controlSize(.large)
                        .font(.headline.weight(.black))
                        .keyboardShortcut("t", modifiers: isChatFocused ? [.command, .control] : [])
                    }

                    if actions?.can_refuse == true {
                        Button("[R] \(copy.text("CORRER", "FOLD"))") {
                            store.dispatchGameAction(action: "refuse")
                        }
                        .buttonStyle(.borderedProminent)
                        .tint(.red)
                        .controlSize(.large)
                        .font(.headline.weight(.black))
                        .keyboardShortcut("r", modifiers: isChatFocused ? [.command, .control] : [])
                    }
                }
            }
            .padding(.horizontal, 18)
            .padding(.vertical, 12)
            .background(
                RoundedRectangle(cornerRadius: 16, style: .continuous)
                    .fill(Color.red.opacity(0.28))
                    .overlay(
                        RoundedRectangle(cornerRadius: 16, style: .continuous)
                            .stroke(Color.yellow.opacity(0.65), lineWidth: 1.5)
                    )
            )
            .background(
                Group {
                    if !isChatFocused {
                        if canEscalate {
                            Button("") { store.dispatchGameAction(action: "truco") }
                                .keyboardShortcut("s", modifiers: [])
                                .opacity(0)
                                .frame(width: 0, height: 0)
                        }
                        if actions?.can_refuse == true {
                            Button("") { store.dispatchGameAction(action: "refuse") }
                                .keyboardShortcut("c", modifiers: [])
                                .opacity(0)
                                .frame(width: 0, height: 0)
                        }
                    }
                }
            )
            .padding(.top, 10)
        } else {
            VStack(spacing: 8) {
                if snap.CurrentHand?.IsMaoDeFerro == true {
                    Text("🔥 \(copy.text("MÃO DE FERRO (11 × 11) — CARTAS NO ESCURO", "IRON HAND (11 × 11) — BLIND CARDS"))")
                        .font(.caption.weight(.black))
                        .foregroundColor(.orange)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 6)
                        .background(Color.black.opacity(0.45))
                        .clipShape(Capsule())
                }
                if actions?.can_ask_or_raise == true {
                    let label = (snap.PendingRaiseTo ?? 0) > 0 ? raiseLabel(for: snap.PendingRaiseTo!) : raiseLabel(for: snap.CurrentHand?.Stake ?? 1)
                    Button("[T] \(label)") {
                        store.dispatchGameAction(action: "truco")
                    }
                    .buttonStyle(.borderedProminent)
                    .tint(.yellow)
                    .foregroundColor(.black)
                    .controlSize(.large)
                    .font(.headline.weight(.black))
                    .keyboardShortcut("t", modifiers: isChatFocused ? [.command, .control] : [])
                    .help(isAt11 ? copy.text("Atenção: pedir truco com 11 pontos = derrota automática!", "Warning: calling Truco at 11 pts = automatic defeat!") : "")
                }
            }
            .padding(.top, 10)
        }
    }

    @ViewBuilder
    private func matchSidePanel(
        connection: ConnectionSnapshot?,
        diagnostics: DiagnosticsSnapshot?,
        slotStates: [LobbySlotState],
        isHost: Bool,
        isOnline: Bool,
        hasCPUPartner: Bool
    ) -> some View {
        ScrollViewReader { proxy in
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    if isOnline {
                        VStack(alignment: .leading, spacing: 8) {
                            Text(copy.text("Detalhes da mesa", "Table details"))
                                .font(.caption.bold())
                                .foregroundColor(.white.opacity(0.6))
                            connectionLine(copy.text("Estado", "Status"), connection?.status ?? store.mode)
                            connectionLine(copy.text("Modo", "Mode"), connection?.is_online == true ? copy.onlineTag : copy.offlineTag)
                            if let network = connection?.network {
                                connectionLine(copy.text("Compatibilidade", "Compatibility"), network.compatibilitySummary(isHost: isHost))
                                ForEach(Array(network.diagnosticsLines(copy: copy).dropFirst()), id: \.0) { line in
                                    connectionLine(line.0, line.1)
                                }
                            }
                            connectionLine(copy.text("Eventos", "Events"), "\(diagnostics?.event_backlog ?? 0)")
                            if let message = connection?.last_error?.message, !message.isEmpty {
                                connectionLine(copy.text("Erro", "Error"), message, tint: .red.opacity(0.9))
                            }
                        }
                        .padding(12)
                        .background(Color.black.opacity(0.32))
                        .cornerRadius(12)
                    }

                    if isOnline && !slotStates.isEmpty {
                        VStack(alignment: .leading, spacing: 8) {
                            Text(copy.text("Assentos", "Seats"))
                                .font(.caption.bold())
                                .foregroundColor(.white.opacity(0.6))
                            ForEach(slotStates) { slot in
                                VStack(alignment: .leading, spacing: 6) {
                                    HStack {
                                        Text(copy.seatLabel(slot.seat))
                                            .font(.caption.weight(.semibold))
                                            .foregroundColor(.white)
                                        Spacer()
                                        Text(slot.name?.isEmpty == false ? slot.name! : copy.waitingForPlayer)
                                            .font(.caption)
                                            .foregroundColor(slot.is_empty ? .gray : .white.opacity(0.85))
                                    }
                                    HStack(spacing: 6) {
                                        if slot.is_local { slotTag(copy.youTag, color: .yellow) }
                                        if slot.is_host { slotTag(copy.hostTag, color: .blue) }
                                        slotTag(slot.is_connected ? copy.onlineTag : copy.offlineTag, color: slot.is_connected ? .green : .gray)
                                        if slot.is_provisional_cpu { slotTag(copy.cpuTag, color: .orange) }
                                    }
                                    HStack(spacing: 8) {
                                        if slot.can_vote_host {
                                            Button(copy.text("Votar host", "Vote host")) {
                                                store.voteHost(candidateSeat: slot.seat)
                                            }
                                            .font(.caption2)
                                            .buttonStyle(.bordered)
                                        }
                                        if slot.can_request_replacement {
                                            Button(copy.text("Chamar substituto", "Invite substitute")) {
                                                store.requestReplacementInvite(targetSeat: slot.seat)
                                            }
                                            .font(.caption2)
                                            .buttonStyle(.borderedProminent)
                                            .tint(.orange)
                                        }
                                    }
                                }
                                .padding(10)
                                .background(Color.white.opacity(0.04))
                                .cornerRadius(10)
                            }
                        }
                        .padding(12)
                        .background(Color.black.opacity(0.32))
                        .cornerRadius(12)
                    }

                    if let entries = diagnostics?.event_log?.suffix(4), !entries.isEmpty {
                        VStack(alignment: .leading, spacing: 8) {
                            Text(copy.text("Diagnóstico", "Diagnostics"))
                                .font(.caption.bold())
                                .foregroundColor(.white.opacity(0.6))
                            ForEach(Array(entries.enumerated()), id: \.offset) { _, line in
                                Text(line)
                                    .font(.caption2.monospaced())
                                    .foregroundColor(.white.opacity(0.72))
                                    .textSelection(.enabled)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                            }
                        }
                        .padding(12)
                        .background(Color.black.opacity(0.32))
                        .cornerRadius(12)
                    }

                    VStack(alignment: .leading, spacing: 10) {
                        Text(copy.text("Atualizações", "Updates"))
                            .font(.caption.bold())
                            .foregroundColor(.white.opacity(0.6))
                        ScrollView {
                            VStack(alignment: .leading, spacing: 6) {
                                ForEach(store.events.suffix(14)) { event in
                                    eventRow(event)
                                }
                            }
                            .frame(maxWidth: .infinity, alignment: .leading)
                        }
                        .frame(height: 140)
                        .onChange(of: store.events.count) {
                            if let last = store.events.last {
                                withAnimation { proxy.scrollTo(last.id, anchor: .bottom) }
                            }
                        }

                        if hasCPUPartner {
                            let chips = copy.isEnglish
                                ? ["Got anything?", "I'm strong", "I'm weak", "Call truco"]
                                : ["Tem algo?", "Tô forte", "Tô fraco", "Pede truco"]
                            LazyVGrid(columns: [GridItem(.adaptive(minimum: 95), spacing: 6)], spacing: 6) {
                                ForEach(chips, id: \.self) { chip in
                                    Button(chip) {
                                        store.sendChat(text: chip)
                                    }
                                    .font(.caption2)
                                    .buttonStyle(.bordered)
                                }
                            }
                        }

                        HStack {
                            TextField(copy.text("Digite uma mensagem...", "Type a message..."), text: $chatMessage)
                                .textFieldStyle(.roundedBorder)
                                .focused($isChatFocused)
                                .onSubmit {
                                    sendChatIfNeeded()
                                }
                            Button(copy.text("Enviar", "Send")) {
                                sendChatIfNeeded()
                            }
                            .buttonStyle(.borderedProminent)
                            .disabled(chatMessage.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                        }
                    }
                    .padding(12)
                    .background(Color.black.opacity(0.32))
                    .cornerRadius(12)
                }
                .padding(.bottom, 8)
            }
        }
    }
    
    private func triggerTrickAnimation(snap: MatchSnapshot) {
        let localId = snap.CurrentPlayerIdx ?? 0
        let winnerId = snap.LastTrickWinner ?? -1
        let numPlayers = snap.NumPlayers ?? 2
        
        trickWinnerTeam = snap.LastTrickTeam ?? -1
        trickTie = snap.LastTrickTie ?? false
        
        var target: CGSize = .zero
        if !trickTie && winnerId >= 0 {
            let diff = (winnerId - localId + numPlayers) % numPlayers
            if numPlayers == 2 {
                target = (diff == 0) ? CGSize(width: 0, height: 400) : CGSize(width: 0, height: -400)
            } else {
                switch diff {
                case 0: target = CGSize(width: 0, height: 500)
                case 1: target = CGSize(width: 600, height: 0)
                case 2: target = CGSize(width: 0, height: -500)
                case 3: target = CGSize(width: -600, height: 0)
                default: break
                }
            }
        }
        
        trickAnimOffset = .zero
        trickAnimProgress = 0
        showingTrickEndAnimation = false

        DispatchQueue.main.asyncAfter(deadline: .now() + 0.15) {
            withAnimation(.spring(response: 0.55, dampingFraction: 0.78)) {
                showingTrickEndAnimation = true
                trickAnimProgress = 1
            }
            
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.75) {
                withAnimation(.easeInOut(duration: 0.95)) {
                    trickAnimOffset = target
                }
            }
            
            DispatchQueue.main.asyncAfter(deadline: .now() + 2.15) {
                withAnimation(.easeOut(duration: 0.35)) {
                    showingTrickEndAnimation = false
                }
            }
        }
    }

    private func sendChatIfNeeded() {
        let trimmed = chatMessage.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        store.sendChat(text: trimmed)
        chatMessage = ""
    }

    private func slotTag(_ label: String, color: Color) -> some View {
        Text(label)
            .font(.caption2.weight(.semibold))
            .foregroundColor(color)
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .background(color.opacity(0.12))
            .clipShape(Capsule())
    }

    private func connectionLine(_ label: String, _ value: String, tint: Color = .white) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(label.uppercased())
                .font(.caption2)
                .foregroundColor(.white.opacity(0.45))
            Text(value)
                .font(.caption)
                .foregroundColor(tint)
        }
    }

    @ViewBuilder
    private func eventRow(_ event: AppEvent) -> some View {
        switch event.kind {
        case "chat":
            Text("\(event.payload?.author ?? copy.text("Alguém", "Someone")): \(event.payload?.text ?? "")")
                .font(.caption)
                .foregroundColor(.white)
        case "system":
            Text(event.payload?.text ?? "")
                .font(.caption)
                .foregroundColor(.secondary)
        case "replacement_invite":
            Text("\(copy.text("Link de substituição", "Replacement invite")): \(event.payload?.invite_key ?? "")")
                .font(.caption)
                .foregroundColor(.green)
                .textSelection(.enabled)
        case "error":
            Text(event.payload?.message ?? event.payload?.text ?? copy.text("Erro", "Error"))
                .font(.caption)
                .foregroundColor(.red.opacity(0.9))
        case "lobby_updated":
            Text(copy.text("Lobby atualizado", "Lobby updated"))
                .font(.caption)
                .foregroundColor(.white.opacity(0.65))
        case "match_updated":
            Text(copy.text("Partida atualizada", "Match updated"))
                .font(.caption)
                .foregroundColor(.white.opacity(0.65))
        default:
            Text(copy.eventSummary(event))
                .font(.caption)
                .foregroundColor(.white.opacity(0.7))
        }
    }
}

// MARK: - Sub-views

private struct ScoreView: View {
    private static let matchTargetPoints = 12
    let teamName: String
    let points: Int
    var accentColor: Color = Color(red: 0.31, green: 0.82, blue: 0.58)

    @State private var prevPoints: Int? = nil
    @State private var deltaBadge: Int = 0
    @State private var newlyScoredRange: Range<Int>? = nil

    private var clampedPoints: Int {
        min(max(points, 0), Self.matchTargetPoints)
    }

    private var isMatchPoint: Bool {
        clampedPoints >= Self.matchTargetPoints - 1
    }

    private var activeTint: Color {
        isMatchPoint ? .yellow : accentColor
    }

    var body: some View {
        VStack(spacing: 6) {
            HStack(alignment: .firstTextBaseline, spacing: 6) {
                Text(teamName.uppercased())
                    .font(.caption)
                    .fontWeight(.bold)
                    .foregroundColor(activeTint.opacity(0.9))
                Spacer(minLength: 4)
                if deltaBadge > 0 {
                    Text("+\(deltaBadge)")
                        .font(.system(size: 11, weight: .black, design: .rounded))
                        .foregroundColor(.black)
                        .padding(.horizontal, 5)
                        .padding(.vertical, 1)
                        .background(Capsule().fill(Color.yellow))
                        .transition(.scale.combined(with: .opacity))
                }
                HStack(alignment: .firstTextBaseline, spacing: 2) {
                    Text("\(clampedPoints)")
                        .font(.system(size: 26, weight: .black, design: .rounded))
                        .foregroundColor(deltaBadge > 0 ? .yellow : .white)
                        .scaleEffect(deltaBadge > 0 ? 1.18 : 1.0)
                        .animation(.spring(response: 0.32, dampingFraction: 0.52), value: deltaBadge)
                    Text("/\(Self.matchTargetPoints)")
                        .font(.system(size: 11, weight: .bold, design: .rounded))
                        .foregroundColor(.white.opacity(0.55))
                }
            }

            // Road to 12: 12 beans grouped 3·3·3·3 + continuous progress track
            HStack(spacing: 6) {
                ForEach(0..<4, id: \.self) { group in
                    HStack(spacing: 3) {
                        ForEach(0..<3, id: \.self) { offset in
                            let index = group * 3 + offset
                            let filled = index < clampedPoints
                            let isNew = newlyScoredRange?.contains(index) == true
                            Circle()
                                .fill(isNew ? Color.yellow : (filled ? activeTint : Color.white.opacity(0.16)))
                                .frame(width: 6, height: 6)
                                .scaleEffect(isNew ? 1.65 : 1.0)
                                .offset(y: isNew ? -3 : 0)
                                .shadow(color: isNew ? Color.yellow.opacity(0.95) : (filled ? activeTint.opacity(0.65) : .clear), radius: isNew ? 5 : 3)
                                .animation(.spring(response: 0.38, dampingFraction: 0.45).delay(isNew ? Double(index - (newlyScoredRange?.lowerBound ?? index)) * 0.12 : 0), value: newlyScoredRange)
                        }
                    }
                }
            }

            GeometryReader { geo in
                let fraction = CGFloat(clampedPoints) / CGFloat(Self.matchTargetPoints)
                ZStack(alignment: .leading) {
                    Capsule()
                        .fill(Color.white.opacity(0.14))
                    Capsule()
                        .fill(activeTint)
                        .frame(width: max(0, geo.size.width * fraction))
                        .animation(.easeOut(duration: 0.35), value: clampedPoints)
                }
            }
            .frame(height: 4)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 10)
        .frame(width: 152, height: 84)
        .background(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .fill(
                    LinearGradient(
                        colors: [Color.black.opacity(0.62), Color.black.opacity(0.34)],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
        )
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(deltaBadge > 0 ? Color.yellow : (isMatchPoint ? Color.yellow.opacity(0.65) : activeTint.opacity(0.32)), lineWidth: (deltaBadge > 0 || isMatchPoint) ? 1.8 : 1)
        )
        .shadow(color: deltaBadge > 0 ? Color.yellow.opacity(0.35) : .black.opacity(0.22), radius: 12, x: 0, y: 7)
        .onAppear { prevPoints = clampedPoints }
        .onChange(of: clampedPoints) { newValue in
            let oldValue = prevPoints ?? newValue
            prevPoints = newValue
            if newValue > oldValue {
                withAnimation(.spring(response: 0.35, dampingFraction: 0.5)) {
                    deltaBadge = newValue - oldValue
                    newlyScoredRange = oldValue..<newValue
                }
                DispatchQueue.main.asyncAfter(deadline: .now() + 1.65) {
                    withAnimation(.easeOut(duration: 0.3)) {
                        deltaBadge = 0
                        newlyScoredRange = nil
                    }
                }
            }
        }
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(teamName)
        .accessibilityValue("\(clampedPoints)/\(Self.matchTargetPoints)")
    }
}

private struct StakeBadge: View {
    let stake: Int
    
    var body: some View {
        VStack {
            Text("VALE")
                .font(.caption)
                .fontWeight(.bold)
                .foregroundColor(.white.opacity(0.7))
            Text("\(stake)")
                .font(.system(size: 28, weight: .black, design: .rounded))
                .foregroundColor(.yellow)
        }
        .frame(width: 90, height: 80)
        .background(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .fill(
                    LinearGradient(
                        colors: [Color.yellow.opacity(0.18), Color.black.opacity(0.46)],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
        )
        .overlay(
            RoundedRectangle(cornerRadius: 16)
                .stroke(Color.yellow.opacity(0.6), lineWidth: 2)
                .shadow(color: .yellow.opacity(0.4), radius: 5)
        )
        .shadow(color: .black.opacity(0.26), radius: 12, x: 0, y: 7)
    }
}

private struct StakeInfoView: View {
    let stake: Int

    var body: some View {
        VStack(alignment: .trailing, spacing: 6) {
            StakeBadge(stake: stake)

            if stake > 1 {
                VStack(alignment: .trailing, spacing: 2) {
                    Text("APOSTA EM CURSO")
                    Text("valor da mão: 6, 9, 12...")
                }
                .font(.caption2.weight(.semibold))
                .foregroundColor(.white.opacity(0.72))
                .multilineTextAlignment(.trailing)
                .frame(maxWidth: 180, alignment: .trailing)
            }
        }
    }
}

private struct LogView: View {
    let logs: [String]
    
    var body: some View {
        VStack(alignment: .trailing, spacing: 4) {
            ForEach(logs.suffix(5), id: \.self) { log in
                Text(log)
                    .font(.caption)
                    .foregroundColor(.white.opacity(0.7))
                    .lineLimit(1)
            }
        }
        .padding(12)
        .background(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .fill(.black.opacity(0.34))
        )
        .overlay(
            RoundedRectangle(cornerRadius: 12, style: .continuous)
                .stroke(.white.opacity(0.08), lineWidth: 1)
        )
        .frame(maxWidth: 250)
    }
}

private struct CenterTableView: View {
    let hand: HandState
    let players: [Player]
    let copy: TrucoCopy
    
    var body: some View {
        HStack(spacing: 60) {
            // Vira
            VStack(spacing: 12) {
                Text(copy.text("VIRA", "TURN-UP"))
                    .font(.caption.bold())
                    .foregroundColor(.white.opacity(0.6))
                    .tracking(2)
                if let vira = hand.Vira {
                    CardView(card: vira)
                        .rotationEffect(.degrees(-6))
                } else {
                    CardView(card: Card(Rank: "", Suit: ""), isFaceUp: false)
                }
            }
            
            // Played Cards Layer
            ZStack {
                Circle()
                    .fill(Color.white.opacity(0.04))
                    .frame(width: 160, height: 160)
                
                if let played = hand.RoundCards {
                    let winId = hand.winningCardId
                    ForEach(Array(played.enumerated()), id: \.element.id) { index, pc in
                        let isWinning = (pc.id == winId)
                        let playerName = players.first(where: { $0.playerID == pc.PlayerID })?.Name ?? copy.text("Jogador", "Player")
                        
                        ZStack {
                            CardView(card: pc.Card, isFaceUp: pc.FaceDown != true)
                                .overlay(
                                    RoundedRectangle(cornerRadius: 12)
                                        .stroke(Color.yellow, lineWidth: isWinning ? 3 : 0)
                                        .shadow(color: .yellow, radius: isWinning ? 8 : 0)
                                )
                                .rotationEffect(.degrees(Double(index * 15 - 10)))
                            
                            Text((isWinning ? "🏆 " : "") + playerName.uppercased())
                                .font(.caption2.bold())
                                .foregroundColor(isWinning ? .yellow : .white)
                                .padding(.horizontal, 8)
                                .padding(.vertical, 4)
                                .background(Color.black.opacity(0.8))
                                .clipShape(Capsule())
                                .shadow(color: .black, radius: 2)
                                .offset(y: -65) // Float slightly above the card
                                .zIndex(20)
                        }
                        .offset(x: CGFloat(index * 15 - 5), y: CGFloat(index * -10))
                        .transition(.move(edge: .bottom).combined(with: .opacity))
                        .zIndex(isWinning ? 10 : Double(index))
                    }
                }
            }
            .animation(.spring(response: 0.5, dampingFraction: 0.7), value: hand.RoundCards?.count)
            
            // Manilha
            VStack(spacing: 12) {
                Text(copy.text("MANILHA", "TRUMP"))
                    .font(.caption.bold())
                    .foregroundColor(.white.opacity(0.6))
                    .tracking(2)
                if let manilha = hand.Manilha, manilha != "-" {
                    Text(manilha)
                        .font(.system(size: 38, weight: .black, design: .rounded))
                        .foregroundColor(.yellow)
                        .frame(width: 86, height: 124)
                        .background(Color.yellow.opacity(0.15))
                        .cornerRadius(12)
                        .overlay(
                            RoundedRectangle(cornerRadius: 12)
                                .stroke(Color.yellow, lineWidth: 2)
                                .shadow(color: .yellow, radius: 4)
                        )
                } else {
                    RoundedRectangle(cornerRadius: 12)
                        .fill(Color.white.opacity(0.05))
                        .frame(width: 86, height: 124)
                }
            }
        }
    }
}

private struct OpponentView: View {
    let player: Player
    let relation: GameView.SeatRelation
    let trickPiles: [TrickPile]
    let placement: GameView.TrickPilePlacement
    var revealHand: Bool = false
    
    var body: some View {
        VStack(spacing: 10) {
            HStack(alignment: .center, spacing: 14) {
                if !trickPiles.isEmpty {
                    TrickPilesView(piles: trickPiles, placement: placement)
                }

                HStack(spacing: -24) {
                    if let hand = player.Hand {
                        ForEach(Array(hand.enumerated()), id: \.offset) { _, card in
                            let faceUp = revealHand && !card.Rank.isEmpty
                            CardView(card: faceUp ? card : Card(Rank: "", Suit: ""), isFaceUp: faceUp)
                                .shadow(color: .black.opacity(0.3), radius: 4, x: -2, y: 3)
                        }
                    } else {
                        ForEach(0..<3, id: \.self) { _ in
                            CardView(card: Card(Rank: "", Suit: ""), isFaceUp: false)
                                .shadow(color: .black.opacity(0.3), radius: 4, x: -2, y: 3)
                        }
                    }
                }

                playerBadge(alignment: .center)
            }
        }
    }

    @ViewBuilder
    private func playerBadge(alignment: HorizontalAlignment) -> some View {
        VStack(alignment: alignment, spacing: 6) {
            HStack(spacing: 6) {
                Text(player.Name.uppercased())
                    .font(.subheadline.bold())
                    .foregroundColor(.white)
                    .tracking(1)
                    .padding(.horizontal, 20)
                    .padding(.vertical, 6)
                    .background(Color.black.opacity(0.5))
                    .clipShape(Capsule())

                if player.CPU == true {
                    Text(player.ProvisionalCPU == true ? "CPU*" : "CPU")
                        .font(.caption2.bold())
                        .foregroundColor(.yellow)
                        .padding(.horizontal, 8)
                        .padding(.vertical, 4)
                        .background(Color.black.opacity(0.55))
                        .clipShape(Capsule())
                }
            }

            relationBadge()
        }
    }

    @ViewBuilder
    private func relationBadge() -> some View {
        Text(relation.label)
            .font(.caption2.weight(.bold))
            .foregroundColor(relation.tint)
            .padding(.horizontal, 10)
            .padding(.vertical, 4)
            .background(relation.tint.opacity(0.14))
            .clipShape(Capsule())
    }
}

private struct SideOpponentView: View {
    let player: Player
    let relation: GameView.SeatRelation
    let labelOnTrailingSide: Bool
    let trickPiles: [TrickPile]
    let placement: GameView.TrickPilePlacement

    var body: some View {
        HStack(alignment: .center, spacing: 12) {
            if !trickPiles.isEmpty {
                TrickPilesView(piles: trickPiles, placement: placement)
            }

            if labelOnTrailingSide {
                cardStack
                playerBadge(alignment: .leading)
            } else {
                playerBadge(alignment: .trailing)
                cardStack
            }
        }
    }

    private var cardStack: some View {
        VStack(spacing: -20) {
            ForEach(0..<(player.Hand?.count ?? 3), id: \.self) { _ in
                CardView(card: Card(Rank: "", Suit: ""), isFaceUp: false)
                    .frame(width: 60, height: 88)
            }
        }
    }

    @ViewBuilder
    private func playerBadge(alignment: HorizontalAlignment) -> some View {
        VStack(alignment: alignment, spacing: 6) {
            HStack(spacing: 6) {
                Text(player.Name.uppercased())
                    .font(.caption.bold())
                    .foregroundColor(.white.opacity(0.88))
                    .padding(.horizontal, 12)
                    .padding(.vertical, 6)
                    .background(Color.black.opacity(0.55))
                    .clipShape(Capsule())

                if player.CPU == true {
                    Text(player.ProvisionalCPU == true ? "CPU*" : "CPU")
                        .font(.caption2.bold())
                        .foregroundColor(.yellow)
                        .padding(.horizontal, 7)
                        .padding(.vertical, 3)
                        .background(Color.black.opacity(0.55))
                        .clipShape(Capsule())
                }
            }

            Text(relation.label)
                .font(.caption2.weight(.bold))
                .foregroundColor(relation.tint)
                .padding(.horizontal, 10)
                .padding(.vertical, 4)
                .background(relation.tint.opacity(0.14))
                .clipShape(Capsule())
        }
    }
}

private struct MontePileView: View {
    let title: String
    let count: Int

    var body: some View {
        VStack(spacing: 6) {
            Text(title)
                .font(.caption2.bold())
                .foregroundColor(.yellow.opacity(0.9))
                .tracking(1.5)
            HStack(spacing: -12) {
                ForEach(0..<max(1, min(count, 4)), id: \.self) { _ in
                    CardView(card: Card(Rank: "", Suit: ""), isFaceUp: false)
                        .frame(width: 34, height: 50)
                }
            }
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 6)
        .background(Color.black.opacity(0.25))
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
    }
}

private struct TrickTravelDeckView: View {
    let offset: CGSize
    let progress: CGFloat
    let tie: Bool

    var body: some View {
        ZStack {
            ForEach(0..<3, id: \.self) { index in
                let lead = CGFloat(index)
                let driftX = (lead - 1) * 22
                let driftY = lead * -8
                let scale = 1 - lead * 0.05
                let opacity = tie ? 0.42 : 0.82

                CardView(card: Card(Rank: "", Suit: ""), isFaceUp: false)
                    .frame(width: 84, height: 120)
                    .rotationEffect(.degrees(Double((lead - 1) * 7 + progress * 12)))
                    .offset(
                        x: driftX + offset.width * progress,
                        y: driftY + offset.height * progress
                    )
                    .scaleEffect(scale + progress * 0.08)
                    .opacity(opacity)
                    .shadow(color: .black.opacity(0.35), radius: 12, x: 0, y: 6)
            }
        }
        .overlay(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .stroke(Color.white.opacity(0.12), lineWidth: 1)
        )
    }
}

private struct TrickResultToast: View {
    let localTeam: Int
    let winnerTeam: Int
    let tie: Bool

    var body: some View {
        VStack(spacing: 10) {
            if tie {
                Text("Empate")
                    .font(.caption.bold())
                    .foregroundColor(.white.opacity(0.8))
                    .tracking(2)
                Text("😐")
                    .font(.system(size: 54))
            } else if winnerTeam == localTeam {
                Text("Você venceu")
                    .font(.headline.weight(.heavy))
                    .foregroundColor(.green)
                    .tracking(1.5)
                Text("a vaza")
                    .font(.caption.bold())
                    .foregroundColor(.white.opacity(0.8))
            } else {
                Text("Eles venceram")
                    .font(.headline.weight(.heavy))
                    .foregroundColor(.red)
                    .tracking(1.5)
                Text("a vaza")
                    .font(.caption.bold())
                    .foregroundColor(.white.opacity(0.8))
            }
        }
        .padding(.horizontal, 18)
        .padding(.vertical, 14)
        .background(.black.opacity(0.82))
        .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 22, style: .continuous)
                .stroke(Color.white.opacity(0.14), lineWidth: 1)
        )
        .shadow(color: .black.opacity(0.3), radius: 20, x: 0, y: 10)
        .offset(y: 8)
    }
}

private struct TrickPilesView: View {
    let piles: [TrickPile]
    let placement: GameView.TrickPilePlacement

    var body: some View {
        ZStack {
            ForEach(Array(piles.enumerated()), id: \.offset) { index, pile in
                TrickPileCardView(
                    sequence: index + 1,
                    count: pile.Cards?.count ?? 0,
                    placement: placement
                )
                .offset(placement.offset(for: index, count: piles.count))
                .rotationEffect(.degrees(placement.rotation(for: index, count: piles.count)))
                .transition(.scale.combined(with: .opacity))
                .zIndex(Double(index))
            }
        }
        .frame(width: placement.panelSize.width, height: placement.panelSize.height)
        .padding(8)
        .background(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .fill(
                    LinearGradient(
                        colors: [
                            Color.black.opacity(0.42),
                            Color.black.opacity(0.18),
                            Color.green.opacity(0.08)
                        ],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
        )
        .overlay(
            RoundedRectangle(cornerRadius: 18, style: .continuous)
                .stroke(Color.white.opacity(0.08), lineWidth: 1)
        )
    }
}

private struct TrickPileCardView: View {
    let sequence: Int
    let count: Int
    let placement: GameView.TrickPilePlacement

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Text("\(sequence)")
                    .font(.caption2.weight(.black))
                    .foregroundColor(.black)
                    .frame(width: 18, height: 18)
                    .background(Color.yellow)
                    .clipShape(Circle())

                Spacer(minLength: 0)

                Text("\(count)")
                    .font(.caption2.weight(.bold))
                    .foregroundColor(.white.opacity(0.88))
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(Color.white.opacity(0.08))
                    .clipShape(Capsule())
            }

            ZStack {
                ForEach(0..<max(1, min(count, 4)), id: \.self) { index in
                    CardView(card: Card(Rank: "", Suit: ""), isFaceUp: false)
                        .frame(width: placement.cardSize.width, height: placement.cardSize.height)
                        .offset(x: CGFloat(index) * 5, y: CGFloat(index) * -4)
                        .rotationEffect(.degrees(Double(index) * 2.5))
                        .shadow(color: .black.opacity(0.25), radius: 4, x: 0, y: 2)
                }
            }
        }
        .padding(10)
        .frame(width: placement.cardSize.width + 34, height: placement.cardSize.height + 42)
        .background(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .fill(
                    LinearGradient(
                        colors: [
                            Color.white.opacity(0.08),
                            Color.white.opacity(0.02)
                        ],
                        startPoint: .topLeading,
                        endPoint: .bottomTrailing
                    )
                )
        )
        .overlay(
            RoundedRectangle(cornerRadius: 16, style: .continuous)
                .stroke(Color.yellow.opacity(0.26), lineWidth: 1)
        )
    }
}

private struct PlayerHandView: View {
    let player: Player
    let isMyTurn: Bool
    let isMaoDeFerro: Bool
    let canFaceDown: Bool
    let copy: TrucoCopy
    let trickPiles: [TrickPile]
    let placement: GameView.TrickPilePlacement
    @EnvironmentObject var store: TrucoAppStore
    
    @State private var hoveredCardIndex: Int?
    
    var body: some View {
        HStack(alignment: .bottom, spacing: 18) {
            if !trickPiles.isEmpty {
                TrickPilesView(piles: trickPiles, placement: placement)
                    .padding(.bottom, 12)
            }

            VStack(spacing: 20) {
                if isMyTurn {
                    Text(copy.text("SUA VEZ", "YOUR TURN"))
                        .font(.caption.bold())
                        .foregroundColor(Color(red: 0.35, green: 0.21, blue: 0.12))
                        .tracking(1.5)
                        .padding(.horizontal, 16)
                        .padding(.vertical, 6)
                        .background(Color.yellow)
                        .clipShape(Capsule())
                        .shadow(color: .yellow.opacity(0.4), radius: 8)
                }
                
                HStack(spacing: 16) {
                    if let hand = player.Hand {
                        ForEach(Array(hand.enumerated()), id: \.offset) { index, card in
                            let faceUp = !card.Rank.isEmpty && !isMaoDeFerro
                            VStack(spacing: 8) {
                                CardView(card: card, isFaceUp: faceUp)
                                    .offset(y: hoveredCardIndex == index ? -30 : 0)
                                    .animation(.interactiveSpring(response: 0.3, dampingFraction: 0.6), value: hoveredCardIndex)
                                    .onHover { isHovered in
                                        if isHovered && isMyTurn {
                                            hoveredCardIndex = index
                                        } else if hoveredCardIndex == index {
                                            hoveredCardIndex = nil
                                        }
                                    }
                                    .onTapGesture {
                                        if isMyTurn {
                                            store.dispatchGameAction(action: "play", cardIndex: index)
                                        }
                                    }

                                if isMyTurn && canFaceDown && faceUp {
                                    Button(copy.text("Virada", "Face down")) {
                                        store.dispatchGameAction(action: "play", cardIndex: index, faceDown: true)
                                    }
                                    .buttonStyle(.bordered)
                                    .controlSize(.small)
                                    .tint(.white.opacity(0.25))
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}
