# Política de Privacidade / Privacy Policy

> Versão publicada no site: [truco.jvguidi.com.br/#privacidade](https://truco.jvguidi.com.br/#privacidade)
> (EN: [#privacy](https://truco.jvguidi.com.br/#privacy)). Este documento é a cópia
> canônica no repositório; o texto do site espelha este conteúdo.
> Vigência / Effective: **18 de dezembro de 2026 / December 18, 2026**.

## Português

O Truco Paulista e Mineiro (truco.jvguidi.com.br e os clientes do projeto
truco-tui) é um jogo gratuito, **sem cadastro, sem anúncios e sem
rastreamento**.

### 1. Quem opera o serviço

Projeto pessoal de código aberto mantido por **João (gibavargas no GitHub)**.
Não há empresa, cobrança nem venda de dados. Contato:
[github.com/gibavargas/truco-tui/issues](https://github.com/gibavargas/truco-tui/issues).
Código-fonte (AGPL-3.0-only):
[github.com/gibavargas/truco-tui](https://github.com/gibavargas/truco-tui).

### 2. Dados usados para jogar

- **Apelido de jogador** que você digita para sentar à mesa, mostrado aos
  outros jogadores da mesma mesa. Não precisa ser seu nome real.
- **Estado da partida**: cartas, placar, pedidos de truco e o chat da mesa,
  enquanto a partida existe. O chat é entregue aos participantes; não é
  gravado em banco de dados.
- **Sessão temporária**: ao abrir o site, o servidor cria uma sessão com
  código aleatório, guardada na memória do servidor. Sessões paradas por mais
  de **2 horas** são apagadas automaticamente, junto com a pasta temporária
  da sessão.
- **Fila pública**: apelido, variante e tamanho de mesa ficam na memória do
  servidor enquanto você espera; se a aba parar de responder por
  **30 segundos**, você sai da fila.
- **Endereço IP**: usado apenas para limitar abuso (rate limit) na fila
  pública e na entrada de salas, em contadores temporários na memória. Sem histórico de
  IPs nem perfil de jogador.

Não pedimos e-mail, telefone, documento, localização nem dados de pagamento —
não há contas nem compras no jogo.

### 3. O que fica no seu navegador

O site **não usa cookies** nem analytics. Guarda apenas preferências no
localStorage (idioma, variante preferida, estilo da CPU, som ligado/desligado e apelido), um token opaco temporário de retomada de sessão
durante partidas ativas (TTL de 30 min, apagado ao sair) e o código da sessão
atual no sessionStorage, que some quando a aba fecha. O site também pode usar um
Service Worker exclusivamente para cache técnico offline de arquivos estáticos
do jogo (HTML/CSS/JS/WASM/fontes), sem dados pessoais. Limpar os dados do site
no navegador apaga tudo isso.

### 4. Como a partida online se conecta

- **Site, salas por código e fila pública**: mesas em memória no servidor do
  jogo (códigos de 6 caracteres), tráfego pela infraestrutura da **Cloudflare**,
  que processa dados técnicos de conexão (IP, cabeçalhos HTTP) conforme a
  política dela.
- **Modo LAN local (P2P opcional)**: nos clientes de terminal/desktop, conexão
  direta na mesma rede local via TCP/TLS; o aparelho de quem hospeda processa a
  partida.
- **Embaralhamento**: o jogo pode consultar serviços públicos de números
  aleatórios (random.org, NIST, Inmetro, drand). Nenhum dado seu é enviado.

### 5. Retenção e compartilhamento

Não há banco de dados de jogadores. Dados de partida existem enquanto a
sessão/mesa existe e são apagados ao fechar ou expirar. O servidor mantém
apenas registros técnicos mínimos de operação e contadores agregados anônimos
em memória (total de partidas iniciadas e concluídas por modo/variante e
categoria genérica de origem, como busca ou acesso direto — sem IP, sem
identificadores individuais e sem conteúdo de chat). O
servidor web que entrega o site mantém logs técnicos de acesso (data e
hora, endereço pedido, status, referer e navegador). Num servidor, eles
são rotacionados a cada dia e guardados por até 15 dias; no outro, ficam
só em memória e são apagados quando a máquina reinicia (ou truncados
manualmente). Pelo túnel da Cloudflare eles não registram o seu IP. Não
vendemos nem compartilhamos dados com anunciantes; o compartilhamento se
limita à infraestrutura necessária (Cloudflare/hospedagem e serviços de
aleatoriedade citados).

### 6. Seus direitos (LGPD)

Tratamos o mínimo necessário para executar o jogo (execução do serviço e
legítimo interesse em segurança/antiabuso). Para apagar seus dados, feche a
aba/mesa (a sessão expira sozinha) e limpe os dados do site no navegador.
Dúvidas, acesso ou exclusão: abra uma issue no repositório, sem publicar dados
pessoais nela.

### 7. Menores de idade

Carteado de blefe sem apostas nem dinheiro real. Menores devem jogar com
conhecimento dos responsáveis. Ninguém deve colocar dados pessoais no apelido
ou no chat.

### 8. Segurança e mudanças

Site em HTTPS; tráfego de partida em canais cifrados (TLS/QUIC) quando
aplicável. Não compartilhe o link de convite com quem você não quer na
partida. Mudanças nesta política serão publicadas nesta página e no site, com
data de vigência atualizada; o histórico fica no repositório.

---

## English

Truco Paulista & Mineiro (truco.jvguidi.com.br and the truco-tui clients) is a
free game with **no sign-up, no ads and no tracking**.

### 1. Who operates the service

A personal open-source project maintained by **João (gibavargas on GitHub)**.
No company, no charges, no sale of data. Contact:
[github.com/gibavargas/truco-tui/issues](https://github.com/gibavargas/truco-tui/issues).
Source code (AGPL-3.0-only):
[github.com/gibavargas/truco-tui](https://github.com/gibavargas/truco-tui).

### 2. Data used to play

- **Player nickname** you type to sit at a table, shown to the other players
  at the same table. It does not need to be your real name.
- **Match state**: cards, score, truco calls and table chat, while the match
  exists. Chat is delivered to participants; it is not stored in a database.
- **Temporary session**: opening the site creates a session with a random
  code, kept in server memory. Sessions idle for more than **2 hours** are
  deleted automatically, along with the session's temporary folder.
- **Public queue**: nickname, variant and table size stay in server memory
  while you wait; if your tab stops responding for **30 seconds**, you leave
  the queue.
- **IP address**: used only for abuse rate limiting in the public queue and
  room joins, in temporary in-memory counters. No IP history, no player
  profile.

We never ask for email, phone, documents, location or payment data — there
are no accounts and no purchases.

### 3. What stays in your browser

The site uses **no cookies** and no analytics. It only stores preferences in
localStorage (language, preferred variant, CPU style, sound on/off and nickname), a temporary opaque resume token during active matches (30-min
TTL, cleared on leave) and the current session code in sessionStorage, which
disappears when the tab closes. The site may also register a Service Worker
strictly for technical offline caching of static game assets
(HTML/CSS/JS/WASM/fonts), with no personal data. Clearing the site's data in
your browser erases all of it.

### 4. How online matches connect

- **Website, room-code tables and public queue**: tables run in server memory
  (6-character room codes), traffic goes through **Cloudflare** infrastructure,
  which processes technical connection data (IP, HTTP headers) under its own
  policy.
- **Optional local LAN mode (P2P)**: in terminal/desktop clients, direct
  local-network connection over TCP/TLS; the host's device runs the match.
- **Shuffling**: the game may query public randomness services (random.org,
  NIST, Inmetro, drand). None of your data is sent.

### 5. Retention and sharing

There is no player database. Match data exists while the session/table exists
and is deleted when it closes or expires. The server keeps only minimal
technical operation logs and anonymous in-memory aggregate counters (totals of
matches started and completed by mode/variant and coarse referrer category such
as search or direct — no IP, no individual identifiers and no chat content). The web server that
delivers the site keeps technical access logs (date and time, requested
address, status, referer and browser). On one server they are rotated
daily and kept for up to 15 days; on the other they live only in memory
and are erased when the machine restarts (or truncated manually). Through
the Cloudflare tunnel they do not record your IP. We do
not sell or share data
with advertisers; sharing is limited to the infrastructure needed to run the
game (Cloudflare/hosting and the randomness services mentioned).

### 6. Your rights

We process only the minimum needed to run the game (service execution and
legitimate interest in security/anti-abuse, under Brazil's LGPD). To delete
your data, close the tab/table (the session expires on its own) and clear the
site's data in your browser. Questions, access or deletion: open an issue in
the repository, without posting personal data in it.

### 7. Minors

A bluffing card game with no betting and no real money. Minors should play
with their guardians' knowledge. Nobody should put personal data in their
nickname or chat.

### 8. Security and changes

HTTPS website; match traffic over encrypted channels (TLS/QUIC) where
applicable. Do not share your table's invite link with people you do not want
in the match. Changes to this policy will be published here and on the site
with an updated effective date; history remains in the repository.
