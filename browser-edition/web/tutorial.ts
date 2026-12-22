// "How to play" tutorial, rendered inside the app shell so it inherits the
// site's dark-green/gold look and works offline with the bundle. English is
// the full version for first-time players; Portuguese mirrors it section by
// section. Content is static (no user input), so no escaping is needed.

import type { GameVariant, LocaleCode } from "./types";

function chip(label: string, note = "", red = false): string {
  return `<span class="tut-chip${red ? " tut-chip-red" : ""}"><strong>${label}</strong>${note ? `<small>${note}</small>` : ""}</span>`;
}

function section(id: string, title: string, body: string): string {
  return `<section class="tut-section" id="tut-${id}"><h3>${title}</h3>${body}</section>`;
}

function ladderTable(
  rows: Array<[string, string, string]>,
  caption: string,
  headers: [string, string, string],
): string {
  return `<div class="tut-table-wrap"><table class="tut-table">
    <caption class="sr-only">${caption}</caption>
    <thead><tr><th scope="col">${headers[0]}</th><th scope="col">${headers[1]}</th><th scope="col">${headers[2]}</th></tr></thead>
    <tbody>${rows
      .map(
        ([a, b, c]) =>
          `<tr><th scope="row">${a}</th><td>${b}</td><td>${c}</td></tr>`,
      )
      .join("")}</tbody></table></div>`;
}

function glossary(
  rows: Array<[string, string, string]>,
  caption: string,
  headers: [string, string, string],
): string {
  return `<div class="tut-table-wrap"><table class="tut-table tut-glossary">
    <caption class="sr-only">${caption}</caption>
    <thead><tr><th scope="col">${headers[0]}</th><th scope="col">${headers[1]}</th><th scope="col">${headers[2]}</th></tr></thead>
    <tbody>${rows
      .map(
        ([pt, en, meaning]) =>
          `<tr><th scope="row" lang="pt-BR">${pt}</th><td lang="en">${en}</td><td>${meaning}</td></tr>`,
      )
      .join("")}</tbody></table></div>`;
}

const EN_GLOSSARY: Array<[string, string, string]> = [
  ["truco", "truco (the call)", "The raise call itself — also the name of the game. Shouted, ideally."],
  ["tento", "point", "One point on the scoreboard. First to 12 tentos wins the match."],
  ["mão", "hand", "One deal: 3 cards each, best of 3 tricks. Also literally “hand”."],
  ["vaza", "trick", "One round of cards inside a hand. Win 2 of 3 vazas to take the hand."],
  ["manilha", "trump card", "The strongest cards of the hand. In Paulista they change every hand; in Mineiro they are fixed."],
  ["vira", "turn-up", "The card flipped face-up in Paulista that decides which rank is the manilha. Mineiro has no vira."],
  ["zap", "zap", "The 4 of clubs (4♣) when it is a manilha — the single strongest card in the game."],
  ["copas", "hearts", "The 7 of hearts (7♥) as a manilha; second strongest."],
  ["espadilha", "espadilha", "The ace of spades (A♠) as a manilha; third strongest."],
  ["pica-fumo", "pica-fumo", "The 7 of diamonds (7♦) as a manilha; fourth strongest."],
  ["pedir truco", "to call truco", "Raising the stakes of the current hand."],
  ["aceitar", "to accept", "Agreeing to play the hand for the raised value."],
  ["correr", "to run / fold", "Refusing a raise. The other side scores the previous value."],
  ["seis / nove / dez / doze", "six / nine / ten / twelve", "The raise calls after truco. Nove is Paulista-only; dez is Mineiro-only."],
  ["mão de onze / mão de dez", "hand of eleven / ten", "The special hand when a team is one step from the end (11 in Paulista, 10 in Mineiro)."],
  ["mão de ferro", "iron hand", "Both teams at the threshold (11×11 or 10×10): everyone plays blind."],
  ["carta virada", "face-down card", "Playing a card face down (from the 2nd trick) to hide its strength or throw it away."],
  ["parceiro", "partner", "Your teammate in 4-player games, sitting across from you."],
  ["sinal", "signal", "A discreet gesture telling your partner what you hold."],
  ["blefe", "bluff", "Calling truco with a weak hand to scare the other side into running."],
];

const PT_GLOSSARY: Array<[string, string, string]> = [
  ["truco", "truco (the call)", "O pedido de aumento — e também o nome do jogo. De preferência gritado."],
  ["tento", "point", "Um ponto no placar. Quem fizer 12 tentos primeiro vence a partida."],
  ["mão", "hand", "Uma distribuição: 3 cartas para cada um, melhor de 3 vazas."],
  ["vaza", "trick", "Uma rodada de cartas dentro da mão. Vença 2 de 3 vazas para levar a mão."],
  ["manilha", "trump card", "As cartas mais fortes da mão. No Paulista mudam a cada mão; no Mineiro são fixas."],
  ["vira", "turn-up", "A carta virada no Paulista que define qual valor é a manilha. O Mineiro não tem vira."],
  ["zap", "zap", "O 4 de paus (4♣) quando é manilha — a carta mais forte do jogo."],
  ["copas", "hearts", "O 7 de copas (7♥) como manilha; a segunda mais forte."],
  ["espadilha", "espadilha", "O ás de espadas (A♠) como manilha; a terceira mais forte."],
  ["pica-fumo", "pica-fumo", "O 7 de ouros (7♦) como manilha; a quarta mais forte."],
  ["pedir truco", "to call truco", "Aumentar o valor da mão atual."],
  ["aceitar", "to accept", "Concordar em jogar a mão pelo valor aumentado."],
  ["correr", "to run / fold", "Recusar o pedido. O outro lado marca o valor anterior."],
  ["seis / nove / dez / doze", "six / nine / ten / twelve", "Os pedidos depois do truco. Nove é só do Paulista; dez é só do Mineiro."],
  ["mão de onze / mão de dez", "hand of eleven / ten", "A mão especial quando um time está a um passo do fim (11 no Paulista, 10 no Mineiro)."],
  ["mão de ferro", "iron hand", "Os dois times no limite (11×11 ou 10×10): todo mundo joga no escuro."],
  ["carta virada", "face-down card", "Jogar uma carta encoberta (a partir da 2ª vaza) para esconder a força ou descartar."],
  ["parceiro", "partner", "Seu companheiro de dupla no jogo de 4, sentado à sua frente."],
  ["sinal", "signal", "Um gesto discreto para avisar o parceiro do que você tem."],
  ["blefe", "bluff", "Pedir truco com mão fraca para assustar o outro lado e fazê-lo correr."],
];

function tutorialEn(variant: GameVariant): string {
  const selected = variant === "mineiro" ? "Mineiro" : "Paulista";
  return `
  <p class="tut-lede">Truco is Brazil's loudest card game: a fast trick-taking game for
  2 players (1 vs 1) or 4 (two teams of two), built around bluffing and daring the other
  side to raise the stakes. You are about to play <strong>Truco ${selected}</strong> — this
  page explains both variants, Paulista and Mineiro, so you can switch any time.</p>

  ${section("goal", "1 · The goal: first to 12 points", `
    <p>The score is counted in <strong>tentos</strong> (points). The first player or team to
    reach <strong>12 tentos</strong> wins the match. A match is a series of short
    <strong>hands</strong> (<em>mãos</em>); winning a hand earns the points it is currently
    worth — and that value can grow a lot when someone calls <strong>truco</strong>.</p>
  `)}

  ${section("deck", "2 · The deck: 40 cards", `
    <p>Truco uses a stripped deck: the 8s, 9s, 10s and jokers are removed, leaving
    <strong>40 cards</strong> — 4, 5, 6, 7, Q, J, K, A, 2 and 3 in each of the four suits
    (♣ clubs/<em>paus</em>, ♥ hearts/<em>copas</em>, ♠ spades/<em>espadas</em>,
    ♦ diamonds/<em>ouros</em>). Everyone is dealt just <strong>3 cards</strong> per hand,
    so every card matters.</p>
    <p>Ordinary cards rank in this order, strongest first — note how unusual it is:</p>
    <div class="tut-chips">${["3", "2", "A", "K", "J", "Q", "7", "6", "5", "4"].map((r) => chip(r)).join('<span class="tut-gt">&gt;</span>')}</div>
    <p>Suits do not matter for ordinary cards: a 3♥ and a 3♠ are exactly equal. If the
    strongest cards of a trick tie between opposing teams, the trick is tied (more on ties below).</p>
  `)}

  ${section("hand", "3 · Anatomy of a hand: 3 tricks", `
    <p>Each hand is best of three <strong>tricks</strong> (<em>vazas</em>). In each trick,
    players take turns playing one card; there is <strong>no obligation to follow suit</strong> —
    play any card you like. The strongest card wins the trick, and the trick winner leads the next one.</p>
    <ul>
      <li>Win <strong>2 of the 3 tricks</strong> and your side takes the hand and its points.</li>
      <li><strong>Ties:</strong> the first trick is king. If trick 1 ties, whoever wins trick 2
      takes the hand; if trick 2 ties, the winner of trick 1 takes it; if all three tie, nobody scores.</li>
      <li>From the 2nd trick on you may play a card <strong>face down</strong>
      (<em>carta virada</em>) — it cannot win the trick, but it hides what you are keeping.</li>
      <li>In 4-player games your <strong>partner</strong> sits across from you. You win and lose together.</li>
    </ul>
  `)}

  ${section("manilhas", "4 · Manilhas: the trump cards", `
    <p>Four special cards, the <strong>manilhas</strong>, beat everything else — even a 3.
    Among themselves they always rank by suit: ♣ clubs &gt; ♥ hearts &gt; ♠ spades &gt; ♦ diamonds.
    The two variants differ in <em>which</em> cards are manilhas:</p>
    <div class="tut-variant-grid">
      <article class="tut-variant-card${variant === "paulista" ? " tut-variant-selected" : ""}">
        <h4>Truco Paulista — the vira decides</h4>
        <p>One card is flipped face-up next to the deck: the <strong>vira</strong> (turn-up).
        The manilha rank is the <strong>next rank after the vira</strong> in the cycle
        4 → 5 → 6 → 7 → Q → J → K → A → 2 → 3 → back to 4.</p>
        <p>Example: vira is 6♦, so every <strong>7</strong> is a manilha this hand:
        7♣ &gt; 7♥ &gt; 7♠ &gt; 7♦ &gt; any 3. Next hand, a new vira, new manilhas.</p>
      </article>
      <article class="tut-variant-card${variant === "mineiro" ? " tut-variant-selected" : ""}">
        <h4>Truco Mineiro — fixed manilhas, no vira</h4>
        <p>There is no turn-up. The same four cards are manilhas in every hand, strongest first:</p>
        <div class="tut-chips">
          ${chip("4♣", "zap")}<span class="tut-gt">&gt;</span>
          ${chip("7♥", "copas", true)}<span class="tut-gt">&gt;</span>
          ${chip("A♠", "espadilha")}<span class="tut-gt">&gt;</span>
          ${chip("7♦", "pica-fumo", true)}
        </div>
        <p>Every other 4, 7 and ace is an ordinary card. Because the manilhas never change,
        Mineiro is a game of counting: if the zap has already appeared, the 7♥ is the boss.</p>
      </article>
    </div>
    <p>Full strength order, strongest first: the four manilhas, then
    3 &gt; 2 &gt; A &gt; K &gt; J &gt; Q &gt; 7 &gt; 6 &gt; 5 &gt; 4
    (skipping whichever rank is the manilha in Paulista, and the four fixed cards in Mineiro).</p>
  `)}

  ${section("truco", "5 · Calling truco: raising the stakes", `
    <p>This is the heart of the game. On your turn, instead of (or before) playing a card,
    you may shout <strong>“Truco!”</strong> to raise what the hand is worth. The other side must answer:</p>
    <ul>
      <li><strong>Accept</strong> (<em>aceitar</em>) — play on for the new value.</li>
      <li><strong>Run</strong> (<em>correr</em>, fold) — give up the hand; the caller scores the
      <em>previous</em> value immediately.</li>
      <li><strong>Raise back</strong> — accept and immediately raise to the next rung
      (“Seis!”), throwing the decision back at the caller.</li>
    </ul>
    <p>The ladders differ by variant:</p>
    ${ladderTable(
      [
        ["Paulista", "Hand starts worth <strong>1</strong>", "Truco <strong>3</strong> → Seis <strong>6</strong> → Nove <strong>9</strong> → Doze <strong>12</strong>"],
        ["Mineiro", "Hand starts worth <strong>2</strong>", "Truco <strong>4</strong> → Seis <strong>6</strong> → Dez <strong>10</strong> → Doze <strong>12</strong>"],
      ],
      "Stakes progression by variant",
      ["Variant", "Starting stake", "Raise ladder"],
    )}
    <p>So in Paulista, if you call truco (3) and they run, you score the 1 point the hand was
    worth before the call. If they accept, the hand is worth 3; if they raise to seis (6) and
    <em>you</em> run, they score 3. Twelve is the ceiling — a hand worth 12 usually decides the match.</p>
    <p>Calling truco with a terrible hand is not just allowed, it is a time-honoured
    <strong>bluff</strong> (<em>blefe</em>). Half of truco is reading whether the shout is real.</p>
  `)}

  ${section("special", "6 · Hand of 11 / hand of 10, and the iron hand", `
    <p>Near the finish line the rules tighten, so nobody can steal the match with a cheap bluff:</p>
    <ul>
      <li><strong>Paulista, at 11 points — mão de onze (hand of eleven):</strong> the team on 11
      looks at its cards (in 4-player games partners may see each other's hands) and chooses:
      <strong>play the hand for 3 points</strong>, or <strong>run and give the opponents 1 point</strong>.
      Nobody may call truco — in fact, calling truco while on 11 points in Paulista
      <strong>loses the match on the spot</strong>.</li>
      <li><strong>Mineiro, at 10 points — mão de dez (hand of ten):</strong> same idea, Mineiro numbers:
      <strong>play for 4 points</strong> or <strong>run and give 2</strong>. Truco calls are simply blocked.</li>
      <li><strong>Both teams at the threshold — mão de ferro (iron hand):</strong>
      11×11 in Paulista, 10×10 in Mineiro. Everyone plays <strong>blind</strong>: you cannot see
      even your own cards, you just pick one and hope. The hand is worth 1 point in Paulista,
      2 in Mineiro, and there are no truco calls. Pure theatre — and often the decider.</li>
    </ul>
  `)}

  ${section("bluff", "7 · Bluffing and partner signals", `
    <p>Truco is a social game. Table talk, acting confident with nothing, and acting scared
    with the zap are all part of it. In 4-player games, partners traditionally agree on discreet
    <strong>signals</strong> (<em>sinais</em>) — a wink for the zap, raised eyebrows for a manilha,
    a pout for “I have nothing” — so the team can decide together whether to accept a truco.
    Signals must be subtle: if the opponents read them, they will use them against you.
    Online, a short chat message to your partner plays the same role; never reveal your cards
    where opponents can see them.</p>
    <p>Beginner tips: protect your manilha for the trick that matters, remember which manilhas
    have already appeared, and do not be afraid to run — giving up 1 or 2 points beats losing 6.</p>
  `)}

  ${section("example", "8 · A hand, step by step (Paulista)", `
    <p>The vira is <strong>6♦</strong>, so the manilhas are the <strong>7s</strong>
    (7♣ &gt; 7♥ &gt; 7♠ &gt; 7♦). Your cards: <strong>7♣</strong> (the zap, strongest card in the game),
    <strong>3♥</strong> and <strong>4♠</strong>. The hand is worth 1 point. You lead.</p>
    <ol>
      <li><strong>Trick 1:</strong> you play the weak 4♠ to probe. Your opponent plays 2♦ and
      takes the trick (2 &gt; 4). They lead trick 2. Score in tricks: 0–1.</li>
      <li><strong>Trick 2:</strong> they lead K♠. On your turn, before playing, you call
      <strong>“Truco!”</strong> — the hand would become worth 3. They accept. You play 3♥,
      which beats the K. Tricks: 1–1, and you lead the decider.</li>
      <li><strong>Trick 3:</strong> you play the 7♣ zap. Nothing beats it; their A♦ is just an
      ordinary card. You take the trick, the hand, and <strong>3 tentos</strong>.</li>
    </ol>
    <p>In Mineiro the same drama runs on the other ladder: the hand starts at 2, truco makes it
    4, and your 7♣ would be an ordinary 7 — only 4♣, 7♥, A♠ and 7♦ are manilhas.</p>
  `)}

  ${section("glossary", "9 · Glossary (Portuguese → English)", glossary(EN_GLOSSARY, "Portuguese to English Truco glossary", ["Portuguese", "English", "Meaning"]))}

  <p class="tut-outro">That is everything you need. Pick Paulista or Mineiro on the home
  screen, start against the computer, and shout your first truco — boa sorte!</p>`;
}

function tutorialPt(variant: GameVariant): string {
  const selected = variant === "mineiro" ? "Mineiro" : "Paulista";
  return `
  <p class="tut-lede">O truco é o jogo de cartas mais barulhento do Brasil: rápido, de vazas,
  para 2 jogadores (1 contra 1) ou 4 (duas duplas), feito de blefe e de desafiar o outro lado
  a aumentar a aposta. Você vai jogar <strong>Truco ${selected}</strong> — esta página explica
  as duas variantes, Paulista e Mineiro, para você trocar quando quiser.
  <em>(English version: use the EN toggle above — “How to play”.)</em></p>

  ${section("goal", "1 · O objetivo: 12 tentos primeiro", `
    <p>O placar é contado em <strong>tentos</strong>. Quem fizer <strong>12 tentos</strong>
    primeiro vence a partida. Uma partida é uma sequência de <strong>mãos</strong> curtas;
    vencer uma mão rende os pontos que ela vale no momento — e esse valor pode crescer muito
    quando alguém pede <strong>truco</strong>.</p>
  `)}

  ${section("deck", "2 · O baralho: 40 cartas", `
    <p>O truco usa baralho enxuto: saem os 8, 9, 10 e curingas, sobram <strong>40 cartas</strong> —
    4, 5, 6, 7, Q, J, K, A, 2 e 3 de cada naipe (♣ paus, ♥ copas, ♠ espadas, ♦ ouros).
    Cada jogador recebe só <strong>3 cartas</strong> por mão, então cada carta importa.</p>
    <p>As cartas comuns valem nesta ordem, da mais forte para a mais fraca:</p>
    <div class="tut-chips">${["3", "2", "A", "K", "J", "Q", "7", "6", "5", "4"].map((r) => chip(r)).join('<span class="tut-gt">&gt;</span>')}</div>
    <p>O naipe não importa nas cartas comuns: 3♥ e 3♠ empatam. Se as cartas mais fortes de uma
    vaza empatarem entre times adversários, a vaza empata (detalhes abaixo).</p>
  `)}

  ${section("hand", "3 · Anatomia de uma mão: 3 vazas", `
    <p>Cada mão é melhor de três <strong>vazas</strong>. Em cada vaza, cada um joga uma carta na
    sua vez; <strong>não é obrigatório seguir o naipe</strong> — jogue a carta que quiser.
    A carta mais forte leva a vaza, e quem levou sai na próxima.</p>
    <ul>
      <li>Vença <strong>2 das 3 vazas</strong> e seu lado leva a mão e os pontos dela.</li>
      <li><strong>Empates:</strong> a primeira vaza manda. Se a 1ª empatar, quem vencer a 2ª leva
      a mão; se a 2ª empatar, leva quem venceu a 1ª; se as três empatarem, ninguém pontua.</li>
      <li>Da 2ª vaza em diante dá para jogar <strong>carta virada</strong> (encoberta) — ela não
      vence a vaza, mas esconde o que você está guardando.</li>
      <li>No jogo de 4, seu <strong>parceiro</strong> senta à sua frente. Vocês ganham e perdem juntos.</li>
    </ul>
  `)}

  ${section("manilhas", "4 · Manilhas: as cartas mais fortes", `
    <p>Quatro cartas especiais, as <strong>manilhas</strong>, vencem tudo — até um 3.
    Entre elas, a ordem é sempre pelo naipe: ♣ paus &gt; ♥ copas &gt; ♠ espadas &gt; ♦ ouros.
    As variantes diferem em <em>quais</em> cartas são manilhas:</p>
    <div class="tut-variant-grid">
      <article class="tut-variant-card${variant === "paulista" ? " tut-variant-selected" : ""}">
        <h4>Truco Paulista — a vira decide</h4>
        <p>Uma carta é virada ao lado do monte: a <strong>vira</strong>. A manilha é o
        <strong>valor seguinte ao da vira</strong> no ciclo 4 → 5 → 6 → 7 → Q → J → K → A → 2 → 3 → volta ao 4.</p>
        <p>Exemplo: vira 6♦, então todo <strong>7</strong> é manilha nesta mão:
        7♣ &gt; 7♥ &gt; 7♠ &gt; 7♦ &gt; qualquer 3. Na mão seguinte, nova vira, novas manilhas.</p>
      </article>
      <article class="tut-variant-card${variant === "mineiro" ? " tut-variant-selected" : ""}">
        <h4>Truco Mineiro — manilhas fixas, sem vira</h4>
        <p>Não tem vira. As mesmas quatro cartas são manilhas em toda mão, da mais forte para a mais fraca:</p>
        <div class="tut-chips">
          ${chip("4♣", "zap")}<span class="tut-gt">&gt;</span>
          ${chip("7♥", "copas", true)}<span class="tut-gt">&gt;</span>
          ${chip("A♠", "espadilha")}<span class="tut-gt">&gt;</span>
          ${chip("7♦", "pica-fumo", true)}
        </div>
        <p>Qualquer outro 4, 7 ou ás é carta comum. Como as manilhas nunca mudam, o Mineiro é
        jogo de contar: se o zap já saiu, o 7♥ é o dono da mesa.</p>
      </article>
    </div>
    <p>Ordem completa de força: as quatro manilhas, depois
    3 &gt; 2 &gt; A &gt; K &gt; J &gt; Q &gt; 7 &gt; 6 &gt; 5 &gt; 4
    (pulando o valor da manilha no Paulista, e as quatro cartas fixas no Mineiro).</p>
  `)}

  ${section("truco", "5 · Pedir truco: aumentar a aposta", `
    <p>É o coração do jogo. Na sua vez, em vez de (ou antes de) jogar uma carta, você pode
    gritar <strong>“Truco!”</strong> para aumentar o valor da mão. O outro lado precisa responder:</p>
    <ul>
      <li><strong>Aceitar</strong> — jogar pelo novo valor.</li>
      <li><strong>Correr</strong> — desistir da mão; quem pediu marca na hora o valor
      <em>anterior</em> ao pedido.</li>
      <li><strong>Aumentar de volta</strong> — aceitar e já pedir o próximo degrau
      (“Seis!”), devolvendo a decisão para quem pediu.</li>
    </ul>
    <p>As escadas de valores mudam por variante:</p>
    ${ladderTable(
      [
        ["Paulista", "A mão começa valendo <strong>1</strong>", "Truco <strong>3</strong> → Seis <strong>6</strong> → Nove <strong>9</strong> → Doze <strong>12</strong>"],
        ["Mineiro", "A mão começa valendo <strong>2</strong>", "Truco <strong>4</strong> → Seis <strong>6</strong> → Dez <strong>10</strong> → Doze <strong>12</strong>"],
      ],
      "Escada de pontos por variante",
      ["Variante", "Valor inicial", "Escada de aumentos"],
    )}
    <p>No Paulista, se você pedir truco (3) e eles correrem, você marca o 1 tento que a mão
    valia antes. Se aceitarem, a mão vale 3; se aumentarem para seis (6) e <em>você</em> correr,
    eles marcam 3. Doze é o teto — uma mão valendo 12 geralmente decide a partida.</p>
    <p>Pedir truco com a mão horrível não só pode, como é tradição: é o <strong>blefe</strong>.
    Metade do truco é adivinhar se o grito é verdade.</p>
  `)}

  ${section("special", "6 · Mão de onze / mão de dez e mão de ferro", `
    <p>Perto do fim, as regras apertam para ninguém roubar a partida no blefe barato:</p>
    <ul>
      <li><strong>Paulista, com 11 pontos — mão de onze:</strong> o time com 11 olha as cartas
      (em duplas, os parceiros podem ver a mão um do outro) e escolhe:
      <strong>jogar a mão valendo 3</strong> ou <strong>correr e entregar 1</strong> ao adversário.
      Ninguém pode pedir truco — aliás, pedir truco com 11 pontos no Paulista
      <strong>perde a partida na hora</strong>.</li>
      <li><strong>Mineiro, com 10 pontos — mão de dez:</strong> a mesma ideia com números mineiros:
      <strong>jogar valendo 4</strong> ou <strong>correr e entregar 2</strong>. Pedidos de truco ficam bloqueados.</li>
      <li><strong>Os dois times no limite — mão de ferro:</strong> 11×11 no Paulista, 10×10 no Mineiro.
      Todo mundo joga <strong>no escuro</strong>: você não vê nem as próprias cartas, só escolhe uma
      e torce. A mão vale 1 tento no Paulista e 2 no Mineiro, sem pedidos de truco.</li>
    </ul>
  `)}

  ${section("bluff", "7 · Blefe e sinais com o parceiro", `
    <p>Truco é jogo social: conversa, cara de confiante sem nada e cara de assustado com o zap
    fazem parte. Em duplas, os parceiros combinam <strong>sinais</strong> discretos — piscada para
    o zap, sobrancelha levantada para manilha, bico para “não tenho nada” — para decidir juntos
    se aceitam um truco. O sinal tem que ser sutil: se o adversário ler, usa contra vocês.
    Online, uma mensagem curta no chat para o parceiro faz esse papel; nunca revele suas cartas
    onde o adversário possa ver.</p>
    <p>Dicas para começar: guarde a manilha para a vaza que importa, lembre quais manilhas já
    saíram e não tenha medo de correr — entregar 1 ou 2 tentos é melhor que perder 6.</p>
  `)}

  ${section("example", "8 · Uma mão passo a passo (Paulista)", `
    <p>A vira é <strong>6♦</strong>, então as manilhas são os <strong>7</strong>
    (7♣ &gt; 7♥ &gt; 7♠ &gt; 7♦). Suas cartas: <strong>7♣</strong> (o zap, a mais forte do jogo),
    <strong>3♥</strong> e <strong>4♠</strong>. A mão vale 1 tento. Você sai.</p>
    <ol>
      <li><strong>1ª vaza:</strong> você joga o 4♠ fraco para sondar. O adversário joga 2♦ e leva
      (2 &gt; 4). Ele sai na 2ª. Vazas: 0–1.</li>
      <li><strong>2ª vaza:</strong> ele sai de K♠. Na sua vez, antes de jogar, você pede
      <strong>“Truco!”</strong> — a mão passaria a valer 3. Ele aceita. Você joga o 3♥, que vence
      o K. Vazas: 1–1, e você sai na decisiva.</li>
      <li><strong>3ª vaza:</strong> você joga o zap 7♣. Nada vence; o A♦ dele é só carta comum.
      Você leva a vaza, a mão e <strong>3 tentos</strong>.</li>
    </ol>
    <p>No Mineiro o mesmo drama roda na outra escada: a mão começa valendo 2, truco leva para 4,
    e o seu 7♣ seria um 7 comum — só 4♣, 7♥, A♠ e 7♦ são manilhas.</p>
  `)}

  ${section("glossary", "9 · Glossário (português → inglês)", glossary(PT_GLOSSARY, "Glossário de termos do Truco", ["Português", "Inglês", "Significado"]))}

  <p class="tut-outro">É tudo o que você precisa. Escolha Paulista ou Mineiro na tela inicial,
  comece contra o computador e grite seu primeiro truco — boa sorte!</p>`;
}

export function renderTutorial(
  lang: LocaleCode,
  variant: GameVariant,
  labels: { title: string; back: string },
): string {
  const en = lang === "en-US";
  const toc: Array<[string, string]> = en
    ? [
        ["goal", "Goal"],
        ["deck", "Deck"],
        ["hand", "Hand & tricks"],
        ["manilhas", "Manilhas"],
        ["truco", "Calling truco"],
        ["special", "Hand of 10/11"],
        ["bluff", "Bluff & signals"],
        ["example", "Example hand"],
        ["glossary", "Glossary"],
      ]
    : [
        ["goal", "Objetivo"],
        ["deck", "Baralho"],
        ["hand", "Mão e vazas"],
        ["manilhas", "Manilhas"],
        ["truco", "Pedir truco"],
        ["special", "Mão de 10/11"],
        ["bluff", "Blefe e sinais"],
        ["example", "Exemplo"],
        ["glossary", "Glossário"],
      ];
  return `
  <article class="surface-card tutorial-card" lang="${en ? "en" : "pt-BR"}">
    <div class="tut-head">
      <div>
        <p class="eyebrow">${en ? "Truco Paulista & Mineiro" : "Truco Paulista e Mineiro"}</p>
        <h1>${labels.title}</h1>
      </div>
      <div class="tut-head-actions">
        <div class="tut-lang-toggle" role="group" aria-label="${en ? "Tutorial language" : "Idioma do tutorial"}">
          <button type="button" class="tut-lang-btn${en ? " is-active" : ""}" data-tutorial-lang="en-US" aria-pressed="${en}">EN</button>
          <button type="button" class="tut-lang-btn${!en ? " is-active" : ""}" data-tutorial-lang="pt-BR" aria-pressed="${!en}">PT</button>
        </div>
        <button type="button" class="ghost-button" data-close-tutorial="true">${labels.back}</button>
      </div>
    </div>
    <nav class="tut-toc" aria-label="${en ? "Tutorial sections" : "Seções do tutorial"}">
      ${toc.map(([id, label]) => `<button type="button" class="tut-toc-btn" data-tutorial-scroll="tut-${id}">${label}</button>`).join("")}
    </nav>
    ${en ? tutorialEn(variant) : tutorialPt(variant)}
    <div class="tut-footer">
      <button type="button" class="primary-button" data-close-tutorial="true">${labels.back}</button>
    </div>
  </article>`;
}
