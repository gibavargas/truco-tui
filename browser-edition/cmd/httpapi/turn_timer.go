package main

import (
	"fmt"
	"sync"
	"time"

	"truco-tui/internal/appcore"
)

const defaultPublicTurnTimeout = 25 * time.Second

type publicTableEntry struct {
	id            string
	hostSessionID string
	members       []string // index == seat
	lastKey       string
	turnSeat      int
	turnStartedAt time.Time
	finishedAt    time.Time
}

type publicTableTracker struct {
	mu          sync.Mutex
	tables      map[string]*publicTableEntry
	bySession   map[string]string // sessionID -> tableID
	turnTimeout time.Duration
	nowFn       func() time.Time
}

func newPublicTableTracker() *publicTableTracker {
	return &publicTableTracker{
		tables:      map[string]*publicTableEntry{},
		bySession:   map[string]string{},
		turnTimeout: defaultPublicTurnTimeout,
		nowFn:       time.Now,
	}
}

func (t *publicTableTracker) now() time.Time {
	if t.nowFn != nil {
		return t.nowFn()
	}
	return time.Now()
}

func (t *publicTableTracker) registerTable(hostSessionID string, memberSessionIDs []string) string {
	id := randomKey()
	members := append([]string(nil), memberSessionIDs...)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.tables[id] = &publicTableEntry{
		id:            id,
		hostSessionID: hostSessionID,
		members:       members,
		turnSeat:      -1,
		turnStartedAt: t.now(),
	}
	for _, sid := range members {
		t.bySession[sid] = id
	}
	return id
}

func (t *publicTableTracker) snapshotForSession(sessionID string) map[string]interface{} {
	t.mu.Lock()
	defer t.mu.Unlock()
	tid, ok := t.bySession[sessionID]
	if !ok {
		return nil
	}
	entry := t.tables[tid]
	if entry == nil || entry.turnSeat < 0 || !entry.finishedAt.IsZero() {
		return nil
	}
	total := int(t.turnTimeout.Seconds())
	if total < 1 {
		total = 1
	}
	elapsed := t.now().Sub(entry.turnStartedAt)
	rem := int((t.turnTimeout - elapsed).Seconds())
	if rem < 0 {
		rem = 0
	}
	return map[string]interface{}{
		"active":           true,
		"seat":             entry.turnSeat,
		"remainingSeconds": rem,
		"totalSeconds":     total,
	}
}

func (srv *apiServer) stepTurnTimers() {
	if srv.tables == nil {
		return
	}
	now := srv.tables.now()
	type pendingAction struct {
		members   []string
		hostBS    *browserSession
		targetBS  *browserSession
		kind      string // "newHand" | "refuse" | "play"
		seat      int
	}
	var actions []pendingAction

	srv.tables.mu.Lock()
	for tid, entry := range srv.tables.tables {
		hostBS := srv.store.get(entry.hostSessionID)
		if hostBS == nil || hostBS.rt == nil {
			for _, sid := range entry.members {
				delete(srv.tables.bySession, sid)
			}
			delete(srv.tables.tables, tid)
			continue
		}
		bundle, ok := hostBS.rt.ReadOnlySnapshot()
		if !ok || bundle.Match == nil {
			continue
		}
		m := bundle.Match
		if m.MatchFinished {
			if entry.finishedAt.IsZero() {
				entry.finishedAt = now
				entry.turnSeat = -1
			} else if now.Sub(entry.finishedAt) > 10*time.Minute {
				for _, sid := range entry.members {
					delete(srv.tables.bySession, sid)
				}
				delete(srv.tables.tables, tid)
			}
			continue
		}
		entry.finishedAt = time.Time{}

		key := fmt.Sprintf("r=%d|t=%d|pr=%d|m11=%v|fin=%v|p0=%d|p1=%d",
			m.CurrentHand.Round, m.TurnPlayer, m.PendingRaiseFor,
			m.CurrentHand.MaoDeOnzePending, m.CurrentHand.Finished,
			m.MatchPoints[0], m.MatchPoints[1])

		// Determine who owes the next action.
		seat := -1
		kind := ""
		if m.CurrentHand.Finished {
			seat = 0
			kind = "newHand"
		} else if m.CurrentHand.MaoDeOnzePending {
			team := m.CurrentHand.MaoDeOnzeTeam
			for _, p := range m.Players {
				if p.Team == team && !p.CPU && !p.ProvisionalCPU {
					seat = p.ID
					kind = "refuse"
					break
				}
			}
		} else if m.PendingRaiseFor != -1 {
			team := m.PendingRaiseFor
			for _, p := range m.Players {
				if p.Team == team && !p.CPU && !p.ProvisionalCPU {
					seat = p.ID
					kind = "refuse"
					break
				}
			}
		} else {
			for _, p := range m.Players {
				if p.ID == m.TurnPlayer && !p.CPU && !p.ProvisionalCPU {
					seat = p.ID
					kind = "play"
					break
				}
			}
		}

		if key != entry.lastKey || seat != entry.turnSeat {
			entry.lastKey = key
			entry.turnSeat = seat
			entry.turnStartedAt = now
			continue
		}
		if seat < 0 || now.Sub(entry.turnStartedAt) < srv.tables.turnTimeout {
			continue
		}
		// Reset timer so we do not double-fire while the action processes.
		entry.turnStartedAt = now
		var targetBS *browserSession
		if seat >= 0 && seat < len(entry.members) {
			targetBS = srv.store.get(entry.members[seat])
		}
		actions = append(actions, pendingAction{
			members:  append([]string(nil), entry.members...),
			hostBS:   hostBS,
			targetBS: targetBS,
			kind:     kind,
			seat:     seat,
		})
	}
	srv.tables.mu.Unlock()

	for _, act := range actions {
		switch act.kind {
		case "newHand":
			_ = dispatchIntent(act.hostBS.rt, appcore.IntentNewHand, nil)
		case "refuse":
			if act.targetBS != nil {
				_ = dispatchIntent(act.targetBS.rt, appcore.IntentGameAction, appcore.GameActionPayload{Action: "refuse"})
			}
		case "play":
			if act.targetBS != nil {
				_ = dispatchIntent(act.targetBS.rt, appcore.IntentGameAction, appcore.GameActionPayload{Action: "play", CardIndex: 0})
			}
		}
		for _, sid := range act.members {
			if bs := srv.store.get(sid); bs != nil {
				bs.notify()
			}
		}
	}
}
