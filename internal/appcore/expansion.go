package appcore

import (
	"errors"
	"sort"

	"truco-tui/internal/truco"
)

func (r *Runtime) seriesSnapshotLocked() *SeriesSnapshot {
	if r.game == nil && r.match == nil && r.seriesMatches == 0 {
		return nil
	}
	votes := make([]int, 0, len(r.rematchVotes))
	for seat, voted := range r.rematchVotes {
		if voted {
			votes = append(votes, seat)
		}
	}
	sort.Ints(votes)
	needed := r.humanConnectedCountLocked()
	if r.mode == ModeOfflineMatch {
		needed = 1
	}
	return &SeriesSnapshot{
		Team0Wins:     r.seriesTeamWins[0],
		Team1Wins:     r.seriesTeamWins[1],
		MatchesPlayed: r.seriesMatches,
		TargetWins:    2, // MD3 reference
		RematchVotes:  votes,
		RematchNeeded: needed,
	}
}

func (r *Runtime) humanConnectedCountLocked() int {
	if r.mode == ModeOfflineMatch {
		return 1
	}
	if r.host != nil {
		connected := r.host.ConnectedSeats()
		slots := r.host.Slots()
		count := 0
		for i, s := range slots {
			if s == "" || r.permanentCPUs[i] {
				continue
			}
			if i == 0 || connected[i] {
				count++
			}
		}
		if count < 1 {
			return 1
		}
		return count
	}
	if r.lobby != nil {
		count := 0
		for seat, name := range r.lobby.Slots {
			if name == "" || r.permanentCPUs[seat] {
				continue
			}
			if r.lobby.ConnectedSeats[seat] {
				count++
			}
		}
		if count < 1 {
			return 1
		}
		return count
	}
	return 1
}

func (r *Runtime) sendSignalLocked(rawSignal string) error {
	switch r.mode {
	case ModeOfflineMatch, ModeHostMatch:
		if r.game == nil {
			return r.failLocked("invalid_state", errors.New("partida ausente"))
		}
		outcome, err := r.game.SendPartnerSignal(r.localSeat, rawSignal)
		if err != nil {
			return r.failLocked("signal_failed", err)
		}
		r.clearErrorLocked()
		r.queueEventLocked(EventPartnerSignal, map[string]any{
			"seat":   outcome.SenderSeat,
			"signal": outcome.Signal,
			"caught": outcome.Caught,
		})
		if r.mode == ModeHostMatch && r.host != nil {
			r.host.BroadcastSignal(outcome)
		}
		return nil
	case ModeClientMatch:
		if r.client == nil {
			return r.failLocked("invalid_state", errors.New("cliente ausente"))
		}
		if _, err := truco.ParsePartnerVisualSignal(rawSignal); err != nil {
			return r.failLocked("signal_failed", err)
		}
		if err := r.client.SendSignal(rawSignal); err != nil {
			return r.failLocked("signal_failed", err)
		}
		r.clearErrorLocked()
		return nil
	default:
		return r.failLocked("invalid_state", errors.New("sinais disponíveis apenas durante partida 2x2"))
	}
}

func (r *Runtime) handleHostSignalLocked(seat int, rawSignal string) {
	if r.game == nil || r.host == nil {
		return
	}
	outcome, err := r.game.SendPartnerSignal(seat, rawSignal)
	if err != nil {
		r.host.SendSystemToSeat(seat, err.Error())
		return
	}
	// Host is always seat 0 (team 0): only expose signal detail if same team or caught.
	if outcome.Team == 0 {
		r.queueEventLocked(EventPartnerSignal, map[string]any{
			"seat":   outcome.SenderSeat,
			"signal": outcome.Signal,
			"caught": outcome.Caught,
		})
	} else if outcome.Caught {
		r.queueEventLocked(EventPartnerSignal, map[string]any{
			"seat":   outcome.SenderSeat,
			"signal": "caught",
			"caught": true,
		})
	}
	r.host.BroadcastSignal(outcome)
}

func (r *Runtime) requestRematchLocked() error {
	switch r.mode {
	case ModeOfflineMatch:
		if r.game == nil {
			return r.failLocked("invalid_state", errors.New("partida ausente"))
		}
		if !r.game.MatchEnded() {
			return r.failLocked("invalid_state", errors.New("partida ainda em andamento"))
		}
		snap := r.game.Snapshot(0)
		names := make([]string, len(snap.Players))
		cpus := make([]bool, len(snap.Players))
		for i, p := range snap.Players {
			names[i] = p.Name
			cpus[i] = p.CPU
		}
		game, err := truco.NewGameWithVariant(names, cpus, r.variant)
		if err != nil {
			return r.failLocked("rematch_failed", err)
		}
		_ = game.SetCPUProfile(r.cpuProfile)
		r.clearErrorLocked()
		r.game = game
		r.seriesRecordedMatch = false
		r.rematchVotes = map[int]bool{}
		r.setMatchLocked(game.Snapshot(0))
		return nil

	case ModeHostMatch:
		if r.game == nil || r.host == nil {
			return r.failLocked("invalid_state", errors.New("partida ausente"))
		}
		r.clearErrorLocked()
		r.handleHostRematchVoteLocked(0)
		return nil

	case ModeClientMatch:
		if r.client == nil {
			return r.failLocked("invalid_state", errors.New("cliente ausente"))
		}
		if err := r.client.SendRematchVote(); err != nil {
			return r.failLocked("rematch_failed", err)
		}
		r.clearErrorLocked()
		return nil

	default:
		return r.failLocked("invalid_state", errors.New("revanche disponível apenas após uma partida"))
	}
}

func (r *Runtime) handleHostRematchVoteLocked(seat int) {
	if r.game == nil || r.host == nil || !r.game.MatchEnded() {
		return
	}
	if r.rematchVotes == nil {
		r.rematchVotes = map[int]bool{}
	}
	r.rematchVotes[seat] = true

	needed := r.humanConnectedCountLocked()
	votes := make([]int, 0, len(r.rematchVotes))
	for s, voted := range r.rematchVotes {
		if voted {
			votes = append(votes, s)
		}
	}
	sort.Ints(votes)
	scores := map[int]int{0: r.seriesTeamWins[0], 1: r.seriesTeamWins[1]}

	if len(votes) < needed {
		r.host.BroadcastRematchUpdate(votes, scores, r.seriesMatches)
		r.queueEventLocked(EventRematchUpdated, map[string]any{
			"votes":          votes,
			"needed":         needed,
			"series_matches": r.seriesMatches,
		})
		return
	}

	// Everyone connected voted: start a new match preserving seats, permanent CPUs, variant, profile, and series.
	slots := r.host.Slots()
	cpuFlags := make([]bool, len(slots))
	for i := range slots {
		cpuFlags[i] = r.permanentCPUs[i]
	}
	game, err := truco.NewGameWithVariant(slots, cpuFlags, r.variant)
	if err != nil {
		return
	}
	_ = game.SetCPUProfile(r.cpuProfile)
	r.game = game
	r.rematchVotes = map[int]bool{}
	r.seriesRecordedMatch = false
	r.host.BroadcastRematchStart(scores, r.seriesMatches)
	r.setMatchLocked(game.Snapshot(0))
	pushSnapshotsToClients(r.host, game)
	r.queueEventLocked(EventMatchStarted, map[string]any{"mode": r.mode, "rematch": true})
}

// ReadOnlySnapshot returns a snapshot of the match state for the spectator view.
// Callers MUST mask player hands before exposing this externally.
func (r *Runtime) ReadOnlySnapshot() (SnapshotBundle, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || (r.match == nil && r.lobby == nil) {
		return SnapshotBundle{}, false
	}
	return r.snapshotBundleLocked(), true
}
