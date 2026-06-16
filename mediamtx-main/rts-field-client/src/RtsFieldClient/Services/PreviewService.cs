using System.Diagnostics;
using RtsFieldClient.Models;

namespace RtsFieldClient.Services;

/// <summary>
/// Idle local preview: runs ffmpeg on the selected webcam and emits a low-rate
/// MJPEG stream that the UI renders so the reporter can frame the shot before
/// going live. Releases the camera as soon as <see cref="Stop"/> is called so the
/// streaming engine can take it over.
/// </summary>
public sealed class PreviewService : IDisposable
{
    private readonly string _ffmpeg;
    private Process? _proc;
    private CancellationTokenSource? _cts;

    public event Action<byte[]>? FrameReady;
    public event Action<string>? Failed;

    public PreviewService(string ffmpeg) => _ffmpeg = ffmpeg;

    public bool IsRunning => _proc is { HasExited: false };

    public void Start(SourceSpec source)
    {
        Stop();
        _cts = new CancellationTokenSource();

        var psi = new ProcessStartInfo(_ffmpeg)
        {
            RedirectStandardOutput = true,
            RedirectStandardError = true,
            UseShellExecute = false,
            CreateNoWindow = true
        };
        psi.ArgumentList.Add("-hide_banner");
        psi.ArgumentList.Add("-loglevel");
        psi.ArgumentList.Add("error");
        foreach (var a in FfmpegSource.InputArgs(source, videoOnly: true))
            psi.ArgumentList.Add(a);
        foreach (var a in new[]
                 {
                     "-an",
                     "-vf", "scale=640:-2,fps=15",
                     "-c:v", "mjpeg", "-q:v", "7",
                     "-f", "image2pipe", "pipe:1"
                 })
            psi.ArgumentList.Add(a);

        try
        {
            _proc = Process.Start(psi);
        }
        catch (Exception ex)
        {
            Failed?.Invoke(ex.Message);
            return;
        }

        if (_proc is null)
        {
            Failed?.Invoke("Impossible de démarrer ffmpeg.");
            return;
        }

        var ct = _cts.Token;
        _ = Task.Run(() => MjpegStreamReader.ReadAsync(_proc.StandardOutput.BaseStream, f => FrameReady?.Invoke(f), ct), ct);
        _ = Task.Run(async () =>
        {
            var err = await _proc.StandardError.ReadToEndAsync(ct);
            if (!ct.IsCancellationRequested && _proc.ExitCode != 0 && !string.IsNullOrWhiteSpace(err))
                Failed?.Invoke(err.Trim());
        }, ct);
    }

    public void Stop()
    {
        try { _cts?.Cancel(); } catch { /* ignore */ }

        var p = _proc;
        _proc = null;
        if (p is not null)
        {
            try
            {
                if (!p.HasExited)
                {
                    p.Kill(entireProcessTree: true);
                    p.WaitForExit(2000);
                }
            }
            catch { /* ignore */ }
            finally { p.Dispose(); }
        }

        _cts?.Dispose();
        _cts = null;
    }

    public void Dispose() => Stop();
}
