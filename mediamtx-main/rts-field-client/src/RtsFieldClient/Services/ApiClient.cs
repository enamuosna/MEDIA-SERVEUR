using System.Net.Http;
using System.Net.Http.Json;
using RtsFieldClient.Models;

namespace RtsFieldClient.Services;

public sealed class LoginResult
{
    public bool Success { get; private init; }
    public string? Error { get; private init; }
    public Session? Session { get; private init; }

    public static LoginResult Ok(Session session) => new() { Success = true, Session = session };
    public static LoginResult Fail(string error) => new() { Success = false, Error = error };
}

/// <summary>
/// Talks to the Go control API to authenticate a reporter and obtain a session
/// token + unique Stream ID. When the API is unreachable (or demo mode is on)
/// it falls back to a locally-derived Stream ID so the client can publish
/// straight to MediaMTX during development.
/// </summary>
public sealed class ApiClient
{
    private readonly AppConfig _cfg;
    private HttpClient _http;

    public ApiClient(AppConfig cfg)
    {
        _cfg = cfg;
        _http = Build(cfg.Api.BaseUrl);
    }

    private static HttpClient Build(string baseUrl)
    {
        var http = new HttpClient { Timeout = TimeSpan.FromSeconds(8) };
        if (Uri.TryCreate(baseUrl, UriKind.Absolute, out var baseUri))
            http.BaseAddress = baseUri;
        return http;
    }

    /// <summary>Point the client at a different server (rebuilds the HttpClient,
    /// so the base address can change after earlier requests).</summary>
    public void Configure(string baseUrl)
    {
        var old = _http;
        _http = Build(baseUrl);
        old.Dispose();
    }

    /// <summary>True if the control API answers /healthz (5 s budget). Used by the
    /// "connect to server" screen before login.</summary>
    public async Task<bool> IsServerReachableAsync(CancellationToken ct)
    {
        if (_http.BaseAddress is null) return false;
        try
        {
            using var cts = CancellationTokenSource.CreateLinkedTokenSource(ct);
            cts.CancelAfter(TimeSpan.FromSeconds(5));
            using var resp = await _http.GetAsync("/healthz", cts.Token);
            return resp.IsSuccessStatusCode;
        }
        catch
        {
            return false;
        }
    }

    private sealed record LoginRequest(string email, string password);

    private sealed class LoginResponse
    {
        public string? token { get; set; }
        public string? streamId { get; set; }
        public string? streamKey { get; set; }
    }

    public async Task<LoginResult> LoginAsync(string email, string password, bool offline, CancellationToken ct)
    {
        if (string.IsNullOrWhiteSpace(email) || string.IsNullOrWhiteSpace(password))
            return LoginResult.Fail("Renseignez votre email et votre mot de passe.");

        if (offline || _http.BaseAddress is null)
            return LoginResult.Ok(BuildOfflineSession(email));

        try
        {
            var resp = await _http.PostAsJsonAsync("/auth/login", new LoginRequest(email, password), ct);
            if (!resp.IsSuccessStatusCode)
                return LoginResult.Fail($"Connexion refusée (HTTP {(int)resp.StatusCode}).");

            var body = await resp.Content.ReadFromJsonAsync<LoginResponse>(cancellationToken: ct);
            if (body?.token is null || string.IsNullOrWhiteSpace(body.streamId))
                return LoginResult.Fail("Réponse du serveur invalide.");

            return LoginResult.Ok(new Session
            {
                Email = email,
                Token = body.token,
                StreamId = body.streamId!,
                StreamKey = body.streamKey ?? "",
                Offline = false
            });
        }
        catch (Exception ex) when (ex is HttpRequestException or TaskCanceledException)
        {
            if (_cfg.Api.AllowOfflineMode)
                return LoginResult.Ok(BuildOfflineSession(email));
            return LoginResult.Fail("Serveur d'authentification injoignable. Activez le mode démo ou vérifiez l'API.");
        }
    }

    private static Session BuildOfflineSession(string email)
    {
        var local = email.Split('@').FirstOrDefault() ?? "reporter";
        var slug = new string(local.Where(char.IsLetterOrDigit).ToArray()).ToLowerInvariant();
        if (slug.Length == 0)
            slug = "reporter";

        return new Session
        {
            Email = email,
            Token = "offline",
            StreamId = slug,
            Offline = true
        };
    }
}
