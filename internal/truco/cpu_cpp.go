package truco

/*
#cgo CFLAGS: -I${SRCDIR}/../../native/ai-engine/include
#cgo LDFLAGS: -L${SRCDIR}/../../native/ai-engine -Wl,-rpath,${SRCDIR}/../../native/ai-engine -ltruco_ai -lstdc++

#include <stdlib.h>
#include "truco_ai.h"

static int* truco_alloc_ints(int len) {
    return (int*)malloc(sizeof(int) * (size_t)(len > 0 ? len : 1));
}

// Helper to allocate arrays for hand cards
static void fill_ai_state(
    TrucoAIState* s,
    int manilha, int vira_suit, int vira_rank,
    int stake, int round,
    int our_wins, int their_wins,
    int pending_raise, int truco_by_team,
    int our_score, int their_score, int match_target, int match_finished,
    int my_id, int my_team, int turn_player, int can_ask_truco,
    const int* hand_suits, const int* hand_ranks, int hand_len,
    const int* tbl_suits, const int* tbl_ranks,
    const int* tbl_pids, const int* tbl_teams, const int* tbl_face_down, int tbl_len,
    int is_mao_de_ferro,
    int num_players, int round1_status, int remaining_after_me,
    int partner_still_to_play, int opponent_still_to_play,
    int partner_signal_strength, int partner_signal_intent
) {
    s->manilha = manilha;
    s->vira_suit = vira_suit;
    s->vira_rank = vira_rank;
    s->stake = stake;
    s->round = round;
    s->our_trick_wins = our_wins;
    s->their_trick_wins = their_wins;
    s->pending_raise_for = pending_raise;
    s->truco_by_team = truco_by_team;
    s->our_match_score = our_score;
    s->their_match_score = their_score;
    s->match_target = match_target;
    s->match_finished = match_finished;
    s->my_player_id = my_id;
    s->my_team = my_team;
    s->turn_player = turn_player;
    s->can_ask_truco = can_ask_truco ? 1 : 0;
    s->hand_suits = hand_suits;
    s->hand_ranks = hand_ranks;
    s->hand_len = hand_len;
    s->table_suits = tbl_suits;
    s->table_ranks = tbl_ranks;
    s->table_player_ids = tbl_pids;
    s->table_teams = tbl_teams;
    s->table_face_down = tbl_face_down;
    s->table_len = tbl_len;
    s->is_mao_de_ferro = is_mao_de_ferro ? 1 : 0;
    s->num_players = num_players;
    s->round1_status = round1_status;
    s->remaining_after_me = remaining_after_me;
    s->partner_still_to_play = partner_still_to_play ? 1 : 0;
    s->opponent_still_to_play = opponent_still_to_play ? 1 : 0;
    s->partner_signal_strength = partner_signal_strength;
    s->partner_signal_intent = partner_signal_intent;
}

// sizeof(TrucoAIState) as THIS package's header sees it (cgo exposes no
// portable sizeof for an anonymous typedef struct, so compute it in C).
static int truco_binding_state_size(void) {
    return (int)sizeof(TrucoAIState);
}
*/
import "C"
import (
	"log"
	"sync"
	"unsafe"
)

// cppEngineABI is true when the loaded libtruco_ai.so was built from the same
// TrucoAIState layout as this package. A stale library — e.g. an old copy in
// /usr/local/lib picked up because `make -C native/ai-engine` was not run in
// this checkout — reads shifted fields and segfaults inside truco_ai_decide
// (issue #348). Refuse it and let the Go heuristic decide instead. A library
// older than this check fails to load outright ("undefined symbol:
// truco_ai_abi_version"), which is also loud instead of a random crash.
var cppEngineABI = C.truco_ai_abi_version() == C.TRUCO_AI_ABI_VERSION &&
	int(C.truco_ai_state_size()) == int(C.truco_binding_state_size())

var warnStaleEngineOnce sync.Once

// bindingStateSize is sizeof(TrucoAIState) per this package's header.
func bindingStateSize() int { return int(C.truco_binding_state_size()) }

// engineABIInfo reports (library version, library sizeof, binding version, binding sizeof).
func engineABIInfo() (libVer, libSize, bindVer, bindSize int) {
	return int(C.truco_ai_abi_version()), int(C.truco_ai_state_size()), int(C.TRUCO_AI_ABI_VERSION), bindingStateSize()
}

func warnStaleEngine() {
	warnStaleEngineOnce.Do(func() {
		libVer, libSize, bindVer, bindSize := engineABIInfo()
		log.Printf("truco: libtruco_ai ABI mismatch (library v%d/%d bytes, binding v%d/%d bytes); using the Go CPU heuristic — rebuild with `make -C native/ai-engine`",
			libVer, libSize, bindVer, bindSize)
	})
}

// rankToC converts a Go Rank to C enum value (0-9)
func rankToC(r Rank) int {
	switch r {
	case R4:
		return 0
	case R5:
		return 1
	case R6:
		return 2
	case R7:
		return 3
	case RQ:
		return 4
	case RJ:
		return 5
	case RK:
		return 6
	case RA:
		return 7
	case R2:
		return 8
	case R3:
		return 9
	}
	return 0
}

// suitToC converts a Go Suit to C enum value (0-3)
func suitToC(s Suit) int {
	switch s {
	case Diamonds:
		return 0
	case Spades:
		return 1
	case Hearts:
		return 2
	case Clubs:
		return 3
	}
	return 0
}

// CPUPersonality determines which strategy the C++ AI uses for a given CPU player.
// Personality 0 = Hybrid: each CPU gets unique random weights mixing all 4 strategies.
// Personalities 1-3 can be used for testing specific behaviors.
func cpuPersonality(playerID int) int {
	return 0 // Hybrid for all — unique weights generated from playerID in C++
}

// DecideCPUActionCpp delegates the CPU decision to the C++ AI engine.
// Falls back to the pure-Go heuristic if the native library is stale (ABI
// mismatch) or cannot decide.
func DecideCPUActionCpp(g *Game, playerID int) CPUAction {
	if !cppEngineABI {
		warnStaleEngine()
		return DecideCPUAction(g, playerID)
	}
	snap := g.Snapshot(playerID)
	if snap.Variant.Normalize().IsMineiro() {
		// O motor C++ assume vira/manilha dinâmica e a escada paulista;
		// no mineiro quem decide é a heurística Go ciente da variante.
		return DecideCPUAction(g, playerID)
	}
	team := g.TeamOfPlayer(playerID)
	cards := g.HandCards(playerID)
	if len(cards) == 0 {
		// Já jogou a última carta e o adversário subiu a aposta: quem decide
		// é a heurística Go (o motor C++ não recebe mão vazia) — correr no
		// automático entregava até mão aberta com o zap na 3ª vaza.
		if snap.CurrentHand.PendingRaiseFor == team {
			return DecideCPUAction(g, playerID)
		}
		return CPUAction{Kind: "refuse"}
	}
	if snap.CurrentHand.MaoDeOnzePending || snap.CurrentHand.IsMaoDeFerro {
		return DecideCPUAction(g, playerID)
	}

	// Build hand arrays
	handSuits := make([]C.int, len(cards))
	handRanks := make([]C.int, len(cards))
	for i, c := range cards {
		handSuits[i] = C.int(suitToC(c.Suit))
		handRanks[i] = C.int(rankToC(c.Rank))
	}

	// Build table card arrays (include face-down cards with flag so C++ knows the table is non-empty).
	tableCards := snap.CurrentHand.RoundCards
	tblSuits := make([]C.int, 0, len(tableCards))
	tblRanks := make([]C.int, 0, len(tableCards))
	tblPids := make([]C.int, 0, len(tableCards))
	tblTeams := make([]C.int, 0, len(tableCards))
	tblFaceDown := make([]C.int, 0, len(tableCards))
	for _, pc := range tableCards {
		faceDown := pc.FaceDown || pc.Card.Rank == ""
		suitVal := 0
		rankVal := 0
		fdFlag := 0
		if faceDown {
			fdFlag = 1
		} else {
			suitVal = suitToC(pc.Card.Suit)
			rankVal = rankToC(pc.Card.Rank)
		}
		tblSuits = append(tblSuits, C.int(suitVal))
		tblRanks = append(tblRanks, C.int(rankVal))
		tblPids = append(tblPids, C.int(pc.PlayerID))
		tblTeams = append(tblTeams, C.int(teamForPlayer(snap.Players, pc.PlayerID)))
		tblFaceDown = append(tblFaceDown, C.int(fdFlag))
	}

	// cgo requires valid pointers; &slice[0] panics on empty slices, which is
	// the normal state on the first play of every hand. The arrays are also
	// C-allocated because the C state struct stores them beyond the call, and
	// cgo forbids passing Go pointers to unpinned Go memory (and Go pointers
	// inside a Go struct passed to C).
	cIntSlice := func(values []C.int) *C.int {
		if len(values) == 0 {
			return nil
		}
		out := C.truco_alloc_ints(C.int(len(values)))
		header := (*[1 << 30]C.int)(unsafe.Pointer(out))[:len(values):len(values)]
		copy(header, values)
		return out
	}
	handSuitsPtr := cIntSlice(handSuits)
	defer C.free(unsafe.Pointer(handSuitsPtr))
	handRanksPtr := cIntSlice(handRanks)
	defer C.free(unsafe.Pointer(handRanksPtr))
	tblSuitsPtr := cIntSlice(tblSuits)
	defer C.free(unsafe.Pointer(tblSuitsPtr))
	tblRanksPtr := cIntSlice(tblRanks)
	defer C.free(unsafe.Pointer(tblRanksPtr))
	tblPidsPtr := cIntSlice(tblPids)
	defer C.free(unsafe.Pointer(tblPidsPtr))
	tblTeamsPtr := cIntSlice(tblTeams)
	defer C.free(unsafe.Pointer(tblTeamsPtr))
	tblFaceDownPtr := cIntSlice(tblFaceDown)
	defer C.free(unsafe.Pointer(tblFaceDownPtr))

	// Determine truco_by_team and refined trick/partner context
	trucoByTeam := -1
	if snap.CurrentHand.TrucoByTeam >= 0 && snap.CurrentHand.TrucoByTeam <= 1 {
		trucoByTeam = snap.CurrentHand.TrucoByTeam
	}
	ctx := buildTrickContext(snap, g, playerID, team)
	partnerStill := 0
	if ctx.partnerStillToPlay {
		partnerStill = 1
	}
	oppStill := 0
	if ctx.opponentStillToPlay {
		oppStill = 1
	}
	sigStrength := 0
	sigIntent := 0
	if ctx.hasPartnerSig {
		sigStrength = int(ctx.partnerSig.Strength)
		sigIntent = int(ctx.partnerSig.Intent)
	}

	isMaoDeFerro := 0
	if snap.CurrentHand.IsMaoDeFerro {
		isMaoDeFerro = 1
	}

	// Fill the C struct
	var cs C.TrucoAIState
	C.fill_ai_state(
		&cs,
		C.int(rankToC(snap.CurrentHand.Manilha)),
		C.int(suitToC(snap.CurrentHand.Vira.Suit)),
		C.int(rankToC(snap.CurrentHand.Vira.Rank)),
		C.int(snap.CurrentHand.Stake),
		C.int(snap.CurrentHand.Round),
		C.int(snap.CurrentHand.TrickWins[team]),
		C.int(snap.CurrentHand.TrickWins[1-team]),
		C.int(snap.CurrentHand.PendingRaiseFor),
		C.int(trucoByTeam),
		C.int(snap.MatchPoints[team]),
		C.int(snap.MatchPoints[1-team]),
		C.int(TargetPoints),
		C.int(0), // matchFinished not relevant for per-turn decision
		C.int(playerID),
		C.int(team),
		C.int(snap.TurnPlayer),
		C.int(0), // canAskTruco computed below
		handSuitsPtr,
		handRanksPtr,
		C.int(len(cards)),
		tblSuitsPtr,
		tblRanksPtr,
		tblPidsPtr,
		tblTeamsPtr,
		tblFaceDownPtr,
		C.int(len(tblSuits)),
		C.int(isMaoDeFerro),
		C.int(ctx.numPlayers),
		C.int(ctx.round1Status),
		C.int(ctx.remainingAfterMe),
		C.int(partnerStill),
		C.int(oppStill),
		C.int(sigStrength),
		C.int(sigIntent),
	)
	cs.can_ask_truco = 0
	if g.CanAskTrucoByPlayer(playerID) {
		cs.can_ask_truco = 1
	}

	// Call C++ engine
	personality := cpuPersonality(playerID)
	result := C.truco_ai_decide(C.int(personality), &cs)

	// Convert result back
	switch int(result.kind) {
	case 0:
		return CPUAction{Kind: "play", CardIndex: int(result.card_index)}
	case 1:
		// The game rejects face-down plays before the second trick; fall back
		// to a face-up play of the same card instead of stalling the table.
		if snap.CurrentHand.Round < 2 {
			return CPUAction{Kind: "play", CardIndex: int(result.card_index)}
		}
		return CPUAction{Kind: "play_facedown", CardIndex: int(result.card_index)}
	case 2:
		return CPUAction{Kind: "ask_truco"}
	case 3:
		return CPUAction{Kind: "raise"}
	case 4:
		return CPUAction{Kind: "accept"}
	case 5:
		return CPUAction{Kind: "refuse"}
	}

	// Fallback
	return CPUAction{Kind: "play", CardIndex: 0}
}

// CPUPersonalityName returns the name of the strategy assigned to a CPU player.
func CPUPersonalityName(playerID int) string {
	if !cppEngineABI {
		return "Go heuristic (stale libtruco_ai)"
	}
	personality := cpuPersonality(playerID)
	name := C.truco_ai_personality_name(C.int(personality))
	return C.GoString(name)
}
