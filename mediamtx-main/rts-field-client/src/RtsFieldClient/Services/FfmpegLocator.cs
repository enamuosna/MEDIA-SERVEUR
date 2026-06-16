using System.Diagnostics;
using System.IO;

namespace RtsFieldClient.Services;

/// <summary>
/// Finds an ffmpeg.exe to drive. Order: explicit config path, next to the app,
/// on PATH, then a couple of common install locations.
/// </summary>
public static class FfmpegLocator
{
    public static string? Resolve(string configured)
    {
        if (!string.IsNullOrWhiteSpace(configured) && File.Exists(configured))
            return configured;

        var candidates = new[]
        {
            Path.Combine(AppContext.BaseDirectory, "ffmpeg", "ffmpeg.exe"),
            Path.Combine(AppContext.BaseDirectory, "ffmpeg.exe"),
        };
        foreach (var c in candidates)
            if (File.Exists(c))
                return c;

        var onPath = FromPath();
        if (onPath is not null)
            return onPath;

        foreach (var c in new[]
                 {
                     @"C:\ffmpeg\bin\ffmpeg.exe",
                     @"C:\Program Files\ffmpeg\bin\ffmpeg.exe",
                 })
            if (File.Exists(c))
                return c;

        return null;
    }

    private static string? FromPath()
    {
        try
        {
            var psi = new ProcessStartInfo("where", "ffmpeg")
            {
                RedirectStandardOutput = true,
                UseShellExecute = false,
                CreateNoWindow = true
            };
            using var p = Process.Start(psi);
            if (p is null)
                return null;
            var output = p.StandardOutput.ReadToEnd();
            p.WaitForExit(3000);
            var first = output
                .Split('\n')
                .Select(s => s.Trim())
                .FirstOrDefault(s => s.Length > 0 && File.Exists(s));
            return first;
        }
        catch
        {
            return null;
        }
    }
}
