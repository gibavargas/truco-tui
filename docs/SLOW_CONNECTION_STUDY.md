# Estudo Técnico: Adaptação Automática a Conexões Lentas (GPRS/2G)

> Referência: [Issue #371](https://github.com/gibavargas/truco-tui/issues/371)
> Data das medições: **2026-12-26** (branch `main` @ `01953f4` e produção `https://truco.jvguidi.com.br/`)
> Princípio central: **zero botões, toggles ou configurações para o usuário** — a adaptação é inteiramente automática, transparente e reversível.

---

## 1. Diagnóstico e Medições Reais do Bundle Atual

### 1.1 Inventário de assets (medido em 2026-12-26)

Medições obtidas diretamente do build de `browser-edition/dist` (`make browser`, `go1.24.0`, `esbuild 0.25.x`) e da borda pública em `https://truco.jvguidi.com.br/` (Cloudflare + nginx):

| Recurso | Local (raw) | Local (gzip -6) | Local (brotli -6) | Produção (gzip) | Produção (brotli) | Carregado hoje em |
|---|---:|---:|---:|---:|---:|---|
| `/` (`index.html`) | 28.014 B | 7.605 B | 7.204 B | 7.599 B | 7.634 B | Boot inicial |
| `/assets/app.*.js` | 241.374 B | 69.110 B | 64.369 B | 82.703 B | 69.838 B | Boot inicial |
| `/assets/app.*.css` | 122.744 B | 23.380 B | 21.670 B | 31.689 B | 24.729 B | Boot inicial |
| `/assets/wasm_exec.*.js` | 16.992 B | 4.352 B | 4.156 B | 5.076 B | 4.453 B | Boot inicial (era `<script>` síncrono no `<head>`) |
| `/fonts/dm-sans-latin.woff2` | 36.932 B | 36.852 B | 36.936 B | 36.932 B | 36.932 B | Boot inicial (era `<link rel="preload">`) |
| `/fonts/dm-serif-display-latin.woff2` | 24.744 B | 24.733 B | 24.742 B | 24.744 B | 24.744 B | Boot inicial (era `<link rel="preload">`) |
| `/favicon.svg` | 2.556 B | 880 B | 822 B | 880 B | 897 B | Boot inicial |
| **Subtotal boot inicial (sem WASM)** | **473.356 B** | **166.912 B** | **159.899 B** | **189.623 B** | **169.227 B** | Primeira abertura |
| `/assets/truco.*.wasm` | 11.480.339 B | 3.041.871 B | 2.504.184 B | 3.620.609 B | 2.935.574 B | **1º clique em "Jogar sozinho"** ou fallback offline |
| **Total até a 1ª carta no solo (hoje)** | **11.953.695 B** | **3.208.783 B** | **2.664.083 B** | **3.810.232 B** | **3.104.801 B** | **~3,72 MiB gzip / ~3,03 MiB br** |

> **Observações críticas encontradas no código atual:**
> 1. **`truco.wasm` domina 95% do peso total** (~3,45 MiB gzip / ~2,80 MiB brotli em produção). Embora seja *lazy* no boot, `main.ts` forçava `action === "startGame"` a entrar em `enableLocalWasm()`, obrigando qualquer visitante em 2G a baixar 3,5 MB só para jogar contra a CPU — **mesmo com a API Go (`/api/startGame`) já implementando o jogo solo completo no servidor**.
> 2. **Duas fontes `.woff2` (61,7 KB)** tinham `<link rel="preload">` incondicional no `<head>`, competindo pela banda inicial antes mesmo do `app.js` terminar.
> 3. **`wasm_exec.js` (5 KB)** era carregado como `<script>` bloqueante no `<head>`, mesmo quando o WASM não seria usado.
> 4. **Compilação do WASM sem `-trimpath -ldflags="-s -w"`**: além de ~280 KB extras raw (~60 KB gzip), gera hashes diferentes entre diretórios de build.
> 5. **Tráfego de runtime em partida (medido no `truco-api` local em partida 4p):**
>    - `POST /api/createSession`: 39 B raw (63 B gzip)
>    - `POST /api/publicQueueCounts`: 77 B raw (86 B gzip)
>    - `POST /api/snapshot` (4p): **5.405 B raw / 1.799 B gzip** — dos quais **2.164 B (~40%) são o campo `snapshot` duplicando `bundle.match` como string JSON** (que `main.ts` nem lê).
>    - `POST /api/pollEvents` (4p): **7.979 B raw / 1.803 B gzip** disparado a cada **900 ms** no online (mesmo sem nenhuma mudança de estado), consumindo **~2,0 KB/s contínuos** — quase metade de um link GPRS inteiro só em polling ocioso.

### 1.2 Estimativas de carregamento por tipo de conexão

Assumindo vazão útil de aplicação (descontando ~15–20% de overhead TCP/TLS/HTTP) e 2–3 RTTs de handshake inicial:

| Cenário / Perfil de rede | GPRS fraco (30 kbps ≈ 3,75 KB/s, RTT 1.100 ms) | GPRS típico (45 kbps ≈ 5,5 KB/s, RTT 850 ms) | EDGE (150 kbps ≈ 18 KB/s, RTT 500 ms) | 3G fraco (500 kbps ≈ 60 KB/s, RTT 280 ms) |
|---|---:|---:|---:|---:|
| **Baseline hoje — boot + solo (WASM, ~3,10 MB br / 3,81 MB gz)** | **~13,9 – 17,0 min** | **~9,5 – 11,6 min** | **~2,9 – 3,6 min** | **~52 – 64 s** |
| **Baseline hoje — boot só online (~169 KB br / 190 KB gz)** | ~48 – 54 s | ~33 – 37 s | ~11 – 12 s | ~3,5 – 4,0 s |
| **Fase 1 (este PR) — boot + solo servidor (~104 KB br / 122 KB gz, sem fontes/WASM)** | **~30 – 35 s** | **~21 – 25 s** | **~7 – 8 s** | **~2,3 – 2,8 s** |
| **Fase 2 — visita recorrente com Service Worker (0–8 KB)** | **< 4 s** | **< 3 s** | **< 1,5 s** | **< 0,6 s** |
| **Fase 3 — Modo Lite dedicado (~26 KB br / 32 KB gz, sem WASM/SEO/FX)** | **~9 – 11 s** | **~6 – 8 s** | **~2,5 – 3 s** | **< 1,2 s** |

---

## 2. Detecção Confiável de Conexão Lenta (incluindo Safari/iOS)

### 2.1 Por que `navigator.connection` não basta

- **Safari/iOS e Firefox** não implementam `NetworkInformation` (`navigator.connection` é `undefined`).
- Mesmo no Chrome/Android, `effectiveType` pode reportar `4g` atrás de tethering 2G, Wi-Fi congestionado ou roteador rural com backhaul lento.

### 2.2 Estratégia híbrida (3 fontes + histerese)

O detector (`browser-edition/web/connection.ts`) combina três sinais complementares e funciona de forma uniforme em Safari/iOS, Firefox e Chromium:

1. **Prior passivo imediato (quando existir `navigator.connection`):**
   - `saveData === true` → inicia no mínimo em `slow`.
   - `effectiveType === "slow-2g" | "2g"` → inicia imediatamente em `very-slow` (inclusive no script inline do `index.html`, antes do primeiro paint, impedindo o download de `.woff2`).
   - `effectiveType === "3g"` → inicia em `slow`.
2. **Medição passiva gratuita do próprio download (`PerformanceResourceTiming` — funciona no Safari/iOS):**
   - Ao executar `main.ts`, inspeciona as entradas `resource` de `app.*.js` e `app.*.css`.
   - Calcula taxa real `bytes / duração` (`encodedBodySize || transferSize` sobre `responseEnd - responseStart`) quando `duration > 0` e não veio de cache (`transferSize > 0`).
   - Zero bytes extras gastos em probe sintético no boot.
3. **Medição ativa e contínua de RTT:**
   - **Passiva em toda chamada `/api/*`**: `sendRequest()` mede `performance.now()` de cada requisição real até o corpo completo chegar (capturando também o tempo de transferência em links lentos) e atualiza uma média móvel exponencial (EWMA, $\alpha = 0,35$).
   - **Probe leve `GET /api/ping`**: retorna `200 OK` com `{"ok":true}` (11 bytes, `Cache-Control: no-store`, sem gzip para não distorcer latência), com timeout próprio de 10 s. Executado quando não há amostra recente (boot a partir de cache, retorno de aba oculta, evento `online` ou a cada 45 s ocioso na tela inicial em `very-slow` para detectar melhora silenciosa inclusive no Safari/iOS).

### 2.3 Classificação em três faixas e histerese

| Faixa (`ConnectionTier`) | Critério de entrada | Comportamento automático |
|---|---|---|
| `fast` | RTT EWMA < 350 ms **e** vazão ≥ 50 KB/s (sem `2g`/`3g`/`saveData`) | Fluxo completo atual (fontes, FX, solo via WASM quando disponível, polling 900 ms) |
| `slow` | RTT 350–899 ms **ou** vazão 12–49 KB/s **ou** `3g` / `saveData` | Sistema de fontes nativas, solo roteado no servidor (pula 3,5 MB WASM), polling 2,2–4,5 s, timeout boot 30 s |
| `very-slow` | RTT ≥ 900 ms **ou** vazão < 12 KB/s **ou** `slow-2g` / `2g` | Tudo de `slow` + desativa animações/confete/shake/blur, pausa contagem da fila no menu, polling 4,0–7,5 s, timeout boot 45 s |

**Reavaliação contínua sem interromper a partida:**
- **Rebaixamento rápido:** 1 amostra em faixa `very-slow` (ou 2 amostras em `slow`) rebaixa imediatamente para proteger a experiência.
- **Promoção conservadora:** exige **3 amostras consecutivas** numa faixa superior para subir (`very-slow → slow → fast`), evitando oscilação (*flapping*) em redes móveis instáveis.
- Transições de faixa **nunca recarregam a página nem encerram a partida**: apenas ajustam `document.documentElement.dataset.netTier`, os intervalos do loop de polling, a decisão de WASM em **próximas** partidas solo e um indicador discreto somente-leitura (`Modo 2G`) nas superfícies de UI (substituído por um aviso breve de 5 s quando a conexão melhora de volta ao modo padrão, sem nenhum botão ou escolha).

---

## 3. Cache Agressivo (Service Worker — Fase 2)

### 3.1 Objetivo
Quem já abriu o Truco uma vez (em Wi-Fi/4G ou até numa visita anterior em 2G) não deve baixar novamente JS, CSS, fontes ou WASM ao voltar numa rede ruim.

### 3.2 Política de cache proposta (`sw.js`)

| Rota | Estratégia | Justificativa |
|---|---|---|
| `/api/*` | **Network-only** (nunca interceptar/cachear) | Estado dinâmico de sessão/mesa; evita bugs de estado obsoleto |
| `/assets/app.<hash>.js`, `/assets/app.<hash>.css`, `/assets/wasm_exec.<hash>.js` | **Cache-first** (precacheados na instalação) | Arquivos imutáveis por hash de conteúdo |
| `/assets/truco.<hash>.wasm`, `/fonts/*.woff2` | **Cache-first sob demanda** (NÃO precachear na instalação!) | Evita que a instalação do SW baixe 3,5 MB em segundo plano no 2G; só grava no cache se o usuário realmente precisou |
| `/` (`index.html`) | **Network-first com fallback para cache** (timeout curto em `very-slow`, ex. 3 s) | Garante deploys novos online, mas abre instantaneamente offline ou com link travado |
| `/sw.js` | HTTP `Cache-Control: no-cache` no servidor e nginx | Browser sempre confere nova versão ao navegar |

### 3.3 Atualização segura sem quebrar partidas em curso

1. Novo SW instala em background no cache versionado `truco-shell-<buildId>`.
2. **Não chamar `clients.claim()` com reload forçado** enquanto houver partida ativa; ativação natural na próxima navegação (ou ao voltar ao menu inicial).
3. Na limpeza do evento `activate`, **manter por 1 geração** (ou até não haver abas antigas) os assets com hash anterior caso uma aba aberta ainda precise de algum recurso lazy.
4. Impacto no deploy: `build-static.mjs` gera `dist/sw.js` com o manifesto dos hashes do build; `scripts/validate-browser-dist.sh` inclui `./sw.js`; `docs/PRIVACY.md` documenta o cache técnico de assets (sem dados pessoais nem cookies).

---

## 4. Modo Lite Sem WASM (Fase 3 — Orçamento `< 100 KB`)

### 4.1 Orçamento de bytes (alvo: `< 100 KB` comprimidos → `< 20 s` no GPRS; meta ambiciosa: `~26–32 KB`)

Na **Fase 1** (este PR), já eliminamos o WASM do solo em conexões lentas e bloqueamos o download de fontes, levando o carregamento inicial do cliente atual para **~104 KB brotli (~122 KB gzip)** — praticamente no limiar de 100 KB sem duplicar a UI.

Para ir além e garantir **< 35 KB comprimidos (~6–8 s em GPRS)** na primeira visita fria, a **Fase 3** propõe um ponto de entrada leve dedicado (`/lite` ou bootstrap condicional em `index.html` com carregamento dinâmico de `lite.<hash>.js` em vez de `app.<hash>.js`):

| Componente do Modo Lite | Raw estimado | Gzip estimado | Brotli estimado |
|---|---:|---:|---:|
| Shell HTML (sem blocos SEO pesados, sem JSON-LD, sem `<link rel="preload">`) | ~7 KB | ~2,6 KB | ~2,3 KB |
| CSS utilitário enxuto (layout mesa, cartas tipográficas, alto contraste, foco acessível — sem gradientes/blur/keyframe FX) | ~14 KB | ~3,8 KB | ~3,3 KB |
| Cliente JS puro (estado, ações jogar/truco/aceitar/correr, fila, convite, chat enxuto, detector de rede, i18n PT/EN mínimo) | ~52 KB | ~17,5 KB | ~15,5 KB |
| Ícone inline SVG (data URI ou `/favicon.svg`) | ~1 KB | ~0,5 KB | ~0,5 KB |
| **Total Modo Lite** | **~74 KB** | **~24,4 KB** | **~21,6 KB** |

Margem de segurança de > 3x abaixo do teto de 100 KB (~5 s em GPRS de 40 kbps).

### 4.2 O que fica dentro vs. o que fica de fora no Modo Lite

- **Fica dentro (100% jogável):** Truco Paulista e Mineiro, solo contra CPU (no servidor), mesa por convite (WhatsApp) e fila pública 1x1/2x2, acessibilidade (teclado/ARIA/contraste), PT-BR e EN-US, chat da mesa.
- **Fica de fora:** `truco.wasm` + `wasm_exec.js` (3,5 MB), fontes web DM Sans / DM Serif Display (126 KB), WebAudio synthesizer (`sound.ts`), confete / screen shake / hold animado de vaza, tutorial ilustrado completo (carregado sob demanda apenas se o usuário abrir), bloco editorial SEO longo (mantido na rota canônica `/`).

### 4.3 Entrada e saída automáticas sem perder a partida

- **Entrada automática:**
  - *Sinal de borda/navegador:* cabeçalho HTTP `Save-Data: on` ou `ECT: slow-2g|2g` (quando enviado via Client Hints) já pode servir o bootstrap lite na primeira resposta, OU
  - *Bootstrap híbrido (funciona no Safari/iOS):* um `index.html` mínimo (~6 KB) dispara uma medição rápida (`GET /api/ping` + `navigator.connection`) ou mede o tempo do próprio documento (`NavigationTiming`); se `very-slow`, carrega `/assets/lite.<hash>.js` (~20 KB) em vez de `/assets/app.<hash>.js` (~70 KB).
- **Saída automática (upgrade):**
  - Se o monitor detectar melhora sustentada para `fast` (3+ amostras boas), **não interrompe a partida atual**.
  - Como o `sessionId` (e o token de retomada da Fase 2) vive no servidor Go, ao retornar ao menu inicial (ou entre partidas), o cliente pode carregar o bundle completo em segundo plano e promover a interface mantendo a mesma sessão.

---

## 5. Protocolo Enxuto, Heartbeat Tolerante e Reconexão

### 5.1 Otimizações já entregues na Fase 1 (este PR)

1. **Short-circuit de estado inalterado (`X-Last-State-Rev` → `unchanged: true`):**
   - Cada resposta de estado do `httpapi` inclui um hash determinístico `rev` (16 hex chars, SHA-256 do estado normalizado).
   - Em `pollEvents` e `snapshot`, o cliente envia `X-Last-State-Rev: <rev>`. Se o estado não mudou e não há eventos pendentes, o servidor devolve `{"ok":true,"unchanged":true,"rev":"..."}` (**~45 B** vs. **7.979 B raw / 1.803 B gzip** — redução de **97,5% gzip** por poll inativo).
   - Compatibilidade total: clientes antigos ou agentes externos que não enviam o header continuam recebendo a resposta completa.
2. **Resposta enxuta (`X-Slim-Response: 1`):**
   - Omite o campo legado `snapshot` (string JSON duplicada de `bundle.match`, ~2.164 B raw por resposta) já que `main.ts` consome exclusivamente `bundle.match`.
3. **Polling e timeouts adaptativos:**
   - Intervalos escalam automaticamente por faixa (`fast` / `slow` / `very-slow`): em `very-slow`, polling online sobe de 900 ms → 4.000 ms (7.500 ms ocioso), CPU solo de 420 ms → 1.500 ms, fila pública de 1.000 ms → 5.000 ms (bem abaixo do TTL de 30 s da fila documentado em `PRIVACY.md`), e contagem de fila na tela inicial é pausada no fundo.
   - Timeouts do servidor HTTP ampliados (`ReadTimeout: 20s`, `WriteTimeout: 30s`, `IdleTimeout: 60s`) e timeout de estágio de boot no cliente escalado (`15s / 30s / 45s`).
4. **Recuperação automática após quedas transitórias (NAT de operadora) e fallback no solo:**
   - Cada requisição `/api/*` tem timeout por faixa (`15s / 25s / 35s`) para impedir que sockets meio-abertos (*blackhole* de NAT 2G) travem a mesa ou botões.
   - Erros de rede no loop de polling usam *backoff* exponencial limitado (em vez de interromper o polling até reload manual), com teto estrito de **6 s** na fila pública (garantindo 4–5 tentativas dentro do TTL de 30 s da fila) e ressincronização imediata no evento `window.online`.
   - Se o solo roteado no servidor em `slow`/`very-slow` falhar por rede/timeout/5xx/`session_limit_reached`, o cliente cai automaticamente no motor WASM local sem exigir ação do usuário.

### 5.2 Evolução planejada (Fases 2 e 3)

- **Protocolo delta / compacto (Fase 2–3):**
  - Substituir envio de `SnapshotBundle` inteiro a cada jogada por eventos incrementais compactos (ex.: `{"t":"play","p":1,"c":"7H","fd":false,"turn":2,"rev":"..."}`, ~55 B raw) ou encoding binário/CBOR opcional negociado por `Accept: application/vnd.truco.delta+json`, reduzindo o tráfego de uma mão inteira (12 cartas + 1 truco) de ~25 KB para **< 1 KB**.
  - **Long-polling (`waitMs=15000`) ou SSE (`/api/stream`)** em vez de polling periódico: elimina 100% dos polls vazios, entrega a jogada do adversário em 1 RTT real e usa apenas 1 keep-alive a cada 20–25 s (compatível com NAT de operadoras 2G/3G e timeout de 100 s do Cloudflare Tunnel).
- **Token de retomada de sessão (Fase 2):**
  - Hoje o `sessionId` vive só em `sessionStorage` (perdido se o navegador móvel matar a aba em background ou em troca de rota) e em memória no `httpapi`.
  - Proposta: emitir um `resumeToken` opaco assinado por HMAC no servidor (TTL 30 min) vinculado ao `(sessionId, seat, tableId)`, salvo temporariamente em `localStorage` durante a partida ativa e apagado ao encerrar a mesa. Ao reconectar após queda de NAT, troca de IP celular ou recarregamento da aba, `POST /api/resumeSession` reanexa o jogador ao assento sem pedir clique nem perder a mão. (Exige atualização correspondente em `docs/PRIVACY.md`.)

---

## 6. Degradação Graciosa de Assets

| Asset | Comportamento em `fast` | Comportamento em `slow` | Comportamento em `very-slow` |
|---|---|---|---|
| Fontes `.woff2` (DM Sans / DM Serif) | Carregamento assíncrono (`font-display: swap`, sem `<link rel="preload">` bloqueante — trade-off: breve FOUT na 1ª visita em rede rápida, já coberto pelo `swap`) | Stack tipográfico do sistema (browser não baixa `.woff2`) | Stack tipográfico do sistema |
| `truco.wasm` (3,5 MB) | Carregado sob demanda no 1º solo (ou offline) | **Ignorado** no solo online-reachable (usa API Go; fallback automático p/ WASM se API falhar) | **Ignorado** no solo online-reachable (usa API Go; fallback automático p/ WASM se API falhar) |
| `wasm_exec.js` (5 KB) | `defer` (não bloqueia parse do HTML) | `defer` (não executado para solo) | `defer` (não executado para solo) |
| Animações, confete, shake, blur | Ativos (respeitando `prefers-reduced-motion`) | Ativos | **Desativados automaticamente** (`data-net-tier="very-slow"`) |
| Sons da mesa (`sound.ts`) | Síntese WebAudio (0 B de rede) | Síntese WebAudio (0 B de rede) | Síntese WebAudio (0 B de rede) |

---

## 7. Plano por Etapas e Estimativa de Esforço

| Etapa | Escopo | Ganho principal | Esforço estimado | Risco / Rollback |
|---|---|---|---|---|
| **Fase 1 (entregue neste PR)** | Detector multi-sinal (Safari/iOS ok) + `GET /api/ping` + solo automático no servidor em rede lenta + `X-Last-State-Rev` (`unchanged`) + `X-Slim-Response` + polling/timeouts adaptativos + backoff/reconexão + remoção de preload de fontes + degradação visual em `very-slow` + `-trimpath -ldflags="-s -w"` no WASM | **-96,5%** de bytes até jogar solo no GPRS (3,8 MB → ~104–122 KB) e **-99%** de tráfego em polling ocioso | **1–2 dias** (feito) | Baixo: 100% retrocompatível na API; revert de 1 commit |
| **Fase 2 — Cache & Retomada** | Service Worker (`sw.js`, cache-first p/ hashes, network-first p/ `/`, lazy p/ WASM) + `resumeToken` para sobreviver a queda de NAT/reload de aba + atualização de `PRIVACY.md` e `validate-browser-dist.sh` | **0 KB** de assets em visitas recorrentes; fim das quedas de partida por NAT 2G | **2–3 dias** | Médio (ciclo de vida do SW exige teste E2E em Safari/Chrome + kill-switch de desregistro) |
| **Fase 3 — Modo Lite & Protocolo Delta/Long-Poll** | Bundle Lite dedicado (`< 30 KB` comprimidos, zero WASM/FX/SEO) com bootstrap automático + long-poll/SSE + eventos delta compactos | Primeira carga fria em GPRS cai de ~25 s para **~6–8 s**; partida inteira usa **< 5 KB** | **4–6 dias** | Médio: manter paridade de regras/i18n entre cliente completo e lite (compartilhar módulos puros `variant.ts`, `matchmaking.ts`, `invite.ts`, `connection.ts`) |

### Ordem recomendada de adoção
1. **Fase 1 agora (este PR):** maior redução de dor por menor complexidade e risco quase nulo — resolve imediatamente o bloqueio de 3,5 MB no solo e o consumo de banda em polling ocioso.
2. **Fase 2 em seguida:** elimina downloads repetidos com Service Worker e protege contra quedas de NAT no 2G.
3. **Fase 3 se validado por uso real:** traz o primeiro carregamento frio de ~104 KB para ~25 KB com cliente Lite dedicado e transporte delta/long-poll.
