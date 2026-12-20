package truco

import (
	"strings"
	"unicode"
)

// PartnerStrength representa a força da mão afirmada pelo parceiro.
type PartnerStrength int

const (
	PartnerStrengthUnknown PartnerStrength = 0
	PartnerStrengthWeak    PartnerStrength = 1 // "nada", "fraco", "seco"
	PartnerStrengthMedium  PartnerStrength = 2 // "mais ou menos", "média", "2/A"
	PartnerStrengthStrong  PartnerStrength = 3 // "forte", "boa", "tenho 3"
	PartnerStrengthManilha PartnerStrength = 4 // "manilha", "zap", "copas", etc.
)

// PartnerIntent representa uma sugestão tática enviada pelo parceiro.
type PartnerIntent int

const (
	PartnerIntentNone     PartnerIntent = 0
	PartnerIntentTruco    PartnerIntent = 1 // pedir/subir truco
	PartnerIntentFold     PartnerIntent = 2 // correr / jogar cauteloso
	PartnerIntentFaceDown PartnerIntent = 3 // jogar virada / esconder carta
	PartnerIntentCover    PartnerIntent = 4 // parceiro garante / vai cobrir
)

// PartnerSignal armazena o que um jogador afirmou ter ou sugeriu na mão atual.
type PartnerSignal struct {
	FromPlayerID int
	Strength     PartnerStrength
	Intent       PartnerIntent
	RawMessage   string
	Round        int
}

// SetPartnerSignal registra o sinal/afirmação do jogador para o seu time na mão atual.
func (g *Game) SetPartnerSignal(playerID int, sig PartnerSignal) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.partnerSignals == nil {
		g.partnerSignals = map[int]PartnerSignal{}
	}
	sig.FromPlayerID = playerID
	if sig.Round == 0 {
		sig.Round = g.hand.Round
	}
	g.partnerSignals[playerID] = sig
}

// PartnerSignalFor retorna o sinal mais recente enviado pelo parceiro (mesmo time, ID diferente)
// na mão atual. Em jogos 1v1 retorna false.
func (g *Game) PartnerSignalFor(playerID int) (PartnerSignal, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.partnerSignalForLocked(playerID)
}

func (g *Game) partnerSignalForLocked(playerID int) (PartnerSignal, bool) {
	if g.numPlayers != 4 || len(g.partnerSignals) == 0 {
		return PartnerSignal{}, false
	}
	pi := g.playerIndexByIDLocked(playerID)
	if pi < 0 {
		return PartnerSignal{}, false
	}
	myTeam := g.players[pi].Team
	for _, p := range g.players {
		if p.ID != playerID && p.Team == myTeam {
			if sig, ok := g.partnerSignals[p.ID]; ok {
				return sig, true
			}
		}
	}
	return PartnerSignal{}, false
}

// MarkPartnerQuestionAsked registra que o CPU já fez uma pergunta ao parceiro humano nesta mão.
func (g *Game) MarkPartnerQuestionAsked(cpuID int, question string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.partnerQuestionsAsked == nil {
		g.partnerQuestionsAsked = map[int]string{}
	}
	g.partnerQuestionsAsked[cpuID] = question
}

// PartnerQuestionAsked informa se o CPU já perguntou ao parceiro nesta mão.
func (g *Game) PartnerQuestionAsked(cpuID int) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.partnerQuestionsAsked == nil {
		return false
	}
	_, ok := g.partnerQuestionsAsked[cpuID]
	return ok
}

// CPUPartnerOf retorna o ID e nome do parceiro CPU de um jogador humano (em jogos 2v2).
func (g *Game) CPUPartnerOf(humanID int) (int, string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.numPlayers != 4 {
		return -1, "", false
	}
	hi := g.playerIndexByIDLocked(humanID)
	if hi < 0 || g.players[hi].CPU {
		return -1, "", false
	}
	team := g.players[hi].Team
	for _, p := range g.players {
		if p.ID != humanID && p.Team == team && p.CPU {
			return p.ID, p.Name, true
		}
	}
	return -1, "", false
}

// HumanPartnerOf retorna o ID do parceiro humano de um jogador CPU (em jogos 2v2).
func (g *Game) HumanPartnerOf(cpuID int) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.numPlayers != 4 {
		return -1, false
	}
	ci := g.playerIndexByIDLocked(cpuID)
	if ci < 0 || !g.players[ci].CPU {
		return -1, false
	}
	team := g.players[ci].Team
	for _, p := range g.players {
		if p.ID != cpuID && p.Team == team && !p.CPU {
			return p.ID, true
		}
	}
	return -1, false
}

// ParsedPartnerMessage representa a interpretação de uma mensagem de chat entre parceiros.
type ParsedPartnerMessage struct {
	IsQuestion bool
	Strength   PartnerStrength
	Intent     PartnerIntent
	Matched    bool
}

func stripCombiningAndFold(r rune) rune {
	switch r {
	case 'á', 'à', 'â', 'ã', 'ä', 'å':
		return 'a'
	case 'é', 'è', 'ê', 'ë':
		return 'e'
	case 'í', 'ì', 'î', 'ï':
		return 'i'
	case 'ó', 'ò', 'ô', 'õ', 'ö':
		return 'o'
	case 'ú', 'ù', 'û', 'ü':
		return 'u'
	case 'ç':
		return 'c'
	case 'ñ':
		return 'n'
	case 'ý', 'ÿ':
		return 'y'
	default:
		return r
	}
}

func normalizePartnerText(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r) {
			continue
		}
		b.WriteRune(stripCombiningAndFold(r))
	}
	return b.String()
}

func containsPhrase(s string, patterns ...string) bool {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	joined := " " + strings.Join(fields, " ") + " "
	for _, p := range patterns {
		pFields := strings.FieldsFunc(p, func(r rune) bool {
			return (r < 'a' || r > 'z') && (r < '0' || r > '9')
		})
		if len(pFields) == 0 {
			continue
		}
		if strings.Contains(joined, " "+strings.Join(pFields, " ")+" ") {
			return true
		}
	}
	return false
}

func containsWord(s, word string) bool {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	for _, f := range fields {
		if f == word {
			return true
		}
	}
	return false
}

// ParsePartnerMessage interpreta perguntas, afirmações de força e intenções táticas
// em português e inglês. hasPendingQuestion ativa a interpretação de respostas curtas
// como "sim" / "não" quando o parceiro CPU acabou de perguntar.
func ParsePartnerMessage(text string, hasPendingQuestion bool) ParsedPartnerMessage {
	norm := normalizePartnerText(text)
	if norm == "" {
		return ParsedPartnerMessage{}
	}

	var out ParsedPartnerMessage

	// 1. Detectar pergunta dirigida ao parceiro
	hasQuestionMark := strings.Contains(norm, "?")
	if containsPhrase(norm,
		"tem algo", "tem alguma", "tem carta", "tem manilha", "tem zap", "tem jogo",
		"ta forte", "esta forte", "como ta", "como esta", "e ai",
		"da pra pedir", "da pra trucar", "pode trucar", "voce tem", "vc tem",
		"got anything", "have anything", "anything good", "are you strong", "got manilha", "should we truco",
	) || (hasQuestionMark && containsPhrase(norm, "manilha", "zap", "forte", "truco", "virada", "algo", "carta", "strong", "good", "hand")) {
		out.IsQuestion = true
		out.Matched = true
	}

	// 2. Detectar afirmação de força na mão (negações antes de afirmações positivas;
	// se for pergunta, exigir afirmação explícita do próprio remetente).
	switch {
	case containsPhrase(norm,
		"nao tenho manilha", "sem manilha", "nao tenho zap", "sem zap",
		"nao to forte", "nao estou forte", "nao to bem", "nao estou bem",
		"no manilha", "dont have manilha", "don t have manilha", "not strong",
	):
		out.Strength = PartnerStrengthWeak
		out.Matched = true

	case containsPhrase(norm,
		"tenho zap", "to com zap", "com o zap", "tenho o zap", "zap aqui", "tenho manilha",
		"to com manilha", "duas manilha", "2 manilha", "copas aqui", "tenho copas",
		"7 de copas", "4 de paus", "espadilha", "pica fumo", "pica-fumo",
		"i have zap", "i have manilha", "have manilha",
	) || (!out.IsQuestion && (containsWord(norm, "manilha") || containsWord(norm, "zap"))):
		out.Strength = PartnerStrengthManilha
		out.Matched = true

	case containsPhrase(norm,
		"nao tenho", "sem nada", "to fraco", "estou fraco", "to seco", "estou seco",
		"mao ruim", "mao fraca", "to ruim", "so lixo", "nada aqui", "nada bom",
		"tenho nada", "fraco aqui", "sem jogo", "zero aqui",
		"got nothing", "have nothing", "i am weak", "im weak", "weak hand", "bad hand", "nothing here",
	) || containsWord(norm, "nada") || containsWord(norm, "fraco") || containsWord(norm, "seco") || containsWord(norm, "lixo") || containsWord(norm, "weak") || containsWord(norm, "nothing"):
		out.Strength = PartnerStrengthWeak
		out.Matched = true

	case containsPhrase(norm,
		"to forte", "estou forte", "mao boa", "mao forte", "to bem", "estou bem",
		"tenho 3", "tenho tres", "dois 3", "tenho jogo", "pode confiar", "eu garanto",
		"to armado", "muito forte", "forte aqui", "boa aqui",
		"im strong", "i am strong", "strong hand", "good hand", "got threes", "trust me",
	) || (!out.IsQuestion && (containsWord(norm, "forte") || containsWord(norm, "strong"))):
		out.Strength = PartnerStrengthStrong
		out.Matched = true

	case containsPhrase(norm,
		"mais ou menos", "meio termo", "carta media", "mao media", "razoavel",
		"da pro gasto", "tenho 2", "tenho dois", "tenho as", "so um 3", "so um 2",
		"so-so", "medium", "okay hand", "decent", "average",
	) || containsWord(norm, "media") || containsWord(norm, "medio") || containsWord(norm, "ok"):
		out.Strength = PartnerStrengthMedium
		out.Matched = true
	}

	// 3. Detectar intenção tática (checar negações primeiro)
	switch {
	case containsPhrase(norm,
		"nao joga virada", "nao joga virado", "nao jogue virada", "nao jogue virado",
		"nao vira", "nao cobre", "dont play facedown", "don t play facedown", "dont hide card",
	):
		// Negação explícita de jogar virada — não classificar como FaceDown.

	case containsPhrase(norm,
		"joga virada", "joga virado", "jogue virada", "pode virar", "vira a carta",
		"esconde", "joga coberta", "coberta", "play facedown", "face down", "hide card",
	) || (!out.IsQuestion && (containsWord(norm, "virada") || containsWord(norm, "virado"))):
		out.Intent = PartnerIntentFaceDown
		out.Matched = true

	case containsPhrase(norm, "nao corre", "nao foge", "dont fold", "don t fold"):
		// Negação explícita de correr — não classificar como Fold.

	case containsPhrase(norm,
		"nao chama truco", "nao pede truco", "nao pede", "nao truca",
		"corre", "foge", "vai devagar", "calma", "segura o truco",
		"fold", "dont truco", "don t truco", "play safe", "hold back",
	) || containsWord(norm, "corre") || containsWord(norm, "foge"):
		out.Intent = PartnerIntentFold
		out.Matched = true

	case !out.IsQuestion && (containsPhrase(norm,
		"pede truco", "chama truco", "pode pedir", "pode trucar", "sobe", "aumenta",
		"truca", "chama seis", "pede seis", "call truco", "ask truco", "raise",
	) || containsWord(norm, "truco") || containsWord(norm, "truca")):
		out.Intent = PartnerIntentTruco
		out.Matched = true

	case containsPhrase(norm,
		"deixa comigo", "pode deixar", "eu cubro", "eu mato", "eu garanto", "fica tranquilo",
		"i got it", "leave it to me", "i will cover",
	):
		out.Intent = PartnerIntentCover
		out.Matched = true
	}

	// 4. Respostas curtas contextuais quando o CPU acabou de perguntar ("tem algo?")
	if !out.Matched && hasPendingQuestion {
		switch {
		case containsWord(norm, "sim") || containsWord(norm, "s") || containsWord(norm, "tenho") || containsWord(norm, "yes") || containsWord(norm, "yep") || containsWord(norm, "yeah"):
			out.Strength = PartnerStrengthStrong
			out.Matched = true
		case containsWord(norm, "nao") || containsWord(norm, "n") || containsWord(norm, "nope") || containsWord(norm, "no"):
			out.Strength = PartnerStrengthWeak
			out.Matched = true
		}
	}

	return out
}

// GenerateCPUQuestion decide se o parceiro CPU deve fazer uma pergunta estratégica ao usuário
// na mão atual (ex: "Tem algo aí, parceiro?"). Retorna (autor, pergunta, devePerguntar).
func GenerateCPUQuestion(g *Game, humanID int, locale string) (string, string, bool) {
	if g == nil {
		return "", "", false
	}
	cpuID, cpuName, ok := g.CPUPartnerOf(humanID)
	if !ok {
		return "", "", false
	}
	if g.PartnerQuestionAsked(cpuID) {
		return "", "", false
	}
	if _, alreadySignaled := g.PartnerSignalFor(cpuID); alreadySignaled {
		return "", "", false
	}

	snap := g.Snapshot(cpuID)
	if snap.MatchFinished || snap.CurrentHand.Finished || snap.CurrentHand.IsMaoDeFerro {
		return "", "", false
	}

	cards := g.HandCards(cpuID)
	if len(cards) == 0 {
		return "", "", false
	}

	team := g.TeamOfPlayer(cpuID)
	strong, medium := countStrongCards(cards, snap.Variant.Normalize(), snap.CurrentHand.Manilha)
	hq := evaluateHand(cards, snap.Variant.Normalize(), snap.CurrentHand.Manilha)
	isEN := strings.HasPrefix(strings.ToLower(locale), "en")

	var question string
	switch {
	case snap.CurrentHand.MaoDeOnzePending && snap.CurrentHand.MaoDeOnzeTeam == team:
		if snap.Variant.Normalize().IsMineiro() {
			if isEN {
				question = "Hand of 10! Got anything strong there, or should we fold?"
			} else {
				question = "Mão de 10! Tem algo forte aí, parceiro, ou melhor correr?"
			}
		} else if isEN {
			question = "Hand of 11! Got anything strong there, or should we fold?"
		} else {
			question = "Mão de 11! Tem algo forte aí, parceiro, ou melhor correr?"
		}
	case snap.PendingRaiseFor == team:
		if isEN {
			question = "They called Truco — do you have anything to back this up?"
		} else {
			question = "Pediram truco! Tem algo aí pra segurar ou corremos?"
		}
	case snap.CurrentHand.Round == 2 && len(snap.CurrentHand.TrickResults) > 0 && snap.CurrentHand.TrickResults[0] == team:
		if isEN {
			question = "We won trick 1! Got anything strong, or should I play face-down?"
		} else {
			question = "Fizemos a primeira! Tem algo pra garantir ou posso jogar virada?"
		}
	case strong >= 1:
		if isEN {
			question = "I've got a solid hand here — do you have anything to back a Truco?"
		} else {
			question = "Tô com jogo bom aqui — tem algo aí pra acompanhar um truco?"
		}
	case medium >= 1 || hq >= 2.0:
		if isEN {
			question = "Partner, do you have anything good this hand?"
		} else {
			question = "Parceiro, tem algo aí nessa mão?"
		}
	default:
		if isEN {
			question = "I'm pretty dry here... do you have anything, partner?"
		} else {
			question = "Tô meio fraco aqui... tem algo aí, parceiro?"
		}
	}

	g.MarkPartnerQuestionAsked(cpuID, question)
	return cpuName, question, true
}

// HandlePartnerChat processa uma mensagem enviada pelo jogador humano no chat.
// Se for uma pergunta ao parceiro CPU, o CPU responde avaliando a própria mão.
// Se for uma afirmação/comando (ex: "tenho manilha", "tô fraco", "joga virada"),
// grava o PartnerSignal no Game para guiar as próximas decisões da IA e confirma no chat.
func HandlePartnerChat(g *Game, humanID int, text string, locale string) (replyAuthor string, replyText string, ok bool) {
	if g == nil {
		return "", "", false
	}
	cpuID, cpuName, hasPartner := g.CPUPartnerOf(humanID)
	if !hasPartner {
		return "", "", false
	}

	snap := g.Snapshot(cpuID)
	if snap.MatchFinished {
		return "", "", false
	}

	hasPendingQ := g.PartnerQuestionAsked(cpuID)
	parsed := ParsePartnerMessage(text, hasPendingQ)
	if !parsed.Matched {
		return "", "", false
	}
	// A mesa inteira ouve o chat: a afirmação vale como sinal para o parceiro
	// (abaixo) e como leitura — desconfiada — para os adversários da CPU.
	// No fim da mão a IA confere a fala com as cartas reveladas.
	if parsed.Strength != PartnerStrengthUnknown || parsed.Intent != PartnerIntentNone {
		g.recordTalk(humanID, parsed.Strength, parsed.Intent, text)
	}

	isEN := strings.HasPrefix(strings.ToLower(locale), "en")

	if snap.CurrentHand.IsMaoDeFerro {
		if isEN {
			if snap.Variant.Normalize().IsMineiro() {
				return cpuName, "Iron Hand (10x10), partner — we're playing blind!", true
			}
			return cpuName, "Iron Hand (11x11), partner — we're playing blind!", true
		}
		return cpuName, "Mão de Ferro, parceiro — tá tudo no escuro!", true
	}

	cards := g.HandCards(cpuID)
	strong, medium := countStrongCards(cards, snap.Variant.Normalize(), snap.CurrentHand.Manilha)
	hq := evaluateHand(cards, snap.Variant.Normalize(), snap.CurrentHand.Manilha)

	// 1. Usuário informou força da mão ou intenção tática (inclusive em mensagens mistas como "Tenho zap! Truco?")
	if parsed.Strength != PartnerStrengthUnknown || parsed.Intent != PartnerIntentNone {
		prev, hadPrev := g.PartnerSignalFor(cpuID)
		sig := PartnerSignal{
			FromPlayerID: humanID,
			Strength:     parsed.Strength,
			Intent:       parsed.Intent,
			RawMessage:   strings.TrimSpace(text),
			Round:        snap.CurrentHand.Round,
		}
		// Preserva informação anterior se o usuário só complementou (ex: antes disse "tenho manilha", agora disse "joga virada")
		if hadPrev {
			if sig.Strength == PartnerStrengthUnknown {
				sig.Strength = prev.Strength
			}
			if sig.Intent == PartnerIntentNone {
				if !(sig.Strength == PartnerStrengthWeak && prev.Intent == PartnerIntentTruco) {
					sig.Intent = prev.Intent
				}
			}
		}
		g.SetPartnerSignal(humanID, sig)
		if parsed.IsQuestion {
			return cpuName, g.disclose(cpuID, describeCPUHandReply(strong, medium, hq, isEN), strong, medium, hq, 0), true
		}
		return cpuName, g.disclose(cpuID, acknowledgePartnerSignalReply(sig, strong, medium, hq, isEN), strong, medium, hq, ackDisclosure(sig, strong, medium, hq)), true
	}

	// 2. Usuário perguntou ao CPU ("tem algo?", "tá forte?")
	if parsed.IsQuestion {
		return cpuName, g.disclose(cpuID, describeCPUHandReply(strong, medium, hq, isEN), strong, medium, hq, 0), true
	}

	return "", "", false
}

// recordTalk guarda a fala de um assento na mão atual (sob g.mu).
func (g *Game) recordTalk(playerID int, strength PartnerStrength, intent PartnerIntent, text string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.recordTalkLocked(playerID, strength, intent, text)
}

// cpuDisclosure classifica o que a CPU revelou sobre a própria mão numa
// resposta de chat (0 = não revelou força).
type cpuDisclosure int

// disclose devolve a resposta da CPU e registra, para os adversários, o
// quanto ela deixou escapar sobre a própria mão — sinal de truco é público:
// quem fala alto também informa a outra mesa.
func (g *Game) disclose(cpuID int, reply string, strong, medium int, hq float64, override cpuDisclosure) string {
	level := override
	if level == 0 {
		switch {
		case strong >= 2:
			level = cpuDisclosure(PartnerStrengthManilha)
		case strong == 1:
			level = cpuDisclosure(PartnerStrengthStrong)
		case medium >= 2:
			level = cpuDisclosure(PartnerStrengthMedium)
		case medium == 1 || hq >= 1.5:
			level = cpuDisclosure(PartnerStrengthMedium)
		default:
			level = cpuDisclosure(PartnerStrengthWeak)
		}
	}
	if level > 0 {
		g.recordTalk(cpuID, PartnerStrength(level), PartnerIntentNone, reply)
	}
	return reply
}

// ackDisclosure diz o que uma confirmação de sinal revelou de força própria
// ("eu até tô forte aqui", "estamos secos"...).
func ackDisclosure(sig PartnerSignal, strong, medium int, hq float64) cpuDisclosure {
	switch {
	case sig.Intent == PartnerIntentFold && strong >= 2:
		return cpuDisclosure(PartnerStrengthStrong)
	case (sig.Strength == PartnerStrengthManilha || sig.Strength == PartnerStrengthStrong) && (strong >= 1 || hq >= 3.5):
		return cpuDisclosure(PartnerStrengthStrong)
	case (sig.Strength == PartnerStrengthManilha || sig.Strength == PartnerStrengthStrong) && strong == 0 && hq < 1.5:
		return cpuDisclosure(PartnerStrengthWeak)
	case sig.Strength == PartnerStrengthWeak && (strong >= 2 || (strong == 1 && hq >= 4.5)):
		return cpuDisclosure(PartnerStrengthStrong)
	case sig.Strength == PartnerStrengthWeak && strong == 0 && hq < 1.5:
		return cpuDisclosure(PartnerStrengthWeak)
	}
	return 0
}

func describeCPUHandReply(strong, medium int, hq float64, isEN bool) string {
	switch {
	case strong >= 2:
		if isEN {
			return "I'm loaded here, partner! Feel free to call Truco!"
		}
		return "Tô voando aqui, parceiro! Pode confiar, chama truco se quiser!"
	case strong == 1 && hq >= 4.5:
		if isEN {
			return "I've got a strong manilha here! We're in good shape."
		}
		return "Tenho manilha forte aqui! Dá pra jogar tranquilo."
	case strong == 1 || medium >= 2:
		if isEN {
			return "I've got decent cards here, can definitely help hold the hand."
		}
		return "Tenho um joguinho bom aqui, dá pra segurar."
	case medium == 1 || hq >= 1.5:
		if isEN {
			return "So-so hand here, just medium cards. Let's play carefully."
		}
		return "Tô mais ou menos, só carta média. Vamos com calma."
	default:
		if isEN {
			return "Pretty dry on my side, partner... almost nothing here."
		}
		return "Tô seco, parceiro... praticamente nada aqui."
	}
}

func acknowledgePartnerSignalReply(sig PartnerSignal, strong, medium int, hq float64, isEN bool) string {
	if sig.Intent == PartnerIntentFaceDown {
		if isEN {
			return "Got it! I'll play face-down when the spot makes sense."
		}
		return "Fechado! Na hora certa eu jogo virada pra esconder."
	}
	if sig.Intent == PartnerIntentFold {
		if strong >= 2 {
			if isEN {
				return "Hear you, though I've got strong cards here — I'll be careful."
			}
			return "Entendido! Eu até tô forte aqui, mas vou jogar na cautela."
		}
		if isEN {
			return "Copy that, playing it safe and won't force Truco."
		}
		return "Beleza, vou segurar e não forçar truco."
	}
	if sig.Intent == PartnerIntentTruco {
		if strong >= 1 || sig.Strength >= PartnerStrengthStrong {
			if isEN {
				return "Let's go! I'll look for the right spot to call Truco!"
			}
			return "Bora! Vou procurar a brecha pra chamar truco!"
		}
		if isEN {
			return "I'm a bit light, but I'll trust your call!"
		}
		return "Tô meio leve aqui, mas vou confiar no teu jogo!"
	}

	switch sig.Strength {
	case PartnerStrengthManilha, PartnerStrengthStrong:
		if strong >= 1 || hq >= 3.5 {
			if isEN {
				return "Awesome! I've got cards too — let's press them!"
			}
			return "Show! Com o que eu tenho aqui também, vamos pra cima!"
		}
		if isEN {
			return "Nice! I'm weak here, so I'll play around you and hide cards if needed."
		}
		return "Beleza! Tô fraco aqui, então vou jogar pra você e esconder carta quando der."
	case PartnerStrengthMedium:
		if strong >= 1 {
			if isEN {
				return "Good enough — I've got a strong card to back us up."
			}
			return "Já ajuda! Eu tenho carta forte aqui pra segurar junto."
		}
		if isEN {
			return "Got it, let's feel out the table first."
		}
		return "Entendido, vamos sentir a mesa primeiro."
	case PartnerStrengthWeak:
		if strong >= 2 || (strong == 1 && hq >= 4.5) {
			if isEN {
				return "No worries, I've got strong cards — I'll carry this hand."
			}
			return "Tranquilo, eu seguro as pontas aqui."
		}
		if isEN {
			return "Oof, we're both light... let's play safe and fold if they call Truco."
		}
		return "Vish, estamos secos... melhor jogar na cautela e correr se trucarem."
	default:
		if sig.Intent == PartnerIntentCover {
			if isEN {
				return "Got it, I'll leave it to you and save my cards!"
			}
			return "Fechado, deixo contigo e economizo carta!"
		}
		if isEN {
			return "Got it, partner!"
		}
		return "Beleza, parceiro!"
	}
}
