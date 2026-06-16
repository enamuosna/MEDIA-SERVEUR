namespace RtsFieldClient.Services;

/// <summary>
/// Minimal composition root. Holds the configuration, the resolved ffmpeg path
/// and the API client shared across the application.
/// </summary>
public sealed class AppServices
{
    public AppConfig Config { get; }
    public string? FfmpegPath { get; private set; }
    public ApiClient Api { get; }

    public AppServices()
    {
        Config = AppConfig.Load();
        FfmpegPath = FfmpegLocator.Resolve(Config.Ffmpeg.Path);
        Api = new ApiClient(Config);
    }

    public bool FfmpegAvailable => !string.IsNullOrEmpty(FfmpegPath);

    public void SetFfmpegPath(string path) => FfmpegPath = path;
}
