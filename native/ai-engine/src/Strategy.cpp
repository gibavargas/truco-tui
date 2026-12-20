#include "Strategy.hpp"
#include <algorithm>
#include <memory>

namespace truco {

namespace {
// Mirror Go PartnerStrength / PartnerIntent constants
constexpr int kSigStrengthWeak    = 1;
constexpr int kSigStrengthMedium  = 2;
constexpr int kSigStrengthStrong  = 3;
constexpr int kSigStrengthManilha = 4;

constexpr int kSigIntentTruco    = 1;
constexpr int kSigIntentFold     = 2;
constexpr int kSigIntentFaceDown = 3;
constexpr int kSigIntentCover    = 4;
} // namespace

// === Shared Utilities ===

int Strategy::weakestCard(const std::vector<Card>& hand, Rank manilha) const {
    int idx = 0;
    int best = hand[0].power(manilha);
    for (int i = 1; i < (int)hand.size(); i++) {
        int p = hand[i].power(manilha);
        if (p < best) { best = p; idx = i; }
    }
    return idx;
}

int Strategy::strongestCard(const std::vector<Card>& hand, Rank manilha) const {
    int idx = 0;
    int best = hand[0].power(manilha);
    for (int i = 1; i < (int)hand.size(); i++) {
        int p = hand[i].power(manilha);
        if (p > best) { best = p; idx = i; }
    }
    return idx;
}

int Strategy::middleCard(const std::vector<Card>& hand, Rank manilha) const {
    std::vector<std::pair<int,int>> sorted; // (power, originalIdx)
    for (int i = 0; i < (int)hand.size(); i++) {
        sorted.push_back({hand[i].power(manilha), i});
    }
    std::sort(sorted.begin(), sorted.end());
    return sorted[sorted.size() / 2].second;
}

int Strategy::lowestWinningCard(const std::vector<Card>& hand, Rank manilha, int minPower) const {
    int idx = -1;
    int best = 1000;
    for (int i = 0; i < (int)hand.size(); i++) {
        int p = hand[i].power(manilha);
        if (p <= minPower) continue;
        if (p < best) { best = p; idx = i; }
    }
    return idx;
}

int Strategy::tyingCard(const std::vector<Card>& hand, Rank manilha, int targetPower) const {
    for (int i = 0; i < (int)hand.size(); i++) {
        if (hand[i].power(manilha) == targetPower) return i;
    }
    return -1;
}

HandQuality Strategy::effectiveTeamQuality(const GameState& state, const HandQuality& own) const {
    HandQuality eff = own;
    switch (state.partnerSignalStrength) {
        case kSigStrengthManilha:
            eff.score += 3.5;
            eff.manilhas += 1;
            break;
        case kSigStrengthStrong:
            eff.score += 2.2;
            break;
        case kSigStrengthMedium:
            eff.score += 0.8;
            break;
        case kSigStrengthWeak:
            eff.score = std::max(0.0, eff.score - 1.5);
            break;
        default:
            break;
    }
    return eff;
}

Decision Strategy::defaultPlay(const GameState& state, double faceDownAggression) {
    TableLead lead = analyzeTable(state);
    int weak = weakestCard(state.myHand, state.manilha);
    int strong = strongestCard(state.myHand, state.manilha);
    int weakPower = state.myHand[weak].power(state.manilha);
    int strongPower = state.myHand[strong].power(state.manilha);

    bool canFaceDown = (state.round >= 2 && !state.isMaoDeFerro);
    // Regra oficial de empates (espelha o motor Go): 1ª vaza empatada → a 2ª
    // decide; 1ª vaza nossa e empate na 2ª ou na 3ª → a mão é nossa (ela nem
    // chega à 3ª quando a 2ª empata); 1ª e 2ª empatadas → a 3ª decide.
    bool tieWinsHand = (state.round1Status == 0 && state.round >= 2);
    // 1ª empatada: empatar a 2ª mantém a mão viva (a 3ª decide) em vez de
    // entregá-la a quem vencer a 2ª; na 3ª após duas empatadas, empatar cancela
    // a mão (0 pontos em vez de entregar o ponto ao adversário).
    bool tieKeepsAlive = (state.round == 2 && state.round1Status == 2);
    bool tieCancelsHand = (state.round == 3 && state.round1Status == 2);
    bool mustWinTrick = (state.round == 3) || (state.round == 2 && (state.round1Status == 1 || state.round1Status == 2));

    // === Single card left ===
    if (state.myHand.size() == 1) {
        if (canFaceDown && lead.hasCards) {
            if (lead.leadingTeam == state.myTeam && state.remainingAfterMe == 0) {
                return {Decision::PLAY_FACEDOWN, 0};
            }
            if (lead.leadingTeam != state.myTeam && lead.bestPower >= 0) {
                bool canBeat = strongPower > lead.bestPower;
                bool canTieToWin = (tieWinsHand || tieCancelsHand) && strongPower == lead.bestPower;
                if (!canBeat && !canTieToWin && !state.partnerStillToPlay) {
                    return {Decision::PLAY_FACEDOWN, 0};
                }
            }
        }
        return {Decision::PLAY, 0};
    }

    // All cards on table are face-down (power 0): win cheaply face-up with weakest card.
    if (lead.hasCards && lead.bestPower < 0) {
        return {Decision::PLAY, weak};
    }

    // === No cards on table — opening a trick ===
    if (!lead.hasCards) {
        // Round 2 after winning Round 1 ("fizemos a primeira"):
        // Classic Truco Paulista spot to lead face-down with a weak card to preserve
        // our strong card for Round 3 (or let strong partner decide) and bait Truco.
        if (canFaceDown && state.round == 2 && state.round1Status == 0) {
            if (state.numPlayers == 2) {
                // 1x1: a carta virada entrega a 2ª vaza de graça e joga a mão para
                // a 3ª, disputada por uma carta só — quem abre com a mais forte tem
                // duas chances de fechar. Espelha chooseCardToPlay no Go.
                return {Decision::PLAY, strong};
            }
            bool partnerFirepower = (state.partnerSignalStrength >= kSigStrengthStrong) ||
                                    (state.partnerSignalIntent == kSigIntentFaceDown) ||
                                    (state.partnerSignalIntent == kSigIntentCover);
            bool hasStrongBackup = (strongPower >= 9 && weakPower <= 6);
            if (partnerFirepower || (hasStrongBackup && (strongPower >= 100 || random() < faceDownAggression))) {
                return {Decision::PLAY_FACEDOWN, weak};
            }
        }

        // Round 2 after Round 1 tie ("cangou a primeira"): winner of Round 2 wins the hand!
        if (state.round == 2 && state.round1Status == 2) {
            return {Decision::PLAY, strong};
        }

        // Round 2 after losing Round 1: must win this trick
        if (state.round == 2 && state.round1Status == 1) {
            if (state.partnerSignalStrength == kSigStrengthManilha && strongPower < 100 && weakPower <= 6) {
                return {Decision::PLAY, weak};
            }
            return {Decision::PLAY, strong};
        }

        // Round 1 opening
        if (state.round == 1 && state.myHand.size() >= 3) {
            if (state.partnerSignalStrength == kSigStrengthWeak && strongPower >= 9) {
                return {Decision::PLAY, middleCard(state.myHand, state.manilha)};
            }
            double r = random();
            // Abertura: quase sempre a do meio (calibrado no harness Go); a forte
            // só de vez em quando, a fraca nunca de cara no 1x1/2x2.
            if (r < 0.08) return {Decision::PLAY, strong};
            return {Decision::PLAY, middleCard(state.myHand, state.manilha)};
        }
        return {Decision::PLAY, weak};
    }

    // === Our team is winning the trick ===
    if (lead.leadingTeam == state.myTeam) {
        // If partner leads with a low card and opponent still plays after us in a decisive trick, cover it
        if (state.opponentStillToPlay && lead.bestPower <= 6 && mustWinTrick) {
            int cover = lowestWinningCard(state.myHand, state.manilha, lead.bestPower);
            if (cover >= 0 && state.myHand[cover].power(state.manilha) >= 8) {
                return {Decision::PLAY, cover};
            }
        }

        // Smart face-down discard when team already secured the trick
        if (canFaceDown) {
            if (state.remainingAfterMe == 0) {
                return {Decision::PLAY_FACEDOWN, weak};
            }
            if (lead.bestPower >= 100 || (lead.bestPower >= 9 && state.round1Status == 0)) {
                return {Decision::PLAY_FACEDOWN, weak};
            }
            if (state.partnerSignalIntent == kSigIntentFaceDown) {
                return {Decision::PLAY_FACEDOWN, weak};
            }
            if (weakPower <= 5 && random() < faceDownAggression) {
                return {Decision::PLAY_FACEDOWN, weak};
            }
        }
        return {Decision::PLAY, weak};
    }

    // === Opponent is winning (or tied) ===
    int winner = lowestWinningCard(state.myHand, state.manilha, lead.bestPower);
    int tying = (tieWinsHand || tieKeepsAlive) ? tyingCard(state.myHand, state.manilha, lead.bestPower) : -1;

    // Last to act ("pé"): take the win/tie immediately or concede face-down
    if (state.remainingAfterMe == 0) {
        if (winner >= 0) return {Decision::PLAY, winner};
        if (tying >= 0) return {Decision::PLAY, tying};
        // Virada não empata: na 2ª vaza, se a fraca empataria a mesa a nosso
        // favor (mão nossa ou 1ª empatada), jogá-la aberta vale mais que a
        // virada; tendo perdido a 1ª, empatar entrega a mão do mesmo jeito.
        if (canFaceDown && !((tieWinsHand || tieKeepsAlive) && weakPower == lead.bestPower)) return {Decision::PLAY_FACEDOWN, weak};
        return {Decision::PLAY, weak};
    }

    // Partner still to play and claimed Manilha / Cover: save our manilha in R1 or safe R2
    if (state.partnerStillToPlay &&
        (state.partnerSignalStrength == kSigStrengthManilha || state.partnerSignalIntent == kSigIntentCover)) {
        if (state.round == 1 || (state.round == 2 && state.round1Status == 0)) {
            if (winner < 0 || state.myHand[winner].power(state.manilha) >= 100) {
                if (canFaceDown) return {Decision::PLAY_FACEDOWN, weak};
                return {Decision::PLAY, weak};
            }
        }
    }

    if (winner < 0 && tying >= 0) {
        return {Decision::PLAY, tying};
    }

    if (winner >= 0) {
        int p = state.myHand[winner].power(state.manilha);
        if (canFaceDown && state.round == 2 && state.round1Status == 0 && state.opponentStillToPlay && p >= 103 && weakPower <= 6) {
            if (state.partnerSignalIntent == kSigIntentFaceDown) {
                return {Decision::PLAY_FACEDOWN, weak};
            }
        }
        // Mata com a menor carta que ganha — sempre (guardar a manilha abrindo
        // mão da 1ª vaza custa a vaza e o direito de pedir truco).
        return {Decision::PLAY, winner};
    }

    // Cannot win or beneficially tie: concede face-down in Round >= 2 to hide info
    if (canFaceDown) {
        return {Decision::PLAY_FACEDOWN, weak};
    }
    return {Decision::PLAY, weak};
}

// === Balanced ===

Decision BalancedStrategy::decide(const GameState& state) {
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    HandQuality hq = effectiveTeamQuality(state, own);

    if (state.pendingRaiseFor == state.myTeam) {
        return respondToRaise(state, hq);
    }
    if (state.canAskTruco && shouldAskTruco(state, hq)) {
        return {Decision::ASK_TRUCO, -1};
    }

    return defaultPlay(state, 0.55);
}

Decision BalancedStrategy::respondToRaise(const GameState& state, const HandQuality& hq) {
    int stake = state.stake;
    HandQuality own = evaluateHand(state.myHand, state.manilha);

    if (state.partnerSignalIntent == kSigIntentFold) {
        if (own.manilhas >= 2) return {Decision::ACCEPT, -1};
        if (state.ourTrickWins > state.theirTrickWins && own.manilhas >= 1 && stake <= 6) return {Decision::ACCEPT, -1};
        return {Decision::REFUSE, -1};
    }

    if (hq.manilhas >= 3 && stake <= 6) return {Decision::RAISE, -1};
    if (hq.manilhas >= 2 && stake <= 3) return {Decision::RAISE, -1};
    if (state.partnerSignalStrength == kSigStrengthManilha && own.manilhas >= 1 && stake <= 6) return {Decision::RAISE, -1};

    if (state.partnerSignalStrength == kSigStrengthManilha && stake <= 6) return {Decision::ACCEPT, -1};
    if (state.partnerSignalIntent == kSigIntentTruco && stake <= 6 && hq.score >= 3.0) return {Decision::ACCEPT, -1};
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas == 0 && state.ourTrickWins <= state.theirTrickWins && stake > 1) {
        return {Decision::REFUSE, -1};
    }

    if (hq.manilhas >= 1 && stake <= 6) return {Decision::ACCEPT, -1};
    if (hq.highCards >= 2 && stake <= 3) return {Decision::ACCEPT, -1};
    if (state.ourTrickWins > state.theirTrickWins && stake <= 9) return {Decision::ACCEPT, -1};
    if (stake <= 3 && state.round <= 2 && (hq.manilhas >= 1 || hq.highCards >= 2 || hq.score >= 3.2)) return {Decision::ACCEPT, -1};
    // Primeiro pedido da mao (truco na 1a vaza): pagar pra ver com
    // frequencia razoavel mesmo sem manilha. Correr de todo truco na
    // primeira entrega o ponto inicial e torna o blefe sempre dominante
    // (bug reportado em 19/12/2026). Espelha shouldAcceptRaise no Go.
    if (stake == 1 && state.round == 1 &&
        !(state.theirMatchScore + 3 >= 12 && state.theirMatchScore + 1 < 12)) {
        if (hq.score >= 1.8) return {Decision::ACCEPT, -1};
        if (random() < 0.30) return {Decision::ACCEPT, -1};
    }
    if (stake <= 3 && state.partnerSignalStrength != kSigStrengthWeak && random() < 0.30) return {Decision::ACCEPT, -1};
    return {Decision::REFUSE, -1};
}

bool BalancedStrategy::shouldAskTruco(const GameState& state, const HandQuality& hq) {
    if (state.stake >= 12) return false;
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    if (state.partnerSignalIntent == kSigIntentFold && own.manilhas < 2) return false;
    if (state.partnerSignalIntent == kSigIntentTruco && state.stake <= 6 && (hq.score >= 3.0 || state.partnerSignalStrength >= kSigStrengthStrong)) return true;
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas < 2 && state.ourTrickWins <= state.theirTrickWins) return false;

    if (hq.manilhas >= 3) return true;
    if (hq.manilhas >= 2 && state.stake <= 3) return true;
    if (state.ourTrickWins > state.theirTrickWins && hq.score >= 5.0 && state.stake <= 3) return true;
    if (state.round1Status == 0 && hq.score >= 5.5 && state.stake == 1) return true;
    if (state.stake == 1 && state.round == 1 && state.partnerSignalStrength != kSigStrengthWeak && random() < 0.10) return true;
    return false;
}

// === Aggressive ===

Decision AggressiveStrategy::decide(const GameState& state) {
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    HandQuality hq = effectiveTeamQuality(state, own);

    if (state.pendingRaiseFor == state.myTeam) {
        return respondToRaise(state, hq);
    }
    if (state.canAskTruco && shouldAskTruco(state, hq)) {
        return {Decision::ASK_TRUCO, -1};
    }

    return defaultPlay(state, 0.75);
}

Decision AggressiveStrategy::respondToRaise(const GameState& state, const HandQuality& hq) {
    int stake = state.stake;
    HandQuality own = evaluateHand(state.myHand, state.manilha);

    if (state.partnerSignalIntent == kSigIntentFold && own.manilhas < 2) {
        if (state.ourTrickWins > state.theirTrickWins && stake <= 3) return {Decision::ACCEPT, -1};
        return {Decision::REFUSE, -1};
    }

    if (stake <= 6 && hq.manilhas >= 2) return {Decision::RAISE, -1};
    if (hq.manilhas >= 1 && hq.highCards >= 1 && stake <= 6) return {Decision::RAISE, -1};
    if (state.partnerSignalIntent == kSigIntentTruco && stake <= 6 && hq.score >= 3.5) return {Decision::RAISE, -1};

    if (hq.manilhas >= 1) return {Decision::ACCEPT, -1};
    if (hq.highCards >= 2 && stake <= 6) return {Decision::ACCEPT, -1};
    if (state.ourTrickWins > state.theirTrickWins) return {Decision::ACCEPT, -1};
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas == 0 && stake > 1) return {Decision::REFUSE, -1};
    // Primeiro pedido: nao fugir sempre (ver BalancedStrategy).
    if (stake == 1 && state.round == 1 &&
        !(state.theirMatchScore + 3 >= 12 && state.theirMatchScore + 1 < 12)) {
        if (hq.score >= 1.8 || random() < 0.40) return {Decision::ACCEPT, -1};
    }
    if (stake <= 6 && random() < 0.25) return {Decision::ACCEPT, -1};
    if (stake <= 3 && random() < 0.15) return {Decision::RAISE, -1};
    return {Decision::REFUSE, -1};
}

bool AggressiveStrategy::shouldAskTruco(const GameState& state, const HandQuality& hq) {
    if (state.stake >= 12) return false;
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    if (state.partnerSignalIntent == kSigIntentFold && own.manilhas < 2) return false;
    if (state.partnerSignalIntent == kSigIntentTruco && state.stake <= 6) return true;
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas < 1 && state.ourTrickWins <= state.theirTrickWins) return false;

    if (hq.manilhas >= 2) return true;
    if (hq.manilhas >= 1 && hq.highCards >= 1 && state.stake <= 3) return true;
    if (hq.highCards >= 2 && state.stake <= 3) return true;
    if (state.ourTrickWins > state.theirTrickWins && state.stake <= 6) return true;
    if (state.stake == 1 && state.round == 1 && state.partnerSignalStrength != kSigStrengthWeak && random() < 0.18) return true;
    return false;
}

// === Conservative ===

Decision ConservativeStrategy::decide(const GameState& state) {
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    HandQuality hq = effectiveTeamQuality(state, own);

    if (state.pendingRaiseFor == state.myTeam) {
        return respondToRaise(state, hq);
    }
    if (state.canAskTruco && shouldAskTruco(state, hq)) {
        return {Decision::ASK_TRUCO, -1};
    }

    return defaultPlay(state, 0.30);
}

Decision ConservativeStrategy::respondToRaise(const GameState& state, const HandQuality& hq) {
    int stake = state.stake;
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    if (state.partnerSignalIntent == kSigIntentFold && own.manilhas < 2) return {Decision::REFUSE, -1};
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas == 0 && state.ourTrickWins <= state.theirTrickWins && stake > 1) {
        return {Decision::REFUSE, -1};
    }

    if (hq.manilhas >= 3 && stake <= 3) return {Decision::RAISE, -1};

    if (hq.manilhas >= 2) return {Decision::ACCEPT, -1};
    if (hq.manilhas >= 1 && hq.highCards >= 1) return {Decision::ACCEPT, -1};
    if (hq.manilhas >= 1 && stake <= 3) return {Decision::ACCEPT, -1};
    if (state.ourTrickWins > state.theirTrickWins && stake <= 6) return {Decision::ACCEPT, -1};
    if (stake <= 3 && hq.highCards >= 2) return {Decision::ACCEPT, -1};
    // Mesmo conservador, nao pode correr de todo truco na 1a vaza: e o que
    // alimenta o blefe sempre (ver BalancedStrategy).
    if (stake == 1 && state.round == 1 &&
        !(state.theirMatchScore + 3 >= 12 && state.theirMatchScore + 1 < 12)) {
        if (hq.score >= 1.8 || random() < 0.30) return {Decision::ACCEPT, -1};
    }
    return {Decision::REFUSE, -1};
}

bool ConservativeStrategy::shouldAskTruco(const GameState& state, const HandQuality& hq) {
    if (state.stake >= 12) return false;
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    if (state.partnerSignalIntent == kSigIntentFold && own.manilhas < 3) return false;
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas < 2) return false;
    if (state.partnerSignalIntent == kSigIntentTruco && hq.manilhas >= 1 && state.stake <= 3) return true;

    if (hq.manilhas >= 3) return true;
    if (hq.manilhas >= 2 && (hq.highCards >= 1 || state.partnerSignalStrength >= kSigStrengthStrong)) return true;
    return false;
}

// === Bluffer ===

Decision BlufferStrategy::decide(const GameState& state) {
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    HandQuality hq = effectiveTeamQuality(state, own);

    if (state.pendingRaiseFor == state.myTeam) {
        return respondToRaise(state, hq);
    }
    if (state.canAskTruco && shouldAskTruco(state, hq)) {
        return {Decision::ASK_TRUCO, -1};
    }

    return defaultPlay(state, 0.85);
}

Decision BlufferStrategy::respondToRaise(const GameState& state, const HandQuality& hq) {
    int stake = state.stake;
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    if (state.partnerSignalIntent == kSigIntentFold && own.manilhas < 2) {
        return {Decision::REFUSE, -1};
    }
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas == 0 && stake >= 6) {
        return {Decision::REFUSE, -1};
    }

    if (stake <= 6 && state.partnerSignalStrength != kSigStrengthWeak && random() < 0.30) return {Decision::RAISE, -1};
    if (hq.manilhas >= 1 && stake <= 6) return {Decision::RAISE, -1};

    if (stake <= 6 && state.partnerSignalStrength != kSigStrengthWeak) return {Decision::ACCEPT, -1};
    if (hq.manilhas >= 1) return {Decision::ACCEPT, -1};
    if (random() < 0.35) return {Decision::ACCEPT, -1};
    return {Decision::REFUSE, -1};
}

bool BlufferStrategy::shouldAskTruco(const GameState& state, const HandQuality& hq) {
    if (state.stake >= 12) return false;
    HandQuality own = evaluateHand(state.myHand, state.manilha);
    if (state.partnerSignalIntent == kSigIntentFold && own.manilhas < 2) return false;
    if (state.partnerSignalIntent == kSigIntentTruco && state.stake <= 6) return true;
    if (state.partnerSignalStrength == kSigStrengthWeak && own.manilhas == 0 && state.ourTrickWins <= state.theirTrickWins) return false;

    if (state.stake == 1 && state.round == 1 && random() < 0.25) return true;
    if (hq.manilhas >= 1) return true;
    if (hq.score >= 3.0 && state.stake <= 3) return true;
    if (random() < 0.15) return true;
    return false;
}

// === Hybrid ===

HybridStrategy::HybridStrategy(double wB, double wA, double wC, double wBl) {
    double total = wB + wA + wC + wBl;
    if (total <= 0.0) total = 4.0;
    weights_[0] = wB / total;
    weights_[1] = wA / total;
    weights_[2] = wC / total;
    weights_[3] = wBl / total;
}

int HybridStrategy::rollStrategy() {
    double r = random();
    double cumulative = 0.0;
    for (int i = 0; i < 4; i++) {
        cumulative += weights_[i];
        if (r < cumulative) return i;
    }
    return 3;
}

std::unique_ptr<Strategy> HybridStrategy::getStrategy(int idx) {
    switch (idx) {
        case 0: return std::make_unique<BalancedStrategy>();
        case 1: return std::make_unique<AggressiveStrategy>();
        case 2: return std::make_unique<ConservativeStrategy>();
        case 3: return std::make_unique<BlufferStrategy>();
        default: return std::make_unique<BalancedStrategy>();
    }
}

Decision HybridStrategy::decide(const GameState& state) {
    int idx = rollStrategy();
    auto strat = getStrategy(idx);
    return strat->decide(state);
}

Decision HybridStrategy::respondToRaise(const GameState&, const HandQuality&) {
    return {Decision::REFUSE, -1};
}
bool HybridStrategy::shouldAskTruco(const GameState&, const HandQuality&) {
    return false;
}

} // namespace truco
