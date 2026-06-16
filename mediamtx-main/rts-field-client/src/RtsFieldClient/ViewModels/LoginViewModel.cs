using RtsFieldClient.Infrastructure;
using RtsFieldClient.Models;
using RtsFieldClient.Services;

namespace RtsFieldClient.ViewModels;

public sealed class LoginViewModel : ObservableObject
{
    private readonly AppServices _services;
    private string _email = "";
    private bool _offlineMode;
    private bool _busy;
    private string? _errorMessage;

    public event Action<Session>? LoggedIn;

    public LoginViewModel(AppServices services)
    {
        _services = services;
        _offlineMode = services.Config.Api.AllowOfflineMode;
        LoginCommand = new AsyncRelayCommand(LoginAsync, () => !Busy);
    }

    public string Email
    {
        get => _email;
        set => SetProperty(ref _email, value);
    }

    /// <summary>Set from code-behind (PasswordBox is not bindable).</summary>
    public string Password { get; set; } = "";

    public bool OfflineMode
    {
        get => _offlineMode;
        set => SetProperty(ref _offlineMode, value);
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

    public string ServerLabel => $"API : {_services.Config.Api.BaseUrl}";

    public AsyncRelayCommand LoginCommand { get; }

    private async Task LoginAsync()
    {
        ErrorMessage = null;
        Busy = true;
        try
        {
            var result = await _services.Api.LoginAsync(Email.Trim(), Password, OfflineMode, CancellationToken.None);
            if (!result.Success || result.Session is null)
            {
                ErrorMessage = result.Error ?? "Échec de la connexion.";
                return;
            }
            LoggedIn?.Invoke(result.Session);
        }
        finally
        {
            Busy = false;
        }
    }
}
