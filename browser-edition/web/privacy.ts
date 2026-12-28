// Privacy policy ("Política de Privacidade"), rendered inside the app shell
// like the tutorial so it inherits the site look and works offline with the
// bundle. The text mirrors docs/PRIVACY.md in the repository and describes
// only what the code actually does — no account, no analytics, sessions in
// memory. Content is static (no user input), so no escaping is needed.

import type { LocaleCode } from "./types";

function section(id: string, title: string, body: string): string {
  return `<section class="tut-section" id="priv-${id}"><h3>${title}</h3>${body}</section>`;
}

const ISSUES_URL = "https://github.com/gibavargas/truco-tui/issues";
const SOURCE_URL = "https://github.com/gibavargas/truco-tui";

function privacyPt(): string {
  return `
  <p class="tut-lede">O Truco Paulista e Mineiro (truco.jvguidi.com.br e os clientes do
  projeto truco-tui) é um jogo gratuito, <strong>sem cadastro, sem anúncios e sem
  rastreamento</strong>. Esta política explica, em linguagem simples, quais dados o jogo
  usa para funcionar e por quanto tempo. Vigência: <strong>18 de dezembro de 2026</strong>.</p>

  ${section("operador", "1 · Quem opera o serviço", `
    <p>O jogo é um projeto pessoal de código aberto mantido por <strong>João
    (gibavargas no GitHub)</strong>. Não há empresa, cobrança nem venda de dados.
    O canal de contato é o repositório do projeto:
    <a href="${ISSUES_URL}" target="_blank" rel="noopener noreferrer">github.com/gibavargas/truco-tui/issues<span class="sr-only"> (abre em nova aba)</span></a>.
    Código-fonte (AGPL-3.0-only):
    <a href="${SOURCE_URL}" target="_blank" rel="noopener noreferrer">github.com/gibavargas/truco-tui<span class="sr-only"> (abre em nova aba)</span></a>.</p>
  `)}

  ${section("dados", "2 · Dados usados para jogar", `
    <ul>
      <li><strong>Apelido de jogador:</strong> o nome que você digita para sentar à mesa.
      Ele é mostrado aos outros jogadores da mesma mesa. Não precisa ser seu nome real —
      use um apelido.</li>
      <li><strong>Estado da partida:</strong> cartas, placar, pedidos de truco e o
      <strong>chat da mesa</strong>, enquanto a partida existe. O chat é entregue aos
      participantes da mesa; não é gravado em banco de dados.</li>
      <li><strong>Sessão temporária:</strong> ao abrir o site, o servidor cria uma sessão
      identificada por um código aleatório, guardada <strong>na memória do servidor</strong>.
      Sessões paradas por mais de <strong>2 horas</strong> são apagadas automaticamente,
      junto com a pasta temporária da sessão.</li>
      <li><strong>Fila pública:</strong> ao entrar na fila, ficam na memória do servidor o
      seu apelido, a variante e o tamanho de mesa escolhidos, enquanto você espera.
      Se a aba parar de responder por <strong>30 segundos</strong>, você sai da fila.</li>
      <li><strong>Endereço IP:</strong> usado apenas para limitar abuso (rate limit) na
      fila pública e no relay, em contadores temporários na memória. O jogo não monta
      histórico de IPs nem perfil de jogador.</li>
    </ul>
    <p>Não pedimos e-mail, telefone, documento, localização nem dados de pagamento —
    não há contas nem compras no jogo.</p>
  `)}

  ${section("navegador", "3 · O que fica no seu navegador", `
    <p>O site <strong>não usa cookies</strong> nem ferramentas de analytics. Ele guarda
    apenas preferências no armazenamento local do seu navegador (localStorage):
    idioma, variante preferida (Paulista/Mineiro), estilo da CPU, som ligado/desligado, seu apelido e, se você configurar,
    o endereço de um relay. Durante uma partida ativa, um token opaco temporário de retomada
    (expira em até 30 minutos e é apagado ao sair) também fica no localStorage para reconectar
    a aba após queda de rede. O código da sessão atual fica no sessionStorage e some
    quando a aba fecha. O site também pode registrar um Service Worker para guardar
    exclusivamente arquivos estáticos técnicos do jogo (HTML/CSS/JS/WASM/fontes) em cache
    local, sem dados pessoais nem cookies. Você pode apagar tudo isso limpando os dados do site no
    navegador — o jogo continua funcionando, só esquece as preferências.</p>
  `)}

  ${section("conexoes", "4 · Como a partida online se conecta", `
    <ul>
      <li><strong>Site e fila pública:</strong> as mesas rodam no servidor do jogo e o
      tráfego passa pela infraestrutura da <strong>Cloudflare</strong> (túnel e rede de
      entrega), que processa dados técnicos de conexão (como IP e cabeçalhos HTTP)
      conforme a política dela.</li>
      <li><strong>Convite entre amigos (P2P):</strong> nos clientes de terminal/desktop, a
      partida pode conectar os jogadores diretamente entre si ou por um relay quando a
      rede não permite conexão direta. Nesse modo, o aparelho de quem hospeda a mesa
      processa a partida, e os participantes veem apelidos e chat uns dos outros.
      Sessões de relay expiram em até <strong>6 horas</strong>.</li>
      <li><strong>Embaralhamento:</strong> para misturar aleatoriedade ao embaralhar, o
      jogo pode consultar serviços públicos de números aleatórios (como random.org,
      NIST, Inmetro e drand). Nenhum dado seu é enviado — esses serviços veem apenas
      a requisição vinda do servidor ou do seu aparelho.</li>
    </ul>
  `)}

  ${section("retencao", "5 · Por quanto tempo e compartilhamento", `
    <p>Não há banco de dados de jogadores. Os dados de partida existem enquanto a
    sessão/mesa existe e são apagados quando ela fecha ou expira (prazos acima).
    O servidor mantém apenas registros técnicos mínimos de operação (por exemplo,
    horário de início e contagem de sessões expiradas), sem conteúdo de chat.
    O servidor web que entrega o site mantém logs técnicos de acesso (data e
    hora, endereço pedido, status, referer e navegador). Num servidor, eles
    são rotacionados a cada dia e guardados por até 15 dias; no outro, ficam
    só em memória e são apagados quando a máquina reinicia (ou truncados
    manualmente). Pelo túnel da Cloudflare eles não registram o seu IP.
    Não vendemos nem compartilhamos dados com anunciantes. O compartilhamento se
    limita à infraestrutura necessária para o jogo funcionar (Cloudflare/hospedagem
    e os serviços de aleatoriedade citados).</p>
  `)}

  ${section("direitos", "6 · Seus direitos (LGPD)", `
    <p>Tratamos o mínimo necessário para executar o jogo que você pediu para jogar
    (execução do serviço e legítimo interesse na segurança/antiabuso, nos termos da
    LGPD). Como não há conta nem histórico, na prática: para <strong>apagar seus
    dados</strong>, basta fechar a aba/mesa (a sessão expira sozinha) e limpar os dados
    do site no navegador. Para dúvidas, pedidos de acesso ou exclusão, ou qualquer
    questão de privacidade, abra uma issue em
    <a href="${ISSUES_URL}" target="_blank" rel="noopener noreferrer">github.com/gibavargas/truco-tui/issues<span class="sr-only"> (abre em nova aba)</span></a>
    — sem publicar dados pessoais na issue; combinamos um canal privado por lá se
    for necessário.</p>
  `)}

  ${section("menores", "7 · Menores de idade", `
    <p>O jogo é um carteado de blefe sem apostas nem dinheiro real. Menores devem
    jogar com conhecimento dos responsáveis. Como não coletamos cadastro, pedimos
    apenas que ninguém — menor ou adulto — coloque dados pessoais no apelido ou no chat.</p>
  `)}

  ${section("seguranca", "8 · Segurança e mudanças", `
    <p>As conexões do site usam HTTPS e o tráfego de partida usa canais cifrados
    (TLS/QUIC) quando aplicável. Nenhum sistema é 100% seguro: não compartilhe o link
    de convite da sua mesa com quem você não quer na partida. Se esta política mudar,
    a nova versão será publicada nesta página com a data de vigência atualizada, e o
    histórico fica visível no repositório do projeto.</p>
  `)}`;
}

function privacyEn(): string {
  return `
  <p class="tut-lede">Truco Paulista &amp; Mineiro (truco.jvguidi.com.br and the truco-tui
  clients) is a free game with <strong>no sign-up, no ads and no tracking</strong>.
  This policy explains, in plain language, what data the game uses to run and for how
  long. Effective: <strong>December 18, 2026</strong>.</p>

  ${section("operator", "1 · Who operates the service", `
    <p>The game is a personal open-source project maintained by <strong>João
    (gibavargas on GitHub)</strong>. There is no company behind it, no charges and no
    sale of data. The contact channel is the project repository:
    <a href="${ISSUES_URL}" target="_blank" rel="noopener noreferrer">github.com/gibavargas/truco-tui/issues<span class="sr-only"> (opens in new tab)</span></a>.
    Source code (AGPL-3.0-only):
    <a href="${SOURCE_URL}" target="_blank" rel="noopener noreferrer">github.com/gibavargas/truco-tui<span class="sr-only"> (opens in new tab)</span></a>.</p>
  `)}

  ${section("data", "2 · Data used to play", `
    <ul>
      <li><strong>Player nickname:</strong> the name you type to sit at a table. It is
      shown to the other players at the same table. It does not need to be your real
      name — use a nickname.</li>
      <li><strong>Match state:</strong> cards, score, truco calls and the
      <strong>table chat</strong>, while the match exists. Chat is delivered to the
      table participants; it is not stored in a database.</li>
      <li><strong>Temporary session:</strong> when you open the site, the server creates
      a session identified by a random code, kept <strong>in server memory</strong>.
      Sessions idle for more than <strong>2 hours</strong> are deleted automatically,
      along with the session's temporary folder.</li>
      <li><strong>Public queue:</strong> while you wait in the queue, the server keeps
      your nickname, chosen variant and table size in memory. If your tab stops
      responding for <strong>30 seconds</strong>, you leave the queue.</li>
      <li><strong>IP address:</strong> used only for abuse rate limiting in the public
      queue and the relay, in temporary in-memory counters. The game builds no IP
      history and no player profile.</li>
    </ul>
    <p>We never ask for email, phone, documents, location or payment data — there are
    no accounts and no purchases in the game.</p>
  `)}

  ${section("browser", "3 · What stays in your browser", `
    <p>The site uses <strong>no cookies</strong> and no analytics tools. It only stores
    preferences in your browser's local storage (localStorage): language, preferred
    variant (Paulista/Mineiro), CPU style, sound on/off, your nickname and, if you set one, a relay address.
    During an active match, a temporary opaque resume token (expires within 30 minutes and is
    cleared on leave) is also stored in localStorage so your tab can reconnect after a network drop.
    The current session code lives in sessionStorage and disappears when the tab
    closes. The site may also register a Service Worker to cache only technical static game
    assets (HTML/CSS/JS/WASM/fonts) locally, with no personal data or cookies. You can erase all of it by clearing the site's data in your browser —
    the game keeps working, it just forgets your preferences.</p>
  `)}

  ${section("connections", "4 · How online matches connect", `
    <ul>
      <li><strong>Website and public queue:</strong> tables run on the game server and
      traffic goes through <strong>Cloudflare</strong> infrastructure (tunnel and
      delivery network), which processes technical connection data (such as IP and
      HTTP headers) under its own policy.</li>
      <li><strong>Invite play with friends (P2P):</strong> in the terminal/desktop
      clients, a match may connect players directly to each other, or through a relay
      when the network does not allow a direct connection. In that mode, the host's
      device runs the match, and participants see each other's nicknames and chat.
      Relay sessions expire within <strong>6 hours</strong>.</li>
      <li><strong>Shuffling:</strong> to mix extra randomness into the shuffle, the game
      may query public randomness services (such as random.org, NIST, Inmetro and
      drand). None of your data is sent — those services only see the request coming
      from the server or your device.</li>
    </ul>
  `)}

  ${section("retention", "5 · Retention and sharing", `
    <p>There is no player database. Match data exists while the session/table exists
    and is deleted when it closes or expires (timeframes above). The server keeps
    only minimal technical operation logs (for example, start time and expired-session
    counts), with no chat content. The web server that delivers the site keeps
    technical access logs (date and time, requested address, status, referer
    and browser). On one server they are rotated daily and kept for up to
    15 days; on the other they live only in memory and are erased when the
    machine restarts (or truncated manually). Through the Cloudflare tunnel
    they do not record your IP. We do not sell or share data
    with advertisers.
    Sharing is limited to the infrastructure needed for the game to run
    (Cloudflare/hosting and the randomness services mentioned).</p>
  `)}

  ${section("rights", "6 · Your rights", `
    <p>We process only the minimum needed to run the game you asked to play (service
    execution and legitimate interest in security/anti-abuse, under Brazil's LGPD).
    Since there is no account and no history, in practice: to <strong>delete your
    data</strong>, just close the tab/table (the session expires on its own) and clear
    the site's data in your browser. For questions, access or deletion requests, or
    any privacy matter, open an issue at
    <a href="${ISSUES_URL}" target="_blank" rel="noopener noreferrer">github.com/gibavargas/truco-tui/issues<span class="sr-only"> (opens in new tab)</span></a>
    — please do not post personal data in the issue; we can arrange a private channel
    from there if needed.</p>
  `)}

  ${section("minors", "7 · Minors", `
    <p>This is a bluffing card game with no betting and no real money. Minors should
    play with their guardians' knowledge. Since we collect no registration data, we
    only ask that nobody — minor or adult — puts personal data in their nickname or chat.</p>
  `)}

  ${section("security", "8 · Security and changes", `
    <p>The website uses HTTPS and match traffic uses encrypted channels (TLS/QUIC)
    where applicable. No system is 100% secure: do not share your table's invite link
    with people you do not want in the match. If this policy changes, the new version
    will be published on this page with an updated effective date, and the history
    remains visible in the project repository.</p>
  `)}`;
}

export function renderPrivacy(
  lang: LocaleCode,
  labels: { title: string; back: string },
): string {
  const en = lang === "en-US";
  return `
  <article class="surface-card tutorial-card" lang="${en ? "en" : "pt-BR"}">
    <div class="tut-head">
      <div>
        <p class="eyebrow">${en ? "Truco Paulista & Mineiro" : "Truco Paulista e Mineiro"}</p>
        <h1>${labels.title}</h1>
      </div>
      <div class="tut-head-actions">
        <div class="tut-lang-toggle" role="group" aria-label="${en ? "Privacy policy language" : "Idioma da política de privacidade"}">
          <button type="button" class="tut-lang-btn${en ? " is-active" : ""}" data-privacy-lang="en-US" aria-pressed="${en}">EN</button>
          <button type="button" class="tut-lang-btn${!en ? " is-active" : ""}" data-privacy-lang="pt-BR" aria-pressed="${!en}">PT</button>
        </div>
        <button type="button" class="ghost-button" data-close-privacy="true">${labels.back}</button>
      </div>
    </div>
    ${en ? privacyEn() : privacyPt()}
    <div class="tut-footer">
      <button type="button" class="primary-button" data-close-privacy="true">${labels.back}</button>
    </div>
  </article>`;
}
