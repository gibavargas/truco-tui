using CommunityToolkit.Mvvm.ComponentModel;
using CommunityToolkit.Mvvm.Input;
using Microsoft.UI.Dispatching;
using Microsoft.UI.Xaml;
using System;
using System.Collections.Generic;
using System.Collections.ObjectModel;
using System.Globalization;
using System.Linq;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;
using Windows.ApplicationModel.DataTransfer;
using TrucoWinUI.Models;
using TrucoWinUI.Services;

namespace TrucoWinUI.ViewModels;

public partial class AppShellViewModel : ObservableObject, IDisposable
{
    private readonly TrucoCoreService _core;
    private readonly DispatcherQueue _dispatcherQueue;
    private readonly CancellationTokenSource _cts = new();

    private SnapshotBundle _bundle = new();
    private string _menuPane = "home";

    public ObservableCollection<LobbySeatViewModel> LobbySeats { get; } = [];
    public ObservableCollection<LobbySeatViewModel> CandidateSeats { get; } = [];
    public ObservableCollection<LobbySeatViewModel> ReplacementSeats { get; } = [];
    public ObservableCollection<ActivityEntry> ChatFeed { get; } = [];
    public ObservableCollection<string> MatchLog { get; } = [];
    public ObservableCollection<string> DiagnosticsLog { get; } = [];
    public ObservableCollection<MatchScorePipViewModel> UsScorePips { get; } = new(BuildScorePips(0, isFriendly: true));
    public ObservableCollection<MatchScorePipViewModel> ThemScorePips { get; } = new(BuildScorePips(0, isFriendly: false));

    [ObservableProperty]
    private string statusText = "Runtime inicializando";

    [ObservableProperty]
    private string infoBannerText = string.Empty;

    [ObservableProperty]
    private string errorBannerText = string.Empty;

    [ObservableProperty]
    private string currentModeText = "idle";

    [ObservableProperty]
    private string versionText = string.Empty;

    [ObservableProperty]
    private string localeCode = "pt-BR";

    [ObservableProperty]
    private string localeDisplayText = "Idioma: Português (BR)";

    [ObservableProperty]
    private string inviteKey = string.Empty;

    [ObservableProperty]
    private string replacementInviteKey = string.Empty;

    [ObservableProperty]
    private string connectionDetails = string.Empty;

    [ObservableProperty]
    private string handSummary = string.Empty;

    [ObservableProperty]
    private string pendingRaiseText = string.Empty;

    [ObservableProperty]
    private string offlinePlayerName = Environment.UserName;

    [ObservableProperty]
    private int offlineNumPlayers = 2;

    [ObservableProperty]
    private string hostName = Environment.UserName;

    [ObservableProperty]
    private int hostNumPlayers = 2;

    [ObservableProperty]
    private string bindAddress = string.Empty;

    [ObservableProperty]
    private string relayUrl = string.Empty;

    [ObservableProperty]
    private string transportMode = "auto";

    [ObservableProperty]
    private string joinKey = string.Empty;

    [ObservableProperty]
    private string joinPlayerName = Environment.UserName;

    [ObservableProperty]
    private string desiredRole = "auto";

    [ObservableProperty]
    private string chatInput = string.Empty;

    [ObservableProperty]
    private LobbySeatViewModel? selectedCandidateSeat;

    [ObservableProperty]
    private LobbySeatViewModel? selectedReplacementSeat;

    [ObservableProperty]
    private TableSeatViewModel bottomSeat = new();

    [ObservableProperty]
    private TableSeatViewModel topSeat = new();

    [ObservableProperty]
    private TableSeatViewModel leftSeat = new();

    [ObservableProperty]
    private TableSeatViewModel rightSeat = new();

    [ObservableProperty]
    private Visibility homeVisibility = Visibility.Visible;

    [ObservableProperty]
    private Visibility offlineVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility hostVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility joinVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility lobbyVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility gameVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility inviteVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility replacementInviteVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility leftSeatVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility rightSeatVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private Visibility topSeatVisibility = Visibility.Collapsed;

    [ObservableProperty]
    private string localSeatTitle = "Você";

    [ObservableProperty]
    private bool canStartHostedMatch;

    [ObservableProperty]
    private bool canStartNewHand;

    [ObservableProperty]
    private bool canRequestTruco;

    [ObservableProperty]
    private bool canAnswerRaise;

    [ObservableProperty]
    private bool canAcceptTruco;

    [ObservableProperty]
    private bool canRefuseTruco;

    [ObservableProperty]
    private bool canPlayCards;

    [ObservableProperty]
    private bool canPlayFaceDown;

    [ObservableProperty]
    private string requestTrucoLabel = "[T] TRUCO!";

    [ObservableProperty]
    private string acceptTrucoLabel = "[A] Aceitar";

    [ObservableProperty]
    private string refuseTrucoLabel = "[R] Correr";

    [ObservableProperty]
    private bool canSendChat;

    [ObservableProperty]
    private bool hasActiveSession;

    [ObservableProperty]
    private bool canResetSession;

    [ObservableProperty]
    private bool canForceTick;

    [ObservableProperty]
    private bool isLobbyScreen;

    [ObservableProperty]
    private bool isGameScreen;

    [ObservableProperty]
    private bool isMenuScreen = true;

    [ObservableProperty]
    private bool isDiagnosticsOpen;

    public string DiagnosticsToggleLabel => IsDiagnosticsOpen ? "Ocultar detalhes" : "Detalhes";

    public string DiagnosticsSummaryText =>
        $"Backlog: {_bundle.Diagnostics.EventBacklog}  |  Sequência: {_bundle.Connection.LastEventSequence}";

    public string ReplaySeedText =>
        _bundle.Diagnostics.ReplaySeedLo == 0 && _bundle.Diagnostics.ReplaySeedHi == 0
            ? "Seed: automático"
            : $"Seed: {_bundle.Diagnostics.ReplaySeedLo}/{_bundle.Diagnostics.ReplaySeedHi}";

    public string InviteShareHintText => string.IsNullOrWhiteSpace(InviteKey)
        ? string.Empty
        : "Compartilhe este codigo com quem vai ocupar um assento livre.";

    public string ReplacementInviteHintText => string.IsNullOrWhiteSpace(ReplacementInviteKey)
        ? string.Empty
        : "Use este codigo para substituir uma CPU provisoria ou reconectar um jogador.";

    public string LobbySummaryText => BuildLobbySummary();

    public string LobbyActionHintText => BuildLobbyActionHint();

    public string StartHostedMatchHintText => CanStartHostedMatch
        ? "Todos os assentos ocupados estao conectados."
        : "O host inicia quando todos os assentos ocupados estiverem conectados.";

    public string ChatHintText => HasActiveSession
        ? "Pressione Enter para enviar a mensagem atual."
        : "O chat fica disponivel quando a sessao esta ativa.";

    public string MatchLogHintText => MatchLog.Count == 0
        ? "As jogadas importantes da partida aparecem aqui."
        : $"{MatchLog.Count} eventos de partida registrados.";

    public string DiagnosticsConnectionText => BuildDiagnosticsConnectionText(_bundle.Connection.Network);

    public string DiagnosticsLogHintText => DiagnosticsLog.Count == 0
        ? "Nenhum evento de diagnostico registrado ainda."
        : $"{DiagnosticsLog.Count} eventos de diagnostico registrados.";

    public string SessionActionHintText => CanResetSession
        ? "Ctrl+W encerra a sessao atual."
        : "Abra ou entre em uma sessao para habilitar o encerramento.";

    public Visibility InfoBannerVisibility => string.IsNullOrWhiteSpace(InfoBannerText) ? Visibility.Collapsed : Visibility.Visible;

    public Visibility ErrorBannerVisibility => string.IsNullOrWhiteSpace(ErrorBannerText) ? Visibility.Collapsed : Visibility.Visible;

    public Visibility ChatEmptyVisibility => ChatFeed.Count == 0 ? Visibility.Visible : Visibility.Collapsed;

    public Visibility MatchLogEmptyVisibility => MatchLog.Count == 0 ? Visibility.Visible : Visibility.Collapsed;

    public Visibility DiagnosticsEmptyVisibility => DiagnosticsLog.Count == 0 ? Visibility.Visible : Visibility.Collapsed;

    public AppShellViewModel()
    {
        _dispatcherQueue = DispatcherQueue.GetForCurrentThread();
        _core = new TrucoCoreService();
        VersionText = BuildVersionText(_core.GetVersions());
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: true);
        _ = PollLoopAsync(_cts.Token);
    }

    public void Dispose()
    {
        _cts.Cancel();
        _core.CloseSession();
        _core.Dispose();
        _cts.Dispose();
    }

    [RelayCommand]
    private void ShowHome() => SetMenuPane("home");

    [RelayCommand]
    private void ShowOfflineSetup() => SetMenuPane("offline");

    [RelayCommand]
    private void ShowHostSetup() => SetMenuPane("host");

    [RelayCommand]
    private void ShowJoinSetup() => SetMenuPane("join");

    [RelayCommand]
    private void ToggleDiagnostics() => IsDiagnosticsOpen = !IsDiagnosticsOpen;

    partial void OnIsDiagnosticsOpenChanged(bool value)
    {
        OnPropertyChanged(nameof(DiagnosticsToggleLabel));
    }

    partial void OnChatInputChanged(string value)
    {
        CanSendChat = HasActiveSession && !string.IsNullOrWhiteSpace(value);
        OnPropertyChanged(nameof(ChatHintText));
    }

    partial void OnInfoBannerTextChanged(string value)
    {
        OnPropertyChanged(nameof(InfoBannerVisibility));
    }

    partial void OnErrorBannerTextChanged(string value)
    {
        OnPropertyChanged(nameof(ErrorBannerVisibility));
    }

    [RelayCommand]
    private void OpenDiagnostics() => IsDiagnosticsOpen = true;

    [RelayCommand]
    private void CloseDiagnostics() => IsDiagnosticsOpen = false;

    [RelayCommand]
    private void ForceTick()
    {
        HandleDispatchResult(_core.Tick(12), "Pulso de CPU executado.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void CopyInviteKey() => CopyTextToClipboard(InviteKey);

    [RelayCommand]
    private void CopyReplacementInvite() => CopyTextToClipboard(ReplacementInviteKey);

    [RelayCommand]
    private void ToggleLocale()
    {
        string nextLocale = LocaleCode == "en-US" ? "pt-BR" : "en-US";
        AppError? error = _core.SetLocale(nextLocale);
        HandleDispatchResult(error, nextLocale == "en-US"
            ? "Idioma alterado para English (US)."
            : "Idioma alterado para Português (BR).");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: true);
    }

    [RelayCommand]
    private void StartOfflineGame()
    {
        string playerName = NormalizeName(OfflinePlayerName);
        List<string> names = [playerName, "CPU-adv1"];
        List<bool> cpu = [false, true];
        if (OfflineNumPlayers == 4)
        {
            names.Add("CPU-amiga");
            names.Add("CPU-adv2");
            cpu.Add(true);
            cpu.Add(true);
        }

        AppError? error = _core.StartOfflineGame(names.ToArray(), cpu.ToArray());
        HandleDispatchResult(error, "Partida offline criada.");
        if (error is null)
        {
            ChatFeed.Clear();
        }
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void NewHand()
    {
        HandleDispatchResult(_core.NewHand(), "Nova mão iniciada.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void CreateHostSession()
    {
        AppError? error = _core.CreateHostSession(
            NormalizeName(HostName),
            HostNumPlayers,
            NullIfWhitespace(BindAddress),
            NullIfWhitespace(RelayUrl),
            NullIfWhitespace(TransportMode));
        HandleDispatchResult(error, "Sessão host criada.");
        if (error is null)
        {
            ChatFeed.Clear();
        }
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void JoinOnlineSession()
    {
        AppError? error = _core.JoinSession(
            JoinKey.Trim(),
            NormalizeName(JoinPlayerName),
            string.IsNullOrWhiteSpace(DesiredRole) ? "auto" : DesiredRole.Trim());
        HandleDispatchResult(error, "Sessão conectada.");
        if (error is null)
        {
            ChatFeed.Clear();
        }
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void StartHostedMatch()
    {
        HandleDispatchResult(_core.StartHostedMatch(), "Partida online iniciada.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void CloseSession()
    {
        HandleDispatchResult(_core.CloseSession(), "Sessão encerrada.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void ResetSession()
    {
        HandleDispatchResult(_core.ResetSession(), "Sessão reiniciada.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void SendChat()
    {
        string text = ChatInput.Trim();
        if (string.IsNullOrWhiteSpace(text))
        {
            return;
        }

        HandleDispatchResult(_core.SendChat(text), "Mensagem enviada.");
        ChatInput = string.Empty;
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void VoteHost()
    {
        if (SelectedCandidateSeat is null)
        {
            ErrorBannerText = "Selecione um slot para votar host.";
            return;
        }

        HandleDispatchResult(_core.VoteHost(SelectedCandidateSeat.SeatIndex), "Voto de host enviado.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void RequestReplacementInvite()
    {
        if (SelectedReplacementSeat is null)
        {
            ErrorBannerText = "Selecione um slot para gerar convite de reposição.";
            return;
        }

        HandleDispatchResult(_core.RequestReplacementInvite(SelectedReplacementSeat.SeatIndex), "Pedido de substituição enviado.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void PlayCard(CardState? card)
    {
        int index = FindLocalHandCardIndex(card);
        if (index < 0)
        {
            ErrorBannerText = "Carta não encontrada na mão local.";
            return;
        }

        HandleDispatchResult(_core.PlayCard(index), "Carta enviada.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void PlayFaceDownCard(CardState? card)
    {
        int index = FindLocalHandCardIndex(card);
        if (index < 0)
        {
            ErrorBannerText = "Carta não encontrada na mão local.";
            return;
        }

        HandleDispatchResult(_core.PlayCard(index, faceDown: true), "Carta virada enviada.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void VoteHostForSeat(LobbySeatViewModel? seat)
    {
        if (seat is null || !seat.CanVoteHost)
        {
            return;
        }

        HandleDispatchResult(_core.VoteHost(seat.SeatIndex), "Voto de host enviado.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void RequestReplacementInviteForSeat(LobbySeatViewModel? seat)
    {
        if (seat is null || !seat.CanRequestReplacement)
        {
            return;
        }

        HandleDispatchResult(_core.RequestReplacementInvite(seat.SeatIndex), "Pedido de substituição enviado.");
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    [RelayCommand]
    private void RequestTruco() => DispatchGameAction(_core.RequestTruco(), "Pedido de truco enviado.");

    [RelayCommand]
    private void AcceptTruco() => DispatchGameAction(_core.AcceptTruco(), "Truco aceito.");

    [RelayCommand]
    private void RefuseTruco() => DispatchGameAction(_core.RefuseTruco(), "Truco recusado.");

    private void DispatchGameAction(AppError? error, string successMessage)
    {
        HandleDispatchResult(error, successMessage);
        RefreshSnapshot(_core.GetSnapshot(), preserveMenuPane: false);
    }

    private async Task PollLoopAsync(CancellationToken token)
    {
        try
        {
            while (!token.IsCancellationRequested)
            {
                await Task.Delay(120, token);
                SnapshotBundle bundle = _core.GetSnapshot();
                List<AppEvent> drained = [];
                AppEvent? appEvent;
                while ((appEvent = _core.PollEvent()) is not null)
                {
                    drained.Add(appEvent);
                }

                _dispatcherQueue.TryEnqueue(() =>
                {
                    foreach (AppEvent ev in drained)
                    {
                        HandleEvent(ev);
                    }
                    RefreshSnapshot(bundle, preserveMenuPane: false);
                });
            }
        }
        catch (OperationCanceledException) when (token.IsCancellationRequested)
        {
        }
        catch (Exception ex)
        {
            _dispatcherQueue.TryEnqueue(() =>
            {
                ErrorBannerText = $"Erro no runtime: {ex.Message}";
                AddChatEntry("error", ErrorBannerText, "#FF7070", string.Empty);
            });
        }
    }

    private void RefreshSnapshot(SnapshotBundle bundle, bool preserveMenuPane)
    {
        NormalizeBundle(bundle);
        _bundle = bundle;
        if (bundle.Mode == "idle" && !preserveMenuPane)
        {
            ChatFeed.Clear();
            InfoBannerText = string.Empty;
        }
        LocaleCode = bundle.Locale;
        LocaleDisplayText = BuildLocaleDisplayText(bundle.Locale);
        CurrentModeText = bundle.Mode;
        InviteKey = bundle.Lobby?.InviteKey ?? string.Empty;
        if (bundle.Mode == "idle")
        {
            ReplacementInviteKey = string.Empty;
        }
        ConnectionDetails = BuildConnectionDetails(bundle);
        StatusText = BuildStatusText(bundle);
        ErrorBannerText = FormatAppError(bundle.Connection.LastError);

        MatchLog.ReplaceWith(bundle.Match?.Logs ?? []);
        DiagnosticsLog.ReplaceWith(bundle.Diagnostics.EventLog ?? []);
        UpdateScreenState(bundle.Mode, preserveMenuPane);
        UpdateLobby(bundle.Lobby);
        UpdateTable(bundle.Match);
        UpdateScorePips();
        UpdateActionState(bundle);
        NotifyStateChanged();
    }

    public ObservableCollection<HandCardViewModel> RoundCardsPile { get; } = [];

    public HandCardViewModel? DeckCardViewModel => _bundle.Match?.CurrentHand?.Vira is { Rank: not "" }
        ? new HandCardViewModel { Card = new CardState { Rank = "", Suit = "" }, IsFaceUp = false, Scale = 1.0, Rotation = -4, TranslateX = -12, TranslateY = 4 }
        : null;

    private void NotifyStateChanged()
    {
        OnPropertyChanged(nameof(UsScore));
        OnPropertyChanged(nameof(ThemScore));
        OnPropertyChanged(nameof(UsProgressValue));
        OnPropertyChanged(nameof(ThemProgressValue));
        OnPropertyChanged(nameof(UsProgressBrushHex));
        OnPropertyChanged(nameof(ThemProgressBrushHex));
        OnPropertyChanged(nameof(UsProgressAccessibilityLabel));
        OnPropertyChanged(nameof(ThemProgressAccessibilityLabel));
        OnPropertyChanged(nameof(DisputeBannerVisibility));
        OnPropertyChanged(nameof(StakeText));
        OnPropertyChanged(nameof(ViraText));
        OnPropertyChanged(nameof(ManilhaText));
        OnPropertyChanged(nameof(ViraCardViewModel));
        OnPropertyChanged(nameof(DeckCardViewModel));
        OnPropertyChanged(nameof(ManilhaCardViewModel));
        OnPropertyChanged(nameof(Trick1Text));
        OnPropertyChanged(nameof(Trick2Text));
        OnPropertyChanged(nameof(Trick3Text));
        OnPropertyChanged(nameof(Trick1Visibility));
        OnPropertyChanged(nameof(Trick2Visibility));
        OnPropertyChanged(nameof(Trick3Visibility));
        OnPropertyChanged(nameof(CurrentTurnText));
        OnPropertyChanged(nameof(WinnerText));
        OnPropertyChanged(nameof(StatusText));
        OnPropertyChanged(nameof(GameVisibility));
        OnPropertyChanged(nameof(DiagnosticsSummaryText));
        OnPropertyChanged(nameof(ReplaySeedText));
        OnPropertyChanged(nameof(InviteShareHintText));
        OnPropertyChanged(nameof(ReplacementInviteHintText));
        OnPropertyChanged(nameof(LobbySummaryText));
        OnPropertyChanged(nameof(LobbyActionHintText));
        OnPropertyChanged(nameof(StartHostedMatchHintText));
        OnPropertyChanged(nameof(ChatHintText));
        OnPropertyChanged(nameof(MatchLogHintText));
        OnPropertyChanged(nameof(DiagnosticsConnectionText));
        OnPropertyChanged(nameof(DiagnosticsLogHintText));
        OnPropertyChanged(nameof(SessionActionHintText));
        OnPropertyChanged(nameof(InfoBannerVisibility));
        OnPropertyChanged(nameof(ErrorBannerVisibility));
        OnPropertyChanged(nameof(ChatEmptyVisibility));
        OnPropertyChanged(nameof(MatchLogEmptyVisibility));
        OnPropertyChanged(nameof(DiagnosticsEmptyVisibility));
        OnPropertyChanged(nameof(LeftSeatVisibility));
        OnPropertyChanged(nameof(RightSeatVisibility));
        OnPropertyChanged(nameof(TopSeatVisibility));
        OnPropertyChanged(nameof(TopSeat));
        OnPropertyChanged(nameof(LeftSeat));
        OnPropertyChanged(nameof(RightSeat));
        OnPropertyChanged(nameof(BottomSeat));
        OnPropertyChanged(nameof(TopSeat.Name));
        OnPropertyChanged(nameof(BottomSeat.Name));
        OnPropertyChanged(nameof(BottomSeat.IsCurrentTurn));
        OnPropertyChanged(nameof(HandSummary));
    }

    public string Trick1Text => GetTrickText(0);
    public string Trick2Text => GetTrickText(1);
    public string Trick3Text => GetTrickText(2);

    private string GetTrickText(int index)
    {
        if (_bundle.Match?.CurrentHand?.TrickResults is { } results && index < results.Count)
        {
            int winnerTeam = results[index];
            if (winnerTeam == -1)
            {
                return $"Rodada {index + 1}: EMPATE";
            }

            if (winnerTeam is 0 or 1)
            {
                return $"Rodada {index + 1}: {GameStateHelper.GetRelativeTeamLabel(winnerTeam, BottomSeat.TeamIndex)}";
            }
        }

        return string.Empty;
    }

    public Microsoft.UI.Xaml.Visibility Trick1Visibility => string.IsNullOrWhiteSpace(Trick1Text) ? Microsoft.UI.Xaml.Visibility.Collapsed : Microsoft.UI.Xaml.Visibility.Visible;
    public Microsoft.UI.Xaml.Visibility Trick2Visibility => string.IsNullOrWhiteSpace(Trick2Text) ? Microsoft.UI.Xaml.Visibility.Collapsed : Microsoft.UI.Xaml.Visibility.Visible;
    public Microsoft.UI.Xaml.Visibility Trick3Visibility => string.IsNullOrWhiteSpace(Trick3Text) ? Microsoft.UI.Xaml.Visibility.Collapsed : Microsoft.UI.Xaml.Visibility.Visible;
    public Microsoft.UI.Xaml.Visibility DisputeBannerVisibility => CanAnswerRaise ? Microsoft.UI.Xaml.Visibility.Visible : Microsoft.UI.Xaml.Visibility.Collapsed;

    public const int MatchTargetPoints = 12;

    public int UsScore => _bundle.Match?.MatchPoints.GetValueOrDefault(0) ?? 0;
    public int ThemScore => _bundle.Match?.MatchPoints.GetValueOrDefault(1) ?? 0;
    public double UsProgressValue => Math.Clamp(UsScore, 0, MatchTargetPoints);
    public double ThemProgressValue => Math.Clamp(ThemScore, 0, MatchTargetPoints);
    public string UsProgressBrushHex => UsScore >= MatchTargetPoints - 1 ? "#FFFFD54F" : "#FF4FD195";
    public string ThemProgressBrushHex => ThemScore >= MatchTargetPoints - 1 ? "#FFFFD54F" : "#FFF47C63";
    public string UsProgressAccessibilityLabel => $"Nós: {Math.Clamp(UsScore, 0, MatchTargetPoints)} de {MatchTargetPoints} pontos";
    public string ThemProgressAccessibilityLabel => $"Eles: {Math.Clamp(ThemScore, 0, MatchTargetPoints)} de {MatchTargetPoints} pontos";

    private int _prevUsScore;
    private int _prevThemScore;

    private void UpdateScorePips()
    {
        int us = UsScore;
        int them = ThemScore;
        ReplacePips(UsScorePips, BuildScorePips(us, _prevUsScore, isFriendly: true));
        ReplacePips(ThemScorePips, BuildScorePips(them, _prevThemScore, isFriendly: false));
        _prevUsScore = us;
        _prevThemScore = them;
    }

    private static void ReplacePips(ObservableCollection<MatchScorePipViewModel> target, List<MatchScorePipViewModel> items)
    {
        target.Clear();
        foreach (MatchScorePipViewModel item in items)
        {
            target.Add(item);
        }
    }

    private static List<MatchScorePipViewModel> BuildScorePips(int points, int prevPoints, bool isFriendly)
    {
        int clamped = Math.Clamp(points, 0, MatchTargetPoints);
        int prevClamped = Math.Clamp(prevPoints, 0, MatchTargetPoints);
        bool isMatchPoint = clamped >= MatchTargetPoints - 1;
        string filledHex = isMatchPoint
            ? "#FFFFD54F"
            : isFriendly
                ? "#FF4FD195"
                : "#FFF47C63";
        const string newBeanHex = "#FFFFD54F";
        const string emptyHex = "#26FFFFFF";

        var list = new List<MatchScorePipViewModel>(MatchTargetPoints);
        for (int i = 0; i < MatchTargetPoints; i++)
        {
            bool filled = i < clamped;
            bool isNew = filled && clamped > prevClamped && i >= prevClamped;
            double rightGap = (i < MatchTargetPoints - 1 && (i + 1) % 3 == 0) ? 6 : 2;
            list.Add(new MatchScorePipViewModel
            {
                FillHex = isNew ? newBeanHex : (filled ? filledHex : emptyHex),
                PipMargin = new Thickness(0, 0, rightGap, 0),
            });
        }
        return list;
    }
    public string StakeText => (_bundle.Match?.CurrentHand.Stake ?? 1).ToString(CultureInfo.InvariantCulture);
    public string ViraText => _bundle.Match?.CurrentHand?.Vira?.ShortLabel ?? "--";
    public string ManilhaText => _bundle.Match?.CurrentHand?.Manilha ?? "--";

    public HandCardViewModel? ViraCardViewModel => _bundle.Match?.CurrentHand?.Vira is { Rank: not "" } vira
        ? new HandCardViewModel { Card = vira, IsFaceUp = true, Scale = 1.0, Rotation = 0 }
        : null;

    public HandCardViewModel? ManilhaCardViewModel => !string.IsNullOrWhiteSpace(_bundle.Match?.CurrentHand?.Manilha)
        ? new HandCardViewModel { Card = new CardState { Rank = _bundle.Match.CurrentHand.Manilha, Suit = "" }, IsFaceUp = true, Scale = 1.0, Rotation = 0 }
        : null;

    public string CurrentTurnText => BuildCurrentTurnText(_bundle.Match, BottomSeat);
    public string WinnerText => _bundle.Match?.MatchFinished == true ? $"Time vencedor: {_bundle.Match.WinnerTeam}" : string.Empty;

    private void UpdateScreenState(string mode, bool preserveMenuPane)
    {
        if (!preserveMenuPane && mode.EndsWith("_lobby", StringComparison.Ordinal))
        {
            _menuPane = "lobby";
        }
        else if (!preserveMenuPane && mode.EndsWith("_match", StringComparison.Ordinal))
        {
            _menuPane = "game";
        }
        else if (!preserveMenuPane && mode == "idle" && (_menuPane == "lobby" || _menuPane == "game"))
        {
            _menuPane = "home";
        }

        HomeVisibility = _menuPane == "home" && mode == "idle" ? Visibility.Visible : Visibility.Collapsed;
        OfflineVisibility = _menuPane == "offline" && mode == "idle" ? Visibility.Visible : Visibility.Collapsed;
        HostVisibility = _menuPane == "host" && mode == "idle" ? Visibility.Visible : Visibility.Collapsed;
        JoinVisibility = _menuPane == "join" && mode == "idle" ? Visibility.Visible : Visibility.Collapsed;
        LobbyVisibility = mode.EndsWith("_lobby", StringComparison.Ordinal) ? Visibility.Visible : Visibility.Collapsed;
        GameVisibility = mode.EndsWith("_match", StringComparison.Ordinal) ? Visibility.Visible : Visibility.Collapsed;
        InviteVisibility = string.IsNullOrWhiteSpace(InviteKey) ? Visibility.Collapsed : Visibility.Visible;
        ReplacementInviteVisibility = string.IsNullOrWhiteSpace(ReplacementInviteKey) ? Visibility.Collapsed : Visibility.Visible;
        IsLobbyScreen = LobbyVisibility == Visibility.Visible;
        IsGameScreen = GameVisibility == Visibility.Visible;
        IsMenuScreen = !IsLobbyScreen && !IsGameScreen;
    }

    private void UpdateLobby(LobbySnapshot? lobby)
    {
        List<LobbySeatViewModel> seats = [];
        Dictionary<int, int> seatProtocolVersions = _bundle.Connection.Network?.SeatProtocolVersions ?? [];
        Dictionary<int, LobbySlotState> uiSlots = _bundle.Ui.LobbySlots.ToDictionary(slot => slot.Seat, slot => slot);
        if (lobby is not null)
        {
            for (int i = 0; i < lobby.NumPlayers; i++)
            {
                uiSlots.TryGetValue(i, out LobbySlotState? uiSlot);
                string name = i < lobby.Slots.Count ? lobby.Slots[i] : string.Empty;
                bool connected = lobby.ConnectedSeats.GetValueOrDefault(i) || i == 0 && (lobby.HostSeat == 0 || lobby.AssignedSeat == 0);
                bool isEmpty = uiSlot?.IsEmpty ?? string.IsNullOrWhiteSpace(name);
                seats.Add(new LobbySeatViewModel
                {
                    SeatIndex = i,
                    Name = string.IsNullOrWhiteSpace(uiSlot?.Name) ? string.IsNullOrWhiteSpace(name) ? "assento vazio" : name : uiSlot.Name,
                    IsAssigned = uiSlot?.IsLocal ?? i == lobby.AssignedSeat,
                    IsConnected = uiSlot?.IsConnected ?? connected,
                    IsHost = uiSlot?.IsHost ?? i == lobby.HostSeat,
                    IsEmpty = isEmpty,
                    IsProvisionalCpu = uiSlot?.IsProvisionalCpu ?? false,
                    CanVoteHost = uiSlot?.CanVoteHost ?? false,
                    CanRequestReplacement = uiSlot?.CanRequestReplacement ?? false,
                    ProtocolVersion = seatProtocolVersions.GetValueOrDefault(i),
                    StatusText = string.IsNullOrWhiteSpace(uiSlot?.Status)
                        ? connected ? "conectado" : lobby.Started && !isEmpty ? "aguardando reconexão" : "livre"
                        : FormatLobbySlotStatus(uiSlot.Status),
                });
            }
        }

        LobbySeats.ReplaceWith(seats);
        CandidateSeats.ReplaceWith(seats.Where(s => !s.IsEmpty));
        ReplacementSeats.ReplaceWith(seats.Where(s => s.SeatIndex > 0 && !s.IsEmpty));
        SelectedCandidateSeat = CandidateSeats.FirstOrDefault(s => s.SeatIndex == SelectedCandidateSeat?.SeatIndex) ?? CandidateSeats.FirstOrDefault();
        SelectedReplacementSeat = ReplacementSeats.FirstOrDefault(s => s.SeatIndex == SelectedReplacementSeat?.SeatIndex) ?? ReplacementSeats.FirstOrDefault();
        CanStartHostedMatch = _bundle.Mode == "host_lobby" && lobby is not null && lobby.Slots.Count == lobby.NumPlayers && lobby.Slots.All(s => !string.IsNullOrWhiteSpace(s));
    }

    private void UpdateTable(MatchSnapshot? match)
    {
        RoundCardsPile.Clear();

        if (match is null || match.Players.Count == 0)
        {
            ResetSeat(BottomSeat);
            ResetSeat(TopSeat);
            ResetSeat(LeftSeat);
            ResetSeat(RightSeat);
            LeftSeatVisibility = Visibility.Collapsed;
            RightSeatVisibility = Visibility.Collapsed;
            TopSeatVisibility = Visibility.Collapsed;
            HandSummary = string.Empty;
            PendingRaiseText = string.Empty;
            return;
        }

        int localIndex = match.CurrentPlayerIdx >= 0 ? match.CurrentPlayerIdx : 0;
        List<TableSeatViewModel> layout = BuildTableLayout(match, localIndex);
        UpdateSeatInPlace(BottomSeat, layout[0]);
        UpdateSeatInPlace(TopSeat, layout[1]);
        UpdateSeatInPlace(LeftSeat, layout[2]);
        UpdateSeatInPlace(RightSeat, layout[3]);

        LocalSeatTitle = BottomSeat.Name;
        TopSeatVisibility = TopSeat.IsVisible ? Visibility.Visible : Visibility.Collapsed;
        LeftSeatVisibility = LeftSeat.IsVisible ? Visibility.Visible : Visibility.Collapsed;
        RightSeatVisibility = RightSeat.IsVisible ? Visibility.Visible : Visibility.Collapsed;
        HandSummary = $"Mão local: {BottomSeat.HandCount} cartas  |  Rodada {match.CurrentHand.Round + 1}";
        PendingRaiseText = BuildRaiseSummary(match);

        if (match.CurrentHand?.RoundCards is { Count: > 0 } played)
        {
            for (int i = 0; i < played.Count; i++)
            {
                RoundCardsPile.Add(new HandCardViewModel
                {
                    Card = played[i].Card,
                    IsFaceUp = !string.IsNullOrEmpty(played[i].Card?.Rank),
                    Scale = 0.9,
                    Rotation = i * 15 - 10,
                    TranslateX = i * 15 - 5,
                    TranslateY = i * -10
                });
            }
        }
    }

    private static void ResetSeat(TableSeatViewModel seat)
    {
        seat.SeatIndex = -1;
        seat.PlayerId = -1;
        seat.Name = string.Empty;
        seat.RoleLabel = string.Empty;
        seat.TeamIndex = -1;
        seat.TeamLabel = string.Empty;
        seat.IsVisible = false;
        seat.IsLocal = false;
        seat.IsCurrentTurn = false;
        seat.IsCpu = false;
        seat.IsProvisionalCpu = false;
        seat.HandCount = 0;
        seat.HandCards.Clear();
        seat.PlayedCard = null;
        seat.PlayedCardViewModel = null;
    }

    private static void UpdateSeatInPlace(TableSeatViewModel existing, TableSeatViewModel target)
    {
        existing.SeatIndex = target.SeatIndex;
        existing.PlayerId = target.PlayerId;
        existing.Name = target.Name;
        existing.RoleLabel = target.RoleLabel;
        existing.TeamIndex = target.TeamIndex;
        existing.TeamLabel = target.TeamLabel;
        existing.IsVisible = target.IsVisible;
        existing.IsLocal = target.IsLocal;
        existing.IsCurrentTurn = target.IsCurrentTurn;
        existing.IsCpu = target.IsCpu;
        existing.IsProvisionalCpu = target.IsProvisionalCpu;
        existing.HandCount = target.HandCount;
        existing.PlayedCard = target.PlayedCard;
        existing.PlayedCardViewModel = target.PlayedCardViewModel;

        SyncHandCards(existing.HandCards, target.HandCards);
    }

    private static void SyncHandCards(ObservableCollection<HandCardViewModel> existing, IList<HandCardViewModel> targetList)
    {
        for (int i = existing.Count - 1; i >= 0; i--)
        {
            var item = existing[i];
            bool found = false;
            foreach (var target in targetList)
            {
                if (CardsEqual(item.Card, target.Card))
                {
                    found = true;
                    break;
                }
            }
            if (!found)
            {
                existing.RemoveAt(i);
            }
        }

        for (int i = 0; i < targetList.Count; i++)
        {
            var target = targetList[i];
            int existingIdx = -1;
            for (int j = 0; j < existing.Count; j++)
            {
                if (CardsEqual(existing[j].Card, target.Card))
                {
                    existingIdx = j;
                    break;
                }
            }

            if (existingIdx == -1)
            {
                if (i < existing.Count)
                {
                    existing.Insert(i, target);
                }
                else
                {
                    existing.Add(target);
                }
            }
            else
            {
                var existingItem = existing[existingIdx];
                existingItem.IsFaceUp = target.IsFaceUp;
                existingItem.Rotation = target.Rotation;
                existingItem.Scale = target.Scale;
                existingItem.TranslateX = target.TranslateX;
                existingItem.TranslateY = target.TranslateY;

                if (existingIdx != i)
                {
                    existing.Move(existingIdx, i);
                }
            }
        }
    }

    private static bool CardsEqual(CardState? c1, CardState? c2)
    {
        if (c1 == null && c2 == null) return true;
        if (c1 == null || c2 == null) return false;
        return c1.Rank == c2.Rank && c1.Suit == c2.Suit;
    }

    private void UpdateActionState(SnapshotBundle bundle)
    {
        MatchSnapshot? match = bundle.Match;
        bool hasMatch = match is not null;
        ActionSnapshot actions = bundle.Ui.Actions;
        HasActiveSession = bundle.Mode != "idle";
        CanResetSession = actions.CanCloseSession;
        CanSendChat = HasActiveSession && !string.IsNullOrWhiteSpace(ChatInput);
        CanForceTick = hasMatch;
        CanStartNewHand = hasMatch && (bundle.Mode == "offline_match" || bundle.Mode == "host_match");
        bool isMaoDeOnzePending = match?.CurrentHand?.MaoDeOnzePending == true;
        bool isMaoDeFerro = match?.CurrentHand?.IsMaoDeFerro == true;
        int currentStake = match?.CurrentHand?.Stake ?? 1;
        int pendingTo = isMaoDeOnzePending
            ? 3
            : (match?.PendingRaiseTo ?? 0) > 0
                ? match!.PendingRaiseTo
                : currentStake switch { 1 => 3, 3 => 6, 6 => 9, _ => 12 };
        bool canEscalate = !isMaoDeOnzePending && (!actions.MustRespond || pendingTo < MatchTargetPoints);

        CanRequestTruco = hasMatch && actions.CanAskOrRaise && canEscalate;
        CanAcceptTruco = hasMatch && actions.CanAccept;
        CanRefuseTruco = hasMatch && actions.CanRefuse;
        CanAnswerRaise = hasMatch && actions.MustRespond;
        CanPlayCards = hasMatch && actions.CanPlayCard && BottomSeat.HandCount > 0;
        CanPlayFaceDown = CanPlayCards && (match?.CurrentHand?.Round ?? 0) >= 2 && !isMaoDeFerro;
        if (hasMatch && actions.MustRespond)
        {
            if (isMaoDeOnzePending)
            {
                AcceptTrucoLabel = "[A] Jogar Mão de 11 (3)";
                RefuseTrucoLabel = "[R] Correr (+1)";
                RequestTrucoLabel = "[T] Subir";
            }
            else
            {
                AcceptTrucoLabel = $"[A] Aceitar ({pendingTo})";
                RefuseTrucoLabel = "[R] Correr";
                if (pendingTo < MatchTargetPoints)
                {
                    string nextCall = GameStateHelper.GetAskTrucoLabel(pendingTo);
                    int nextTo = pendingTo switch { 3 => 6, 6 => 9, _ => 12 };
                    RequestTrucoLabel = $"[T] Subir ({nextCall} {nextTo})";
                }
                else
                {
                    RequestTrucoLabel = "[T] Subir";
                }
            }
        }
        else
        {
            AcceptTrucoLabel = "[A] Aceitar";
            RefuseTrucoLabel = "[R] Correr";
            RequestTrucoLabel = hasMatch
                ? $"[T] {GameStateHelper.GetAskTrucoLabel(match?.CurrentHand?.Stake)}"
                : "[T] TRUCO!";
        }
    }

    private void HandleEvent(AppEvent appEvent)
    {
        switch (appEvent.Kind)
        {
            case "error":
                AppError? error = DeserializePayload<AppError>(appEvent.Payload);
                if (error is not null)
                {
                    ErrorBannerText = FormatAppError(error);
                    AddChatEntry("error", ErrorBannerText, "#FF7070", appEvent.Timestamp);
                }
                break;
            case "locale_changed":
                if (appEvent.Payload.TryGetProperty("locale", out JsonElement localeEl))
                {
                    string locale = localeEl.GetString() ?? LocaleCode;
                    LocaleCode = locale;
                    LocaleDisplayText = BuildLocaleDisplayText(locale);
                    AddChatEntry("system", $"Idioma alterado para {BuildLocaleName(locale)}.", "#80C8FF", appEvent.Timestamp);
                }
                break;
            case "chat":
                string author = appEvent.Payload.TryGetProperty("author", out JsonElement authorEl) ? authorEl.GetString() ?? "chat" : "chat";
                string text = appEvent.Payload.TryGetProperty("text", out JsonElement textEl) ? textEl.GetString() ?? string.Empty : string.Empty;
                AddChatEntry("chat", $"{author}: {text}", "#7EE787", appEvent.Timestamp);
                break;
            case "system":
                string systemText = appEvent.Payload.TryGetProperty("text", out JsonElement systemEl) ? systemEl.GetString() ?? string.Empty : appEvent.Payload.ToString();
                InfoBannerText = systemText;
                AddChatEntry("system", systemText, "#80C8FF", appEvent.Timestamp);
                break;
            case "host_created":
                if (appEvent.Payload.TryGetProperty("invite_key", out JsonElement inviteEl))
                {
                    InviteKey = inviteEl.GetString() ?? string.Empty;
                    AddChatEntry("system", "Convite do host atualizado.", "#80C8FF", appEvent.Timestamp);
                }
                break;
            case "replacement_invite":
                if (appEvent.Payload.TryGetProperty("invite_key", out JsonElement replacementEl))
                {
                    ReplacementInviteKey = replacementEl.GetString() ?? string.Empty;
                    AddChatEntry("system", "Convite de reposição gerado.", "#FFD166", appEvent.Timestamp);
                }
                break;
            case "tick":
                AddChatEntry("system", "Pulso de CPU processado.", "#80C8FF", appEvent.Timestamp);
                break;
            case "client_joined":
                AddChatEntry("system", "Jogador entrou na sessão.", "#80C8FF", appEvent.Timestamp);
                break;
            case "lobby_updated":
                AddChatEntry("system", "Lobby atualizado.", "#80C8FF", appEvent.Timestamp);
                break;
            case "match_updated":
                AddChatEntry("system", "Mesa atualizada.", "#80C8FF", appEvent.Timestamp);
                break;
            case "failover_promoted":
            case "failover_rejoined":
            case "session_ready":
            case "match_started":
            case "session_closed":
                AddChatEntry("system", BuildSystemEventMessage(appEvent.Kind), "#80C8FF", appEvent.Timestamp);
                break;
        }
    }

    private void HandleDispatchResult(AppError? error, string successMessage)
    {
        if (error is null)
        {
            ErrorBannerText = string.Empty;
            InfoBannerText = successMessage;
            return;
        }

        ErrorBannerText = FormatAppError(error);
    }

    private void SetMenuPane(string pane)
    {
        _menuPane = pane;
        RefreshSnapshot(_bundle, preserveMenuPane: true);
    }

    private string BuildLobbySummary()
    {
        if (LobbySeats.Count == 0)
        {
            return "Aguardando assentos do lobby.";
        }

        int occupiedSeats = LobbySeats.Count(seat => !seat.IsEmpty);
        int connectedSeats = LobbySeats.Count(seat => !seat.IsEmpty && seat.IsConnected);
        int provisionalCpuSeats = LobbySeats.Count(seat => seat.IsProvisionalCpu);
        string summary = occupiedSeats == 0
            ? "Nenhum assento ocupado ainda."
            : $"{connectedSeats}/{occupiedSeats} assentos ocupados conectados.";

        if (provisionalCpuSeats > 0)
        {
            summary += $" {provisionalCpuSeats} CPU provisoria aguardando reposicao.";
        }

        return summary;
    }

    private string BuildLobbyActionHint()
    {
        if (LobbySeats.Count == 0)
        {
            return "Os comandos de host e substituicao aparecem quando o lobby estiver carregado.";
        }

        if (LobbySeats.Any(seat => seat.CanRequestReplacement))
        {
            return "Use 'Chamar substituto' para gerar um convite de reposicao para CPU provisoria ou cadeira desconectada.";
        }

        if (LobbySeats.Any(seat => seat.CanVoteHost))
        {
            return "Use 'Votar host' para promover outro assento se o host atual sair.";
        }

        return "A mesa atualiza os convites e botoes especiais conforme os assentos mudam.";
    }

    private static string BuildVersionText(CoreVersions versions)
        => $"Core API {versions.CoreApiVersion}  |  Protocolo {versions.ProtocolVersion}  |  Snapshot {versions.SnapshotSchemaVersion}";

    private static string BuildLocaleDisplayText(string locale)
        => $"Idioma: {BuildLocaleName(locale)}";

    private static string BuildLocaleName(string locale)
        => locale == "en-US" ? "English (US)" : "Português (BR)";

    private static string BuildSystemEventMessage(string kind)
        => kind switch
        {
            "session_ready" => "Sessão pronta.",
            "match_started" => "Partida iniciada.",
            "session_closed" => "Sessão encerrada.",
            "failover_promoted" => "Failover promovido.",
            "failover_rejoined" => "Reconectado após failover.",
            _ => kind.Replace('_', ' '),
        };

    private static string FormatAppError(AppError? error)
        => error is null
            ? string.Empty
            : string.IsNullOrWhiteSpace(error.Code)
                ? error.Message
                : $"{error.Code}: {error.Message}";

    private static string FormatLobbySlotStatus(string status)
        => status switch
        {
            "empty" => "livre",
            "provisional_cpu" => "CPU provisória aguardando reposição",
            "occupied_online" => "conectado",
            "occupied_offline" => "aguardando reconexão",
            _ => status.Replace('_', ' '),
        };

    private static string BuildStatusText(SnapshotBundle bundle)
    {
        if (bundle.Connection.LastError is not null)
        {
            return $"{bundle.Mode} com erro";
        }

        return bundle.Mode switch
        {
            "idle" => "Pronto",
            "offline_match" => "Partida offline em andamento",
            "host_lobby" => "Lobby do host",
            "host_match" => "Partida online como host",
            "client_lobby" => "Lobby conectado",
            "client_match" => "Partida online conectada",
            _ => bundle.Mode,
        };
    }

    private static string BuildConnectionDetails(SnapshotBundle bundle)
    {
        NetworkSnapshot? network = bundle.Connection.Network;
        string transport = FormatTransport(network?.Transport);
        string supported = FormatSupportedVersions(network);
        string compatibility = BuildCompatibilitySummary(bundle, network);
        string route = BuildRouteSummary(network);
        return $"Status: {bundle.Connection.Status}  |  Rede: {transport}  |  Rota: {route}  |  Compat: {compatibility}  |  Build: {supported}";
    }

    private static string BuildDiagnosticsConnectionText(NetworkSnapshot? network)
    {
        if (network is null)
        {
            return "Sessao offline. Nenhum transporte remoto ativo.";
        }

        List<string> parts =
        [
            $"Pedido: {FormatTransport(network.RequestedTransport)}",
            $"Ativo: {FormatTransport(network.Transport)}",
        ];

        if (network.DirectPathKnown)
        {
            parts.Add(network.DirectPath ? "Rota direta confirmada" : "Sem rota direta");
        }

        if (network.RelayFallback)
        {
            parts.Add("Fallback via relay ativo");
        }

        if (!string.IsNullOrWhiteSpace(network.CoordinatorStatus))
        {
            parts.Add($"Coordenador: {network.CoordinatorStatus}");
        }

        if (!string.IsNullOrWhiteSpace(network.TailnetNode))
        {
            parts.Add($"Tailnet: {network.TailnetNode}");
        }

        if (!string.IsNullOrWhiteSpace(network.FallbackReason))
        {
            parts.Add($"Motivo: {network.FallbackReason}");
        }

        return string.Join("  |  ", parts);
    }

    private static string BuildCompatibilitySummary(SnapshotBundle bundle, NetworkSnapshot? network)
    {
        if (network is null)
        {
            return "offline";
        }

        if (bundle.Connection.IsHost)
        {
            IEnumerable<string> seatVersions = network.SeatProtocolVersions
                .Values
                .Where(version => version > 0)
                .Distinct()
                .OrderByDescending(version => version)
                .Select(version => $"v{version}");
            string joined = string.Join("/", seatVersions);
            if (string.IsNullOrWhiteSpace(joined))
            {
                joined = FormatSupportedVersions(network);
            }
            return network.MixedProtocolSession ? $"misto {joined}" : joined;
        }

        return network.NegotiatedProtocolVersion > 0
            ? $"negociado v{network.NegotiatedProtocolVersion}"
            : FormatSupportedVersions(network);
    }

    private static string FormatSupportedVersions(NetworkSnapshot? network)
    {
        if (network is null || network.SupportedProtocolVersions.Count == 0)
        {
            return "-";
        }
        return string.Join("/", network.SupportedProtocolVersions.Select(version => $"v{version}"));
    }

    private static string FormatTransport(string? transport)
        => transport switch
        {
            "auto" => "Auto",
            "tailnet_tsnet_v1" => "Tailnet",
            "relay_quic_v2" => "Relay QUIC v2",
            "tcp_tls" => "TCP + TLS",
            "" or null => "offline",
            _ => transport,
        };

    private static string BuildRouteSummary(NetworkSnapshot? network)
    {
        if (network is null)
        {
            return "offline";
        }

        if (network.DirectPathKnown)
        {
            return network.DirectPath ? "direta" : network.RelayFallback ? "relay" : "sem rota direta";
        }

        if (network.RelayFallback)
        {
            return "relay";
        }

        return string.IsNullOrWhiteSpace(network.CoordinatorStatus)
            ? "negociando"
            : network.CoordinatorStatus;
    }

    private static string BuildRaiseSummary(MatchSnapshot match)
    {
        if (match.PendingRaiseFor == -1)
        {
            return string.Empty;
        }

        return $"Truco pendente: time {match.PendingRaiseFor} responde por {match.PendingRaiseTo}";
    }

    private static string BuildCurrentTurnText(MatchSnapshot? match, TableSeatViewModel bottomSeat)
    {
        if (match is null)
        {
            return string.Empty;
        }

        if (match.PendingRaiseFor != -1 && bottomSeat.TeamIndex == match.PendingRaiseFor)
        {
            return "Seu time responde ao truco";
        }

        return bottomSeat.IsCurrentTurn ? "Sua vez" : "Aguardando jogada";
    }

    private static List<TableSeatViewModel> BuildTableLayout(MatchSnapshot match, int localIndex)
    {
        Dictionary<int, PlayedCardState> playedByPlayerId = (match.CurrentHand?.RoundCards ?? [])
            .ToDictionary(card => card.PlayerId, card => card);

        int playerCount = match.Players.Count;
        TableSeatViewModel[] seats = [new(), new(), new(), new()];
        for (int relative = 0; relative < Math.Min(playerCount, 4); relative++)
        {
            int playerIndex = (localIndex + relative) % playerCount;
            PlayerState player = match.Players[playerIndex];
            TableSeatViewModel seat = ToSeatViewModel(playerIndex, relative, player, match, playedByPlayerId);
            switch (relative)
            {
                case 0:
                    seats[0] = seat;
                    break;
                case 1:
                    seats[playerCount == 2 ? 1 : 3] = seat;
                    break;
                case 2:
                    seats[1] = seat;
                    break;
                case 3:
                    seats[2] = seat;
                    break;
            }
        }

        return seats.ToList();
    }

    private static TableSeatViewModel ToSeatViewModel(int playerIndex, int relativeIndex, PlayerState player, MatchSnapshot match, IReadOnlyDictionary<int, PlayedCardState> playedByPlayerId)
    {
        string role = relativeIndex switch
        {
            0 => "Você",
            1 when match.NumPlayers == 2 => "Oponente",
            1 => "Direita",
            2 => "Oponente",
            3 => "Esquerda",
            _ => string.Empty,
        };

        return new TableSeatViewModel
        {
            SeatIndex = playerIndex,
            PlayerId = player.Id,
            Name = player.Name,
            RoleLabel = role,
            TeamIndex = player.Team,
            TeamLabel = $"Time {player.Team}",
            IsVisible = true,
            IsLocal = relativeIndex == 0,
            IsCurrentTurn = player.Id == match.TurnPlayer,
            IsCpu = player.Cpu,
            IsProvisionalCpu = player.ProvisionalCpu,
            HandCount = player.Hand.Count,
            HandCards = new ObservableCollection<HandCardViewModel>(BuildHandVisuals(player.Hand, relativeIndex == 0)),
            PlayedCard = playedByPlayerId.TryGetValue(player.Id, out PlayedCardState? played) ? played.Card : null,
            PlayedCardViewModel = playedByPlayerId.TryGetValue(player.Id, out PlayedCardState? playedCard)
                ? new HandCardViewModel
                {
                    Card = playedCard.FaceDown ? new CardState() : playedCard.Card,
                    IsFaceUp = !playedCard.FaceDown,
                    Scale = 0.85,
                    Rotation = 0
                }
                : null
        };
    }

    private static List<HandCardViewModel> BuildHandVisuals(IReadOnlyList<CardState> cards, bool isLocalSeat)
    {
        if (cards.Count == 0)
        {
            return [];
        }

        int visibleCount = isLocalSeat ? cards.Count : Math.Min(cards.Count, 3);
        double rotationStep = isLocalSeat ? 9.0 : 7.0;
        double scale = isLocalSeat ? 1.0 : 0.72;
        double midpoint = (visibleCount - 1) / 2.0;
        List<HandCardViewModel> result = [];

        for (int index = 0; index < visibleCount; index++)
        {
            double offset = index - midpoint;
            result.Add(new HandCardViewModel
            {
                Card = isLocalSeat ? cards[index] : new CardState { Rank = string.Empty, Suit = string.Empty },
                IsFaceUp = isLocalSeat,
                Rotation = offset * rotationStep,
                Scale = scale,
            });
        }

        return result;
    }

    private static T? DeserializePayload<T>(JsonElement payload)
    {
        if (payload.ValueKind is JsonValueKind.Null or JsonValueKind.Undefined)
        {
            return default;
        }

        return JsonSerializer.Deserialize<T>(payload.GetRawText(), new JsonSerializerOptions { PropertyNameCaseInsensitive = true });
    }

    private void AddChatEntry(string channel, string text, string accent, string timestamp)
    {
        if (string.IsNullOrWhiteSpace(text))
        {
            return;
        }

        ChatFeed.Add(new ActivityEntry
        {
            Channel = channel,
            Text = text,
            Accent = accent,
            Timestamp = FormatTimestamp(timestamp),
        });

        while (ChatFeed.Count > 200)
        {
            ChatFeed.RemoveAt(0);
        }

        OnPropertyChanged(nameof(ChatEmptyVisibility));
        OnPropertyChanged(nameof(ChatHintText));
    }

    private static string FormatTimestamp(string? timestamp)
    {
        if (!string.IsNullOrWhiteSpace(timestamp) &&
            DateTimeOffset.TryParse(timestamp, CultureInfo.InvariantCulture, DateTimeStyles.AssumeUniversal, out DateTimeOffset parsed))
        {
            return parsed.ToLocalTime().ToString("HH:mm:ss", CultureInfo.InvariantCulture);
        }

        return DateTime.Now.ToString("HH:mm:ss", CultureInfo.InvariantCulture);
    }

    private static void CopyTextToClipboard(string? text)
    {
        if (string.IsNullOrWhiteSpace(text))
        {
            return;
        }

        DataPackage package = new();
        package.SetText(text);
        Clipboard.SetContent(package);
    }

    private static string NormalizeName(string? value)
        => string.IsNullOrWhiteSpace(value) ? "Jogador" : value.Trim();

    private static string? NullIfWhitespace(string? value)
        => string.IsNullOrWhiteSpace(value) ? null : value.Trim();

    private static string FormatSeatIndex(int seatIndex)
        => seatIndex < 0 ? "-" : (seatIndex + 1).ToString(CultureInfo.InvariantCulture);

    private static void NormalizeBundle(SnapshotBundle bundle)
    {
        bundle.Versions ??= new CoreVersions();
        bundle.Ui ??= new UIStateSnapshot();
        bundle.Ui.LobbySlots ??= [];
        bundle.Ui.Actions ??= new ActionSnapshot();
        bundle.Connection ??= new ConnectionSnapshot();
        bundle.Diagnostics ??= new DiagnosticsSnapshot();
        bundle.Lobby ??= new LobbySnapshot();
        bundle.Lobby.Slots ??= [];
        bundle.Lobby.ConnectedSeats ??= [];
        if (bundle.Connection.Network is not null)
        {
            bundle.Connection.Network.SupportedProtocolVersions ??= [];
            bundle.Connection.Network.SeatProtocolVersions ??= [];
        }

        if (bundle.Match is null)
        {
            bundle.Diagnostics.EventLog ??= [];
            return;
        }

        bundle.Match.Players ??= [];
        bundle.Match.Logs ??= [];
        bundle.Match.LastTrickCards ??= [];
        bundle.Match.TrickPiles ??= [];
        bundle.Match.MatchPoints ??= [];
        bundle.Match.CurrentHand ??= new HandState();
        bundle.Match.CurrentHand.RoundCards ??= [];
        bundle.Match.CurrentHand.TrickResults ??= [];
        bundle.Match.CurrentHand.TrickWins ??= [];
        foreach (PlayerState player in bundle.Match.Players)
        {
            player.Hand ??= [];
        }

        bundle.Diagnostics.EventLog ??= [];
    }

    private int FindLocalHandCardIndex(CardState? card)
    {
        if (card is null || BottomSeat.HandCards.Count == 0)
        {
            return -1;
        }

        for (int i = 0; i < BottomSeat.HandCards.Count; i++)
        {
            var c = BottomSeat.HandCards[i];
            if (c.Card is not null && ReferenceEquals(c.Card, card))
            {
                return i;
            }
        }

        for (int i = 0; i < BottomSeat.HandCards.Count; i++)
        {
            var c = BottomSeat.HandCards[i];
            if (c.Card is not null && c.Card.Rank == card.Rank && c.Card.Suit == card.Suit)
            {
                return i;
            }
        }

        return -1;
    }
}

public sealed class MatchScorePipViewModel
{
    public string FillHex { get; init; } = "#26FFFFFF";
    public Thickness PipMargin { get; init; } = new(0, 0, 2, 0);
}
