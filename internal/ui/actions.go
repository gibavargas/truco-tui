package ui

import "truco-tui/internal/truco"

// requestOrRaiseTruco aplica o atalho [t]:
// - se o time do jogador está respondendo um truco pendente, sobe a aposta;
// - caso contrário, inicia um novo pedido de truco.
func requestOrRaiseTruco(g *truco.Game, playerID int) error {
	pendingTeam := g.PendingTeamToRespond()
	if pendingTeam != -1 && g.TeamOfPlayer(playerID) == pendingTeam {
		return g.RaiseTruco(playerID)
	}
	return g.AskTruco(playerID)
}

// respondPendingAction responde a decisão pendente de Mão de 11 ou pedido de Truco.
func respondPendingAction(g *truco.Game, playerID int, accept bool) error {
	if pending, _ := g.IsMaoDeOnzePending(); pending {
		return g.RespondMaoDeOnze(playerID, accept)
	}
	return g.RespondTruco(playerID, accept)
}
