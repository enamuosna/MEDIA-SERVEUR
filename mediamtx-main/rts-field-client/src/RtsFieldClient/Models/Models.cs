namespace RtsFieldClient.Models;

public enum DeviceKind
{
    Video,
    Audio
}

/// <summary>A capture device reported by ffmpeg/dshow.</summary>
public sealed class CaptureDevice
{
    public string Name { get; init; } = "";
    public DeviceKind Kind { get; init; }
    public override string ToString() => Name;
}

/// <summary>
/// A broadcast quality preset. <paramref name="Fps"/> is the frame rate; for an
/// interlaced preset that means frames/s (fields/s = 2×Fps, e.g. 1080i50 = 25 frames).
/// </summary>
public sealed record StreamProfile(string Label, int Width, int Height, int Fps, int BitrateKbps, bool Interlaced = false)
{
    public override string ToString() => Label;

    public static IReadOnlyList<StreamProfile> Defaults { get; } = new[]
    {
        new StreamProfile("1080p · 50 fps · 12 Mbps (fluide)", 1920, 1080, 50, 12000),
        new StreamProfile("1080p · 30 fps · 10 Mbps (haute qualité)", 1920, 1080, 30, 10000),
        new StreamProfile("1080p · 30 fps · 6 Mbps", 1920, 1080, 30, 6000),
        new StreamProfile("720p · 30 fps · 3 Mbps", 1280, 720, 30, 3000),
        new StreamProfile("720p · 25 fps · 2,5 Mbps", 1280, 720, 25, 2500),
        new StreamProfile("480p · 30 fps · 1,2 Mbps (4G faible)", 854, 480, 30, 1200),
        // Broadcast interlaced master (1080i50, 50 fields/s). Interlaced H.264 is
        // field-coded — only libx264 (CPU) can produce it; GPU encoders cannot.
        new StreamProfile("1080i · 50 · Full HD (broadcast)", 1920, 1080, 25, 8000, Interlaced: true),
    };
}

public enum ConnectionState
{
    Idle,
    Connecting,
    Reconnecting,
    Live,
    Error
}

/// <summary>Live health metrics parsed from the encoder.</summary>
public sealed class StreamHealth
{
    public double BitrateKbps { get; set; }
    public double Fps { get; set; }
    public long Frames { get; set; }
    public long DroppedFrames { get; set; }
    public double Speed { get; set; }
    public TimeSpan Elapsed { get; set; }
}

/// <summary>Where the video/audio comes from. A field unit is not limited to a webcam.</summary>
public enum SourceKind
{
    /// <summary>USB webcam or HDMI/SDI capture card exposed as DirectShow.</summary>
    DirectShow,

    /// <summary>Blackmagic DeckLink SDI/HDMI card (professional cameras).</summary>
    DeckLink,

    /// <summary>Incoming network feed (SRT / RTSP / RTMP / HLS) to re-broadcast.</summary>
    Network
}

/// <summary>A selectable source type (for the UI combo).</summary>
public sealed record SourceOption(SourceKind Kind, string Label)
{
    public override string ToString() => Label;
}

/// <summary>A fully-specified capture source resolved from the UI selection.</summary>
public sealed class SourceSpec
{
    public SourceKind Kind { get; init; }

    /// <summary>DirectShow video name, DeckLink device name, or the network URL.</summary>
    public string Primary { get; init; } = "";

    /// <summary>DirectShow audio device name (DirectShow only).</summary>
    public string? AudioDevice { get; init; }

    public bool HasAudio { get; init; }
}

/// <summary>An authenticated reporter session.</summary>
public sealed class Session
{
    public string Email { get; init; } = "";
    public string Token { get; init; } = "";
    public string StreamId { get; init; } = "";
    public string StreamKey { get; init; } = "";
    public bool Offline { get; init; }
}
