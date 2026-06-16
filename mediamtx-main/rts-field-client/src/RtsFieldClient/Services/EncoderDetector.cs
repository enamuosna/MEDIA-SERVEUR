using System.Diagnostics;

namespace RtsFieldClient.Services;

/// <summary>
/// Picks the best available hardware H.264 encoder, falling back to libx264.
/// </summary>
public sealed class EncoderDetector
{
    private readonly string _ffmpeg;

    public EncoderDetector(string ffmpeg) => _ffmpeg = ffmpeg;

    public async Task<string> DetectBestH264Async()
    {
        // ffmpeg -encoders lists every *compiled-in* encoder even when the GPU is
        // absent, so we actually probe each one with a tiny synthetic encode and
        // keep the first that really works. Order: NVIDIA, Intel QSV, AMD, software.
        foreach (var enc in new[] { "h264_nvenc", "h264_qsv", "h264_amf" })
            if (await ProbeAsync(enc))
                return enc;

        return "libx264";
    }

    private async Task<bool> ProbeAsync(string encoder)
    {
        try
        {
            var psi = new ProcessStartInfo(_ffmpeg)
            {
                RedirectStandardOutput = true,
                RedirectStandardError = true,
                UseShellExecute = false,
                CreateNoWindow = true
            };
            foreach (var a in new[]
                     {
                         "-hide_banner", "-loglevel", "error",
                         "-f", "lavfi", "-i", "testsrc=size=320x240:rate=10",
                         "-t", "0.3", "-c:v", encoder, "-f", "null", "-"
                     })
                psi.ArgumentList.Add(a);

            using var p = Process.Start(psi)!;
            // Drain pipes so the process can exit cleanly.
            var stdout = p.StandardOutput.ReadToEndAsync();
            var stderr = p.StandardError.ReadToEndAsync();
            await Task.WhenAll(stdout, stderr, p.WaitForExitAsync());
            return p.ExitCode == 0;
        }
        catch
        {
            return false;
        }
    }

    public static string HumanName(string encoder) => encoder switch
    {
        "h264_nvenc" => "NVIDIA NVENC (GPU)",
        "h264_qsv" => "Intel QuickSync (GPU)",
        "h264_amf" => "AMD AMF (GPU)",
        "libx264" => "libx264 (CPU)",
        _ => encoder
    };
}
