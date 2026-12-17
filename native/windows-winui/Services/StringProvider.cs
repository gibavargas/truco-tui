using System;
using System.Collections.Generic;

namespace TrucoWinUI.Services;

public interface IStringProvider
{
    string Get(string key);
    void SetLocale(string locale);
    string CurrentLocale { get; }
    string Format(string key, params object[] args);
}

public class StringProvider : IStringProvider
{
    private string _currentLocale = "pt-BR";
    private readonly Dictionary<string, Dictionary<string, string>> _resources = new()
    {
        ["pt-BR"] = new Dictionary<string, string>
        {
            ["status.waiting"] = "Runtime aguardando inicializacao",
            ["status.playing"] = "Rodando partida offline ({0}p)",
            ["turn.yours"] = "SUA VEZ",
            ["turn.waiting"] = "AGUARDANDO...",
            ["turn.format"] = "Vez: {0}",
            ["turn.cpu"] = "⟳ {0} (CPU)",
            ["round.format"] = "Rodada {0}/3",
            ["truco.label"] = "TRUCO!",
            ["seis.label"] = "SEIS!",
            ["nove.label"] = "NOVE!",
            ["doze.label"] = "DOZE!",
            ["result.victory"] = "VITÓRIA! 🎉",
            ["result.defeat"] = "DERROTA 😢",
            ["player.you"] = "Voce",
            ["player.human"] = "Humano, Time 1",
            ["player.cpu"] = "CPU, Time {0}",
            ["player.cpu.opponent"] = "CPU-adv1",
            ["player.cpu.right"] = "CPU-adv1",
            ["player.cpu.partner"] = "CPU-amiga",
            ["player.cpu.left"] = "CPU-adv2",
            ["stake.1"] = "1",
            ["stake.3"] = "T",
            ["stake.6"] = "6",
            ["stake.9"] = "9",
            ["stake.12"] = "12",
            ["game.idle"] = "idle",
            ["team.us"] = "0",
            ["team.them"] = "1",
            ["team.us.title"] = "NÓS",
            ["team.them.title"] = "ELES",
            ["mao11.banner"] = "⚡ MÃO DE 11! (vale 3 tentos)",
            ["mao11.sub"] = "Jogue valendo 3 pontos ou corra (+1 adversário).",
            ["mao11.waiting"] = "⏳ MÃO DE 11 DO ADVERSÁRIO — Aguardando...",
            ["mao_ferro.banner"] = "🔥 MÃO DE FERRO (11 × 11) — CARTAS NO ESCURO",
            ["mao_ferro.sub"] = "Pedir truco com 11 pontos = derrota automática!",
            ["truco.warning_11"] = "⚠ Atenção: pedir truco com 11 pontos implica derrota automática!",
            ["hand.summary.format"] = "Mão local: {0} cartas  |  Rodada {1}/3",
            ["hand.waiting"] = "Aguardando jogada",
            ["hand.respond"] = "Seu time responde ao pedido",
            ["mao11.play"] = "[A] Jogar Mão de 11 (3)",
            ["mao11.fold"] = "[R] Correr (+1)"
        },
        ["en-US"] = new Dictionary<string, string>
        {
            ["status.waiting"] = "Runtime waiting for initialization",
            ["status.playing"] = "Running offline game ({0}p)",
            ["turn.yours"] = "YOUR TURN",
            ["turn.waiting"] = "WAITING...",
            ["turn.format"] = "Turn: {0}",
            ["turn.cpu"] = "⟳ {0} (CPU)",
            ["round.format"] = "Round {0}/3",
            ["truco.label"] = "TRUCO!",
            ["seis.label"] = "SEIS!",
            ["nove.label"] = "NOVE!",
            ["doze.label"] = "DOZE!",
            ["result.victory"] = "VICTORY! 🎉",
            ["result.defeat"] = "DEFEAT 😢",
            ["player.you"] = "You",
            ["player.human"] = "Human, Team 1",
            ["player.cpu"] = "CPU, Team {0}",
            ["player.cpu.opponent"] = "CPU-adv1",
            ["player.cpu.right"] = "CPU-adv1",
            ["player.cpu.partner"] = "CPU-amiga",
            ["player.cpu.left"] = "CPU-adv2",
            ["stake.1"] = "1",
            ["stake.3"] = "T",
            ["stake.6"] = "6",
            ["stake.9"] = "9",
            ["stake.12"] = "12",
            ["game.idle"] = "idle",
            ["team.us"] = "0",
            ["team.them"] = "1",
            ["team.us.title"] = "US",
            ["team.them.title"] = "THEM",
            ["mao11.banner"] = "⚡ HAND OF 11! (worth 3 pts)",
            ["mao11.sub"] = "Play for 3 points or fold (+1 opponent).",
            ["mao11.waiting"] = "⏳ OPPONENT'S HAND OF 11 — Waiting...",
            ["mao_ferro.banner"] = "🔥 IRON HAND (11 × 11) — BLIND CARDS",
            ["mao_ferro.sub"] = "Calling Truco at 11 points = automatic defeat!",
            ["truco.warning_11"] = "⚠ Warning: calling Truco at 11 points causes automatic defeat!",
            ["hand.summary.format"] = "Local hand: {0} cards  |  Trick {1}/3",
            ["hand.waiting"] = "Waiting for play",
            ["hand.respond"] = "Your team responds to call",
            ["mao11.play"] = "[A] Play Hand of 11 (3)",
            ["mao11.fold"] = "[R] Fold (+1)"
        }
    };

    public string CurrentLocale => _currentLocale;

    public string Get(string key)
    {
        if (_resources.TryGetValue(_currentLocale, out var localeResources))
        {
            if (localeResources.TryGetValue(key, out var value))
            {
                return value;
            }
        }
        if (_resources["pt-BR"].TryGetValue(key, out var fallback))
        {
            return fallback;
        }
        return key;
    }

    public void SetLocale(string locale)
    {
        if (_resources.ContainsKey(locale))
        {
            _currentLocale = locale;
        }
    }

    public string Format(string key, params object[] args)
    {
        return string.Format(Get(key), args);
    }
}
