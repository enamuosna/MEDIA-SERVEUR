using RtsFieldClient.Infrastructure;
using RtsFieldClient.Services;

namespace RtsFieldClient.ViewModels;

/// <summary>
/// First screen: the reporter enters the remote server's IP/host and port. We
/// check the control API is reachable (/healthz) before opening the login form,
/// so a portable client can be pointed at any RTS server on the network.
/// </summary>
public sealed class ServerConnectViewModel : ObservableObject
{
    private readonly AppServices _services;
    private string _host;
    private string _port;
    private bool _busy;
    private string? _errorMessage;

    public event Action? Connected;

    public ServerConnectViewModel(AppServices services)
    {
        _services = services;
        var (host, port) = services.Config.CurrentServer();
        _host = host;
        _port = port > 0 ? port.ToString() : "8081";
        ConnectCommand = new AsyncRelayCommand(ConnectAsync, () => !Busy);
    }

    public string Host
    {
        get => _host;
        set => SetProperty(ref _host, value);
    }

    public string Port
    {
        get => _port;
        set => SetProperty(ref _port, value);
    }

    public bool Busy
    {
        get => _busy;
        set => SetProperty(ref _busy, value);
    }

    public string? ErrorMessage
    {
        get => _errorMessage;
        set
        {
            if (SetProperty(ref _errorMessage, value))
                OnPropertyChanged(nameof(HasError));
        }
    }

    public bool HasError => !string.IsNullOrWhiteSpace(_errorMessage);

    public AsyncRelayCommand ConnectCommand { get; }

    private async Task ConnectAsync()
    {
        ErrorMessage = null;

        var host = (Host ?? "").Trim();
        var portText = (Port ?? "").Trim();
        if (string.IsNullOrWhiteSpace(host))
        {
            ErrorMessage = "Indiquez l'adresse IP (ou le nom) du serveur.";
            return;
        }

        // Accept a pasted full URL like "http://192.168.1.31:8081" too.
        if (Uri.TryCreate(host, UriKind.Absolute, out var pasted) &&
            (pasted.Scheme == "http" || pasted.Scheme == "https"))
        {
            host = pasted.Host;
            if (pasted.Port > 0) portText = pasted.Port.ToString();
        }

        if (!int.TryParse(portText, out var port) || port <= 0 || port > 65535)
        {
            ErrorMessage = "Port invalide (ex. 8081).";
            return;
        }

        Busy = true;
        try
        {
            var baseUrl = $"http://{host}:{port}";
            _services.Config.ApplyServer(host, port);
            _services.Api.Configure(baseUrl);

            var reachable = await _services.Api.IsServerReachableAsync(CancellationToken.None);
            if (!reachable)
            {
                ErrorMessage = $"Serveur injoignable à {baseUrl}.\nVérifiez l'IP, le port et que vous êtes sur le même réseau.";
                return;
            }

            AppConfig.SaveConnection(host, port);
            Connected?.Invoke();
        }
        finally
        {
            Busy = false;
        }
    }
}
