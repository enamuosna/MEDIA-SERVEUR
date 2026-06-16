using System.Collections.ObjectModel;
using System.IO;
using System.Threading;
using System.Windows.Media;
using System.Windows.Media.Imaging;
using System.Windows.Threading;
using Microsoft.Win32;
using RtsFieldClient.Infrastructure;
using RtsFieldClient.Models;
using RtsFieldClient.Services;

namespace RtsFieldClient.ViewModels;

public sealed class MainViewModel : ObservableObject, IDisposable
{
    private readonly AppServices _services;
    private readonly Session _session;
    private readonly Dispatcher _ui;

    private PreviewService? _preview;
    private StreamingEngine? _engine;

    private CaptureDevice? _selectedVideoDevice;
    private CaptureDevice? _selectedAudioDevice;
    private SourceOption _selectedSource = null!;
    private string? _selectedDeckLink;
    private string _networkUrl = "";
    private SourceSpec? _activeSource;
    private StreamProfile _selectedProfile = StreamProfile.Defaults[1];
    private string _encoder = "libx264";
    private string _encoderName = "Détection…";
    private ImageSource? _previewImage;
    private ConnectionState _state = ConnectionState.Idle;
    private bool _isPreviewing;
    private string _statusMessage = "Prêt.";

    private string _bitrateText = "—";
    private string _fpsText = "—";
    private string _dropText = "—";
    private string _elapsedText = "00:00:00";
    private string _speedText = "—";

    // streaming supervision: auto-reconnect + adaptive quality
    private bool _wantLive;
    private int _reconnectAttempts;
    private int _effectiveProfileIndex;
    private bool _restarting;
    private CancellationTokenSource? _superviseCts;
    private bool _adaptiveQuality = true;
    private int _healthyStreak;
    private int _struggleStreak;
    private long _lastDrops;
    private DateTime _lastAdaptation = DateTime.MinValue;

    public MainViewModel(AppServices services, Session session)
    {
        _services = services;
        _session = session;
        _ui = Dispatcher.CurrentDispatcher;

        VideoDevices = new ObservableCollection<CaptureDevice>();
        AudioDevices = new ObservableCollection<CaptureDevice>();
        Profiles = new ObservableCollection<StreamProfile>(StreamProfile.Defaults);
        SourceOptions = new ObservableCollection<SourceOption>(new[]
        {
            new SourceOption(SourceKind.DirectShow, "Caméra / acquisition (USB · DirectShow)"),
            new SourceOption(SourceKind.DeckLink, "Carte SDI/HDMI (Blackmagic DeckLink)"),
            new SourceOption(SourceKind.Network, "Source réseau (SRT · RTSP · RTMP)"),
        });
        DeckLinkDevices = new ObservableCollection<string>();
        _selectedSource = SourceOptions[0];

        RefreshDevicesCommand = new AsyncRelayCommand(RefreshDevicesAsync, () => FfmpegAvailable && !IsStreaming);
        TogglePreviewCommand = new RelayCommand(TogglePreview, () => CanPreview);
        GoLiveCommand = new RelayCommand(GoLive, () => CanGoLive);
        StopCommand = new RelayCommand(StopStreaming, () => IsStreaming);
        LocateFfmpegCommand = new RelayCommand(LocateFfmpeg);
        LogoutCommand = new RelayCommand(Logout);

        if (FfmpegAvailable)
            _ = InitializeAsync();
        else
            StatusMessage = "ffmpeg introuvable. Cliquez sur « Localiser ffmpeg… ».";
    }

    // ---- Collections / selections -------------------------------------------------

    public ObservableCollection<CaptureDevice> VideoDevices { get; }
    public ObservableCollection<CaptureDevice> AudioDevices { get; }
    public ObservableCollection<StreamProfile> Profiles { get; }
    public ObservableCollection<SourceOption> SourceOptions { get; }
    public ObservableCollection<string> DeckLinkDevices { get; }

    public SourceOption SelectedSource
    {
        get => _selectedSource;
        set
        {
            if (SetProperty(ref _selectedSource, value))
            {
                OnPropertyChanged(nameof(IsDirectShow));
                OnPropertyChanged(nameof(IsDeckLink));
                OnPropertyChanged(nameof(IsNetwork));
                RaiseCommandStates();
            }
        }
    }

    public bool IsDirectShow => _selectedSource?.Kind == SourceKind.DirectShow;
    public bool IsDeckLink => _selectedSource?.Kind == SourceKind.DeckLink;
    public bool IsNetwork => _selectedSource?.Kind == SourceKind.Network;

    public string? SelectedDeckLink
    {
        get => _selectedDeckLink;
        set { if (SetProperty(ref _selectedDeckLink, value)) RaiseCommandStates(); }
    }

    public string NetworkUrl
    {
        get => _networkUrl;
        set { if (SetProperty(ref _networkUrl, value)) RaiseCommandStates(); }
    }

    public CaptureDevice? SelectedVideoDevice
    {
        get => _selectedVideoDevice;
        set { if (SetProperty(ref _selectedVideoDevice, value)) RaiseCommandStates(); }
    }

    public CaptureDevice? SelectedAudioDevice
    {
        get => _selectedAudioDevice;
        set => SetProperty(ref _selectedAudioDevice, value);
    }

    public StreamProfile SelectedProfile
    {
        get => _selectedProfile;
        set => SetProperty(ref _selectedProfile, value);
    }

    // ---- Status / identity --------------------------------------------------------

    public string ReporterText => _session.Offline
        ? $"{_session.Email}  ·  mode démo"
        : _session.Email;

    public string StreamTargetText =>
        $"srt://{_services.Config.Media.SrtHost}:{_services.Config.Media.SrtPort}  ·  /{_session.StreamId}";

    public string PlaybackHint =>
        $"Lecture : http://localhost:8889/{_session.StreamId} (WebRTC) · http://localhost:8888/{_session.StreamId}/ (HLS)";

    public string EncoderName
    {
        get => _encoderName;
        private set => SetProperty(ref _encoderName, value);
    }

    public bool FfmpegAvailable => _services.FfmpegAvailable;

    public bool ShowFfmpegWarning => !_services.FfmpegAvailable;

    public string StatusMessage
    {
        get => _statusMessage;
        private set => SetProperty(ref _statusMessage, value);
    }

    /// <summary>When on, quality steps down on a weak link and back up when stable.</summary>
    public bool AdaptiveQuality
    {
        get => _adaptiveQuality;
        set => SetProperty(ref _adaptiveQuality, value);
    }

    /// <summary>The profile actually being emitted (may differ from the chosen ceiling).</summary>
    public string EffectiveProfileText => !IsStreaming
        ? "—"
        : _effectiveProfileIndex == CeilingIndex()
            ? Profiles[_effectiveProfileIndex].Label
            : Profiles[_effectiveProfileIndex].Label + "  (adaptée)";

    // ---- Connection state / health ------------------------------------------------

    public ConnectionState State
    {
        get => _state;
        private set
        {
            if (SetProperty(ref _state, value))
            {
                OnPropertyChanged(nameof(StateText));
                OnPropertyChanged(nameof(StateBrush));
                OnPropertyChanged(nameof(IsStreaming));
                OnPropertyChanged(nameof(IsLive));
                OnPropertyChanged(nameof(EffectiveProfileText));
                RaiseCommandStates();
            }
        }
    }

    public bool IsStreaming => State is ConnectionState.Connecting or ConnectionState.Reconnecting or ConnectionState.Live;
    public bool IsLive => State == ConnectionState.Live;

    public string StateText => State switch
    {
        ConnectionState.Idle => "HORS LIGNE",
        ConnectionState.Connecting => "CONNEXION…",
        ConnectionState.Reconnecting => "RECONNEXION…",
        ConnectionState.Live => "● EN DIRECT",
        ConnectionState.Error => "ERREUR",
        _ => "—"
    };

    public Brush StateBrush => State switch
    {
        ConnectionState.Idle => Brushes.Gray,
        ConnectionState.Connecting => Brushes.Orange,
        ConnectionState.Reconnecting => Brushes.Orange,
        ConnectionState.Live => Brushes.LimeGreen,
        ConnectionState.Error => Brushes.OrangeRed,
        _ => Brushes.Gray
    };

    public ImageSource? PreviewImage
    {
        get => _previewImage;
        private set => SetProperty(ref _previewImage, value);
    }

    public bool IsPreviewing
    {
        get => _isPreviewing;
        private set { if (SetProperty(ref _isPreviewing, value)) OnPropertyChanged(nameof(PreviewButtonText)); }
    }

    public string PreviewButtonText => IsPreviewing ? "Arrêter l'aperçu" : "Aperçu caméra";

    public string BitrateText { get => _bitrateText; private set => SetProperty(ref _bitrateText, value); }
    public string FpsText { get => _fpsText; private set => SetProperty(ref _fpsText, value); }
    public string DropText { get => _dropText; private set => SetProperty(ref _dropText, value); }
    public string ElapsedText { get => _elapsedText; private set => SetProperty(ref _elapsedText, value); }
    public string SpeedText { get => _speedText; private set => SetProperty(ref _speedText, value); }

    // ---- Commands -----------------------------------------------------------------

    public AsyncRelayCommand RefreshDevicesCommand { get; }
    public RelayCommand TogglePreviewCommand { get; }
    public RelayCommand GoLiveCommand { get; }
    public RelayCommand StopCommand { get; }
    public RelayCommand LocateFfmpegCommand { get; }
    public RelayCommand LogoutCommand { get; }

    private bool CanPreview => FfmpegAvailable && BuildSourceSpec() is not null && !IsStreaming;
    private bool CanGoLive => FfmpegAvailable && BuildSourceSpec() is not null && !IsStreaming;

    // Resolves the current UI selection into a concrete capture source, or null
    // when the selection is incomplete.
    private SourceSpec? BuildSourceSpec() => _selectedSource?.Kind switch
    {
        SourceKind.DirectShow => SelectedVideoDevice is null
            ? null
            : new SourceSpec
            {
                Kind = SourceKind.DirectShow,
                Primary = SelectedVideoDevice.Name,
                AudioDevice = SelectedAudioDevice?.Name,
                HasAudio = SelectedAudioDevice is not null
            },
        SourceKind.DeckLink => string.IsNullOrWhiteSpace(SelectedDeckLink)
            ? null
            : new SourceSpec { Kind = SourceKind.DeckLink, Primary = SelectedDeckLink!, HasAudio = true },
        SourceKind.Network => string.IsNullOrWhiteSpace(NetworkUrl)
            ? null
            : new SourceSpec { Kind = SourceKind.Network, Primary = NetworkUrl.Trim(), HasAudio = true },
        _ => null
    };

    private async Task InitializeAsync()
    {
        await RefreshDevicesAsync();
        await DetectEncoderAsync();
    }

    private async Task DetectEncoderAsync()
    {
        try
        {
            var detector = new EncoderDetector(_services.FfmpegPath!);
            _encoder = await detector.DetectBestH264Async();
            EncoderName = EncoderDetector.HumanName(_encoder);
        }
        catch
        {
            _encoder = "libx264";
            EncoderName = EncoderDetector.HumanName(_encoder);
        }
    }

    private async Task RefreshDevicesAsync()
    {
        if (!FfmpegAvailable)
            return;

        StatusMessage = "Recherche des périphériques…";
        try
        {
            var enumerator = new DeviceEnumerator(_services.FfmpegPath!);
            var devices = await enumerator.ListAsync();

            VideoDevices.Clear();
            AudioDevices.Clear();
            foreach (var d in devices.Where(d => d.Kind == DeviceKind.Video))
                VideoDevices.Add(d);
            foreach (var d in devices.Where(d => d.Kind == DeviceKind.Audio))
                AudioDevices.Add(d);

            SelectedVideoDevice = VideoDevices.FirstOrDefault();
            SelectedAudioDevice = AudioDevices.FirstOrDefault();

            var deckLinks = await enumerator.ListDeckLinkAsync();
            DeckLinkDevices.Clear();
            foreach (var d in deckLinks)
                DeckLinkDevices.Add(d);
            SelectedDeckLink = DeckLinkDevices.FirstOrDefault();

            var sdi = DeckLinkDevices.Count > 0 ? $", {DeckLinkDevices.Count} carte(s) SDI" : "";
            StatusMessage = VideoDevices.Count == 0 && DeckLinkDevices.Count == 0
                ? "Aucune caméra locale. Utilisez une carte SDI ou une source réseau (SRT/RTSP)."
                : $"{VideoDevices.Count} caméra(s), {AudioDevices.Count} micro(s){sdi} détecté(s).";
        }
        catch (Exception ex)
        {
            StatusMessage = $"Échec de l'énumération : {ex.Message}";
        }
    }

    private void TogglePreview()
    {
        if (IsPreviewing)
        {
            StopPreview();
            return;
        }

        var source = BuildSourceSpec();
        if (source is null)
            return;

        _preview = new PreviewService(_services.FfmpegPath!);
        _preview.FrameReady += OnPreviewFrame;
        _preview.Failed += OnPreviewFailed;
        _preview.Start(source);
        IsPreviewing = true;
        StatusMessage = IsNetwork
            ? "Aperçu du flux réseau…"
            : "Aperçu en cours — cadrez votre image.";
        RaiseCommandStates();
    }

    private void StopPreview()
    {
        if (_preview is not null)
        {
            _preview.FrameReady -= OnPreviewFrame;
            _preview.Failed -= OnPreviewFailed;
            _preview.Dispose();
            _preview = null;
        }
        IsPreviewing = false;
        if (!IsStreaming)
            PreviewImage = null;
        RaiseCommandStates();
    }

    private void OnPreviewFrame(byte[] jpeg) => PushFrame(jpeg);

    private void OnPreviewFailed(string error) =>
        _ui.BeginInvoke(() => StatusMessage = $"Aperçu impossible : {Shorten(error)}");

    private void GoLive()
    {
        var source = BuildSourceSpec();
        if (source is null)
            return;
        _activeSource = source;

        StopPreview();
        _wantLive = true;
        _reconnectAttempts = 0;
        SetEffectiveIndex(CeilingIndex());
        ResetAdaptive();
        _superviseCts?.Cancel();
        _superviseCts = new CancellationTokenSource();
        StatusMessage = $"Connexion à {_services.Config.Media.SrtHost}…";
        StartStreaming();
    }

    // Builds and starts a streaming engine for the current effective profile.
    private void StartStreaming()
    {
        if (_activeSource is null)
            return;

        // With a Stream Key, publish as publish:<path>:<user>:<pass> so the
        // MediaMTX webhook can validate it; otherwise (demo / no API) just the path.
        var creds = string.IsNullOrEmpty(_session.StreamKey)
            ? ""
            : $":{_session.StreamId}:{_session.StreamKey}";
        var srtUrl =
            $"srt://{_services.Config.Media.SrtHost}:{_services.Config.Media.SrtPort}" +
            $"?streamid=publish:{_session.StreamId}{creds}&pkt_size=1316&latency=200";

        var engine = new StreamingEngine(_services.FfmpegPath!);
        engine.FrameReady += OnPreviewFrame;
        engine.HealthUpdated += OnHealthUpdated;
        engine.StateChanged += OnStateChanged;
        _engine = engine;

        engine.Start(new StreamRequest
        {
            Source = _activeSource,
            Profile = Profiles[_effectiveProfileIndex],
            Encoder = _encoder,
            SrtUrl = srtUrl
        });
    }

    private async void StopStreaming()
    {
        _wantLive = false;
        _superviseCts?.Cancel();
        var engine = DetachEngine();
        State = ConnectionState.Idle;
        SetEffectiveIndex(CeilingIndex());
        PreviewImage = null;
        ResetHealth();
        StatusMessage = "Direct arrêté.";
        if (engine is not null)
            await Task.Run(engine.Dispose);
    }

    // Unsubscribes and detaches the current engine without disposing it.
    private StreamingEngine? DetachEngine()
    {
        var engine = _engine;
        _engine = null;
        if (engine is not null)
        {
            engine.FrameReady -= OnPreviewFrame;
            engine.HealthUpdated -= OnHealthUpdated;
            engine.StateChanged -= OnStateChanged;
        }
        return engine;
    }

    private void OnHealthUpdated(StreamHealth h) => _ui.BeginInvoke(() =>
    {
        BitrateText = $"{h.BitrateKbps:0} kb/s";
        FpsText = $"{h.Fps:0} fps";
        DropText = h.DroppedFrames.ToString();
        ElapsedText = h.Elapsed.ToString(@"hh\:mm\:ss");
        SpeedText = $"{h.Speed:0.00}x";

        if (_adaptiveQuality && State == ConnectionState.Live)
            EvaluateAdaptation(h);
    });

    private void OnStateChanged(ConnectionState state, string? message) => _ui.BeginInvoke(() =>
    {
        switch (state)
        {
            case ConnectionState.Connecting:
                if (State != ConnectionState.Reconnecting)
                    State = ConnectionState.Connecting;
                break;

            case ConnectionState.Live:
                _reconnectAttempts = 0;
                State = ConnectionState.Live;
                StatusMessage = _effectiveProfileIndex == CeilingIndex()
                    ? "EN DIRECT — flux envoyé."
                    : $"EN DIRECT — {Profiles[_effectiveProfileIndex].Label} (qualité adaptée au réseau).";
                break;

            case ConnectionState.Error:
                DetachEngine()?.Dispose(); // the ffmpeg process has already exited: cheap
                if (_wantLive)
                {
                    ScheduleReconnect();
                }
                else
                {
                    State = ConnectionState.Error;
                    var hint = _session.Offline
                        ? " — En mode démo, aucune clé de flux n'est envoyée. Reconnectez-vous avec un compte (décochez « mode démo »)."
                        : "";
                    StatusMessage = $"Erreur : {Shorten(message ?? "flux interrompu")}{hint}";
                    PreviewImage = null;
                    ResetHealth();
                }
                break;

            // Idle is a transient stop emitted by the engine during a restart — ignore.
        }
    });

    // ---- Auto-reconnect -----------------------------------------------------------

    private void ScheduleReconnect()
    {
        _reconnectAttempts++;
        State = ConnectionState.Reconnecting;
        PreviewImage = null;
        ResetHealth();

        // After a couple of failures, drop quality to give a weak link a chance.
        if (_adaptiveQuality && _reconnectAttempts >= 2 && _effectiveProfileIndex < LastIndex())
            SetEffectiveIndex(_effectiveProfileIndex + 1);

        var delayMs = Math.Min(2000 * _reconnectAttempts, 10000);
        StatusMessage = $"Connexion perdue — reconnexion dans {delayMs / 1000}s (tentative {_reconnectAttempts})…";

        var ct = _superviseCts?.Token ?? CancellationToken.None;
        _ = Task.Run(async () =>
        {
            try { await Task.Delay(delayMs, ct); }
            catch { return; }
            _ = _ui.BeginInvoke(() =>
            {
                if (_wantLive && !ct.IsCancellationRequested)
                {
                    StatusMessage = $"Reconnexion… (tentative {_reconnectAttempts})";
                    StartStreaming();
                }
            });
        }, ct);
    }

    // ---- Adaptive quality ---------------------------------------------------------

    private void ResetAdaptive()
    {
        _healthyStreak = 0;
        _struggleStreak = 0;
        _lastDrops = 0;
        _lastAdaptation = DateTime.UtcNow;
    }

    private void EvaluateAdaptation(StreamHealth h)
    {
        if (_restarting)
            return;

        var newDrops = Math.Max(0, h.DroppedFrames - _lastDrops);
        _lastDrops = h.DroppedFrames;

        var struggling = (h.Speed > 0 && h.Speed < 0.90) || newDrops > 4;
        var healthy = h.Speed >= 0.98 && newDrops == 0;

        if (struggling) { _struggleStreak++; _healthyStreak = 0; }
        else if (healthy) { _healthyStreak++; _struggleStreak = 0; }

        var sinceLast = DateTime.UtcNow - _lastAdaptation;

        // Step down quickly when the link can't keep up.
        if (_struggleStreak >= 4 && _effectiveProfileIndex < LastIndex() && sinceLast > TimeSpan.FromSeconds(8))
        {
            SetEffectiveIndex(_effectiveProfileIndex + 1);
            StatusMessage = $"Réseau faible — passage en {Profiles[_effectiveProfileIndex].Label}.";
            RestartForAdaptation();
            return;
        }

        // Step back up slowly toward the chosen ceiling when the link is stable.
        if (_healthyStreak >= 30 && _effectiveProfileIndex > CeilingIndex() && sinceLast > TimeSpan.FromSeconds(20))
        {
            SetEffectiveIndex(_effectiveProfileIndex - 1);
            StatusMessage = $"Connexion stable — remontée en {Profiles[_effectiveProfileIndex].Label}.";
            RestartForAdaptation();
        }
    }

    private async void RestartForAdaptation()
    {
        if (_restarting)
            return;
        _restarting = true;
        try
        {
            ResetAdaptive();
            var engine = DetachEngine();
            State = ConnectionState.Connecting;
            if (engine is not null)
                await Task.Run(engine.Dispose);
            if (_wantLive)
                StartStreaming();
        }
        finally
        {
            _restarting = false;
        }
    }

    private void LocateFfmpeg()
    {
        var dlg = new OpenFileDialog
        {
            Title = "Sélectionner ffmpeg.exe",
            Filter = "ffmpeg (ffmpeg.exe)|ffmpeg.exe|Exécutables (*.exe)|*.exe"
        };
        if (dlg.ShowDialog() == true && File.Exists(dlg.FileName))
        {
            _services.SetFfmpegPath(dlg.FileName);
            OnPropertyChanged(nameof(FfmpegAvailable));
            OnPropertyChanged(nameof(ShowFfmpegWarning));
            RaiseCommandStates();
            _ = InitializeAsync();
        }
    }

    private void Logout()
    {
        Dispose();
        System.Windows.Application.Current.Shutdown();
    }

    // ---- Helpers ------------------------------------------------------------------

    private void PushFrame(byte[] jpeg)
    {
        BitmapImage? bmp = TryDecode(jpeg);
        if (bmp is null)
            return;
        _ui.BeginInvoke(() => PreviewImage = bmp);
    }

    private static BitmapImage? TryDecode(byte[] jpeg)
    {
        try
        {
            var bmp = new BitmapImage();
            using var ms = new MemoryStream(jpeg);
            bmp.BeginInit();
            bmp.CacheOption = BitmapCacheOption.OnLoad;
            bmp.StreamSource = ms;
            bmp.EndInit();
            bmp.Freeze();
            return bmp;
        }
        catch
        {
            return null;
        }
    }

    private void ResetHealth()
    {
        BitrateText = "—";
        FpsText = "—";
        DropText = "—";
        ElapsedText = "00:00:00";
        SpeedText = "—";
    }

    private void RaiseCommandStates() =>
        System.Windows.Input.CommandManager.InvalidateRequerySuggested();

    // Index of the user-chosen profile in Profiles (the adaptation ceiling).
    private int CeilingIndex()
    {
        var i = Profiles.IndexOf(SelectedProfile);
        return i < 0 ? 1 : i;
    }

    private int LastIndex() => Profiles.Count - 1;

    private void SetEffectiveIndex(int index)
    {
        _effectiveProfileIndex = Math.Clamp(index, 0, LastIndex());
        OnPropertyChanged(nameof(EffectiveProfileText));
    }

    private static string Shorten(string s)
    {
        s = s.Replace("\r", " ").Replace("\n", " ").Trim();
        return s.Length > 160 ? s[..160] + "…" : s;
    }

    public void Dispose()
    {
        _wantLive = false;
        _superviseCts?.Cancel();
        StopPreview();
        DetachEngine()?.Dispose();
    }
}
