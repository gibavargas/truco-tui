#ifndef TRUCO_STRATEGY_HPP
#define TRUCO_STRATEGY_HPP

#include "GameState.hpp"
#include <random>
#include <memory>

namespace truco {

// Decision returned by the AI
struct Decision {
    enum Kind {
        PLAY,
        PLAY_FACEDOWN,
        ASK_TRUCO,
        RAISE,
        ACCEPT,
        REFUSE
    };
    Kind kind;
    int cardIndex;
};

// Abstract base class — Strategy Pattern
// Each subclass implements a different personality
class Strategy {
public:
    virtual ~Strategy() = default;

    // Main entry point: given game state, decide what to do
    virtual Decision decide(const GameState& state) = 0;

    // Name of this strategy (for debugging)
    virtual const char* name() const = 0;

protected:
    // RNG per-thread across strategies
    std::mt19937& rng() {
        thread_local std::mt19937 gen(std::random_device{}());
        return gen;
    }

    double random() {
        std::uniform_real_distribution<double> dist(0.0, 1.0);
        return dist(rng());
    }

    int randomInt(int exclusiveMax) {
        std::uniform_int_distribution<int> dist(0, exclusiveMax - 1);
        return dist(rng());
    }

    // === Shared utilities (used by all strategies) ===

    // Find the weakest card index in hand
    int weakestCard(const std::vector<Card>& hand, Rank manilha) const;

    // Find the strongest card index
    int strongestCard(const std::vector<Card>& hand, Rank manilha) const;

    // Find the middle card index (by power)
    int middleCard(const std::vector<Card>& hand, Rank manilha) const;

    // Find the lowest card that beats minPower, or -1
    int lowestWinningCard(const std::vector<Card>& hand, Rank manilha, int minPower) const;

    // Find a card that ties targetPower, or -1
    int tyingCard(const std::vector<Card>& hand, Rank manilha, int targetPower) const;

    // Combine own hand quality with partner's claimed strength
    HandQuality effectiveTeamQuality(const GameState& state, const HandQuality& own) const;

    // Default play with refined Truco Paulista face-down & partner-aware heuristics
    Decision defaultPlay(const GameState& state, double faceDownAggression = 0.55);

    // Check if we should respond to truco (accept/refuse)
    // Returns the raise decision. Each strategy customizes thresholds.
    virtual Decision respondToRaise(const GameState& state, const HandQuality& hq) = 0;

    // Check if we should ask for truco
    virtual bool shouldAskTruco(const GameState& state, const HandQuality& hq) = 0;
};

// === Concrete Strategies ===

// Balanced: adaptable, medium aggression
class BalancedStrategy : public Strategy {
public:
    Decision decide(const GameState& state) override;
    const char* name() const override { return "Balanced"; }

protected:
    Decision respondToRaise(const GameState& state, const HandQuality& hq) override;
    bool shouldAskTruco(const GameState& state, const HandQuality& hq) override;
};

// Aggressive: bluffs often, raises frequently, plays face-down to confuse
class AggressiveStrategy : public Strategy {
public:
    Decision decide(const GameState& state) override;
    const char* name() const override { return "Aggressive"; }

protected:
    Decision respondToRaise(const GameState& state, const HandQuality& hq) override;
    bool shouldAskTruco(const GameState& state, const HandQuality& hq) override;
};

// Conservative: safe play, rarely bluffs, saves strong cards
class ConservativeStrategy : public Strategy {
public:
    Decision decide(const GameState& state) override;
    const char* name() const override { return "Conservative"; }

protected:
    Decision respondToRaise(const GameState& state, const HandQuality& hq) override;
    bool shouldAskTruco(const GameState& state, const HandQuality& hq) override;
};

// Bluffer: unpredictable, heavy face-down play, constant pressure
class BlufferStrategy : public Strategy {
public:
    Decision decide(const GameState& state) override;
    const char* name() const override { return "Bluffer"; }

protected:
    Decision respondToRaise(const GameState& state, const HandQuality& hq) override;
    bool shouldAskTruco(const GameState& state, const HandQuality& hq) override;
};

// Hybrid: blends all 4 personalities with unique weights per CPU player.
// Each decision rolls which strategy to consult based on the weights,
// producing emergent, hard-to-predict behavior.
class HybridStrategy : public Strategy {
public:
    // Weights for: [Balanced, Aggressive, Conservative, Bluffer]
    // Must sum to ~1.0. Generated from a seed for uniqueness.
    HybridStrategy(double wBalanced, double wAggressive, double wConservative, double wBluffer);

    Decision decide(const GameState& state) override;
    const char* name() const override { return "Hybrid"; }

protected:
    Decision respondToRaise(const GameState& state, const HandQuality& hq) override;
    bool shouldAskTruco(const GameState& state, const HandQuality& hq) override;

private:
    double weights_[4]; // Balanced, Aggressive, Conservative, Bluffer

    // Roll the weighted dice and return which strategy (0-3) to consult
    int rollStrategy();

    // Get a temporary strategy instance for the given index
    std::unique_ptr<Strategy> getStrategy(int idx);
};

} // namespace truco

#endif
