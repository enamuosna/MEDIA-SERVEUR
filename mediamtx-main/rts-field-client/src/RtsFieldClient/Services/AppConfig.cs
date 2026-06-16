using System.IO;
using System.Text.Json;

namespace RtsFieldClient.Services;

public sealed class AppConfig
{
    public ApiOptions Api { get; set; } = new();
    public MediaOptions Media { get; set; } = new();
    public FfmpegOptions Ffmpeg { get; set; } = new();

    public sealed class ApiOptions
    {
        public string BaseUrl { get; set; } = "http://192.168.1.31:8081";
        public bool AllowOfflineMode { get; set; } = true;
    }

    public sealed class MediaOptions
    {
        public string SrtHost { get; set; } = "192.168.1.31";
        public int SrtPort { get; set; } = 8890;
    }

    public sealed class FfmpegOptions
    {
        public string Path { get; set; } = "";
    }

    private static readonly JsonSerializerOptions JsonOpts = new(JsonSerializerDefaults.Web)
    {
        ReadCommentHandling = JsonCommentHandling.Skip,
        AllowTrailingCommas = true
    };

    public static AppConfig Load()
    {
        var cfg = new AppConfig();
        try
        {
            var path = Path.Combine(AppContext.BaseDirectory, "appsettings.json");
            if (File.Exists(path))
                cfg = JsonSerializer.Deserialize<AppConfig>(File.ReadAllText(path), JsonOpts) ?? new AppConfig();
        }
        catch
        {
            // fall back to defaults on any parse error
        }

        // Overlay the last server the reporter connected to (entered at launch),
        // so the client remembers it between sessions.
        try
        {
            if (File.Exists(ConnectionPath))
            {
                var sc = JsonSerializer.Deserialize<ServerConnection>(File.ReadAllText(ConnectionPath), JsonOpts);
                if (sc is not null && !string.IsNullOrWhiteSpace(sc.Host) && sc.Port > 0)
                    cfg.ApplyServer(sc.Host, sc.Port);
            }
        }
        catch
        {
            // ignore a corrupt connection file
        }
        return cfg;
    }

    // --- Remote server selection (entered on the "connect to server" screen) ---

    public sealed class ServerConnection
    {
        public string Host { get; set; } = "";
        public int Port { get; set; }
    }

    private static string ConnectionPath => Path.Combine(
        Environment.GetFolderPath(Environment.SpecialFolder.ApplicationData),
        "RtsFieldClient", "connection.json");

    /// <summary>Point the config at a server: sets the API base URL and the SRT
    /// host (same machine) used to publish.</summary>
    public void ApplyServer(string host, int port)
    {
        Api.BaseUrl = $"http://{host}:{port}";
        Media.SrtHost = host;
    }

    /// <summary>Current server host/port parsed from the API base URL (to prefill
    /// the connect screen).</summary>
    public (string Host, int Port) CurrentServer()
    {
        if (Uri.TryCreate(Api.BaseUrl, UriKind.Absolute, out var u))
            return (u.Host, u.Port);
        return ("", 8081);
    }

    /// <summary>Remember the server for next launch.</summary>
    public static void SaveConnection(string host, int port)
    {
        try
        {
            var dir = Path.GetDirectoryName(ConnectionPath)!;
            Directory.CreateDirectory(dir);
            File.WriteAllText(ConnectionPath,
                JsonSerializer.Serialize(new ServerConnection { Host = host, Port = port }, JsonOpts));
        }
        catch
        {
            // best-effort persistence
        }
    }
}
