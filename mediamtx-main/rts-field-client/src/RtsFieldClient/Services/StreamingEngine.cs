using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.Text;
using System.Text.RegularExpressions;
using RtsFieldClient.Models;

namespace RtsFieldClient.Services;

public sealed class StreamRequest
{
    public required SourceSpec Source { get; init; }
    public required StreamProfile Profile { get; init; }
    public required string Encoder { get; init; }
    public required string SrtUrl { get; init; }
}

/// <summary>
/// Captures the selected devices, encodes to H.264/AAC (hardware when available)
/// and publishes the result to MediaMTX over SRT. A second, low-rate MJPEG output
/// keeps the UI preview alive while on air; encoder stats are parsed from stderr
/// and surfaced as <see cref="StreamHealth"/>.
/// </summary>
public sealed partial class StreamingEngine : IDisposable
{
    private readonly string _ffmpeg;
    private Process? _proc;
    private CancellationTokenSource? _cts;
    private readonly Stopwatch _clock = new();

    public event Action<byte[]>? FrameReady;
    public event Action<StreamHealth>? HealthUpdated;
    public event Action<ConnectionState, string?>? StateChanged;

    private string _lastError = "";

    public StreamingEngine(string ffmpeg) => _ffmpeg = ffmpeg;

    public bool IsRunning => _proc is { HasExited: false };

    public void Start(StreamRequest req)
    {
        Stop();
        _cts = new CancellationTokenSource();
        _lastError = "";

        var psi = new ProcessStartInfo(_ffmpeg)
        {
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            CreateNoWindow = true
        };
        foreach (var a in BuildArguments(req))
            psi.ArgumentList.Add(a);

        StateChanged?.Invoke(ConnectionState.Connecting, null);

        try
        {
            _proc = Process.Start(psi);
        }
        catch (Exception ex)
        {
            StateChanged?.Invoke(ConnectionState.Error, ex.Message);
            return;
        }

        if (_proc is null)
        {
            StateChanged?.Invoke(ConnectionState.Error, "Impossible de démarrer ffmpeg.");
            return;
        }

        _clock.Restart();
        var ct = _cts.Token;

        _ = Task.Run(() => MjpegStreamReader.ReadAsync(_proc.StandardOutput.BaseStream, f => FrameReady?.Invoke(f), ct), ct);
        _ = Task.Run(() => PumpStderrAsync(_proc.StandardError, ct), ct);
        _ = Task.Run(async () =>
        {
            try { await _proc.WaitForExitAsync(ct); } catch { return; }
            if (ct.IsCancellationRequested)
                return;
            _clock.Stop();
            var msg = string.IsNullOrWhiteSpace(_lastError) ? "Le flux s'est interrompu." : _lastError;
            StateChanged?.Invoke(ConnectionState.Error, msg);
        }, ct);
    }

    public void Stop()
    {
        try { _cts?.Cancel(); } catch { /* ignore */ }
        _clock.Stop();

        var p = _proc;
        _proc = null;
        if (p is not null)
        {
            try
            {
                if (!p.HasExited)
                {
                    // Ask ffmpeg to flush, then force if it lingers.
                    p.Kill(entireProcessTree: true);
                    p.WaitForExit(3000);
                }
            }
            catch { /* ignore */ }
            finally { p.Dispose(); }
        }

        _cts?.Dispose();
        _cts = null;

        // Only signal a stop if a process was actually running, so the internal
        // Stop() that Start() performs on a fresh engine doesn't emit a spurious
        // Idle (which would flicker the UI during reconnect/adaptation restarts).
        if (p is not null)
            StateChanged?.Invoke(ConnectionState.Idle, null);
    }

    public void Dispose() => Stop();

    private IEnumerable<string> BuildArguments(StreamRequest req)
    {
        var p = req.Profile;
        var hasAudio = req.Source.HasAudio;
        var bitrate = $"{p.BitrateKbps}k";
        var bufsize = $"{p.BitrateKbps * 2}k";
        var gop = (p.Fps * 2).ToString(CultureInfo.InvariantCulture);

        var args = new List<string> { "-hide_banner", "-loglevel", "info", "-stats" };
        args.AddRange(FfmpegSource.InputArgs(req.Source));

        // One decode, split into the broadcast output + a small preview output.
        // For interlaced (1080i) the main branch is woven into fields with the
        // "interlace" filter (the source must run at 2×Fps); preview stays progressive.
        args.Add("-filter_complex");
        if (p.Interlaced)
            args.Add(
                $"[0:v]fps={p.Fps * 2},scale={p.Width}:{p.Height},format=yuv420p,split=2[pp][pv];" +
                "[pp]interlace=scan=tff[main];" +
                "[pv]fps=8,scale=480:-2[preview]");
        else
            args.Add(
                $"[0:v]fps={p.Fps},scale={p.Width}:{p.Height},format=yuv420p,split=2[main][pv];" +
                "[pv]fps=8,scale=480:-2[preview]");

        // --- Broadcast output (SRT) ---
        args.AddRange(new[] { "-map", "[main]" });
        if (hasAudio)
            args.AddRange(new[] { "-map", FfmpegSource.AudioMap(req.Source.Kind) });
        if (p.Interlaced)
            // Field-coded H.264: only libx264 encodes interlaced (GPU encoders can't).
            // bframes=0 is REQUIRED: with B-frames, interlaced output produces
            // non-monotonic DTS in the MPEG-TS/SRT stream, which crashes MediaMTX's
            // HLS muxer ("DTS is not monotonically increasing") → black régie tile
            // in browsers that fall back to HLS. Disabling B-frames keeps DTS=PTS.
            args.AddRange(new[]
            {
                "-c:v", "libx264", "-preset", "veryfast",
                "-b:v", bitrate, "-maxrate", bitrate, "-bufsize", bufsize,
                "-flags", "+ilme+ildct", "-x264opts", "interlaced=1:tff=1:bframes=0"
            });
        else
            args.AddRange(EncoderArguments(req.Encoder, bitrate, bufsize));
        args.AddRange(new[] { "-g", gop, "-pix_fmt", "yuv420p" });
        if (hasAudio)
            args.AddRange(new[] { "-c:a", "aac", "-b:a", "128k", "-ar", "48000", "-ac", "2" });
        args.AddRange(new[] { "-f", "mpegts", req.SrtUrl });

        // --- Preview output (MJPEG over stdout) ---
        args.AddRange(new[]
        {
            "-map", "[preview]",
            "-c:v", "mjpeg", "-q:v", "8",
            "-f", "image2pipe", "pipe:1"
        });

        return args;
    }

    private static IEnumerable<string> EncoderArguments(string encoder, string bitrate, string bufsize) => encoder switch
    {
        // Quality-tuned but still low-latency and HLS-safe (no B-frames, so the
        // régie HLS fallback never hits the non-monotonic-DTS muxer crash):
        // High profile + adaptive quantization sharpen the picture at a given
        // bitrate; a slightly slower NVENC preset improves it further.
        "h264_nvenc" => new[]
        {
            "-c:v", "h264_nvenc", "-preset", "p5", "-tune", "ll", "-rc", "cbr",
            "-b:v", bitrate, "-maxrate", bitrate, "-bufsize", bufsize,
            "-profile:v", "high", "-spatial-aq", "1", "-temporal-aq", "1", "-bf", "0"
        },
        "h264_qsv" => new[]
        {
            "-c:v", "h264_qsv", "-b:v", bitrate, "-maxrate", bitrate, "-bufsize", bufsize,
            "-profile:v", "high", "-bf", "0"
        },
        "h264_amf" => new[]
        {
            "-c:v", "h264_amf", "-usage", "lowlatency", "-quality", "quality", "-rc", "cbr",
            "-b:v", bitrate, "-maxrate", bitrate, "-profile:v", "high"
        },
        _ => new[]
        {
            "-c:v", "libx264", "-preset", "veryfast", "-tune", "zerolatency",
            "-b:v", bitrate, "-maxrate", bitrate, "-bufsize", bufsize, "-profile:v", "high"
        }
    };

    private async Task PumpStderrAsync(StreamReader reader, CancellationToken ct)
    {
        // ffmpeg overwrites its stats line with '\r', so split on both \r and \n.
        var sb = new StringBuilder();
        var buf = new char[1024];
        while (!ct.IsCancellationRequested)
        {
            int n;
            try { n = await reader.ReadAsync(buf, ct); }
            catch { break; }
            if (n == 0) break;

            for (var i = 0; i < n; i++)
            {
                var c = buf[i];
                if (c is '\r' or '\n')
                {
                    if (sb.Length > 0)
                    {
                        HandleStderrLine(sb.ToString());
                        sb.Clear();
                    }
                }
                else
                {
                    sb.Append(c);
                }
            }
        }
        if (sb.Length > 0)
            HandleStderrLine(sb.ToString());
    }

    private void HandleStderrLine(string line)
    {
        var stats = StatsLine().Match(line);
        if (stats.Success)
        {
            var health = new StreamHealth
            {
                Frames = ParseLong(stats.Groups["frame"].Value),
                Fps = ParseDouble(stats.Groups["fps"].Value),
                BitrateKbps = ParseDouble(stats.Groups["bitrate"].Value),
                DroppedFrames = ParseLong(stats.Groups["drop"].Value),
                Speed = ParseDouble(stats.Groups["speed"].Value),
                Elapsed = _clock.Elapsed
            };

            if (health.BitrateKbps > 0)
                StateChanged?.Invoke(ConnectionState.Live, null);

            HealthUpdated?.Invoke(health);
            return;
        }

        // Keep the most recent meaningful diagnostic for the exit message.
        if (line.Contains("error", StringComparison.OrdinalIgnoreCase)
            || line.Contains("failed", StringComparison.OrdinalIgnoreCase)
            || line.Contains("Connection", StringComparison.OrdinalIgnoreCase)
            || line.Contains("Could not", StringComparison.OrdinalIgnoreCase))
        {
            _lastError = line.Trim();
        }
    }

    private static long ParseLong(string s) =>
        long.TryParse(s, NumberStyles.Any, CultureInfo.InvariantCulture, out var v) ? v : 0;

    private static double ParseDouble(string s) =>
        double.TryParse(s, NumberStyles.Any, CultureInfo.InvariantCulture, out var v) ? v : 0;

    // e.g.  frame=  150 fps= 30 q=24.0 size=  768kB time=00:00:05.00 bitrate=1258.3kbits/s dup=0 drop=1 speed=1.01x
    [GeneratedRegex(@"frame=\s*(?<frame>\d+).*?fps=\s*(?<fps>[\d.]+).*?bitrate=\s*(?<bitrate>[\d.]+)kbits/s(?:.*?drop=\s*(?<drop>\d+))?(?:.*?speed=\s*(?<speed>[\d.]+)x)?", RegexOptions.IgnoreCase)]
    private static partial Regex StatsLine();
}
