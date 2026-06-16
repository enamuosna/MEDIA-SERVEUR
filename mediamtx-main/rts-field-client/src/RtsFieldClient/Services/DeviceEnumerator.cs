using System.Diagnostics;
using System.Text.RegularExpressions;
using RtsFieldClient.Models;

namespace RtsFieldClient.Services;

/// <summary>
/// Lists DirectShow capture devices by parsing
/// <c>ffmpeg -list_devices true -f dshow -i dummy</c> (printed on stderr).
/// </summary>
public sealed partial class DeviceEnumerator
{
    private readonly string _ffmpeg;

    public DeviceEnumerator(string ffmpeg) => _ffmpeg = ffmpeg;

    public async Task<IReadOnlyList<CaptureDevice>> ListAsync()
    {
        var result = new List<CaptureDevice>();
        string stderr;
        try
        {
            var psi = new ProcessStartInfo(_ffmpeg, "-hide_banner -list_devices true -f dshow -i dummy")
            {
                RedirectStandardError = true,
                UseShellExecute = false,
                CreateNoWindow = true
            };
            using var p = Process.Start(psi)!;
            stderr = await p.StandardError.ReadToEndAsync();
            await p.WaitForExitAsync();
        }
        catch
        {
            return result;
        }

        foreach (Match m in DeviceLine().Matches(stderr))
        {
            var kind = m.Groups["kind"].Value.Equals("video", StringComparison.OrdinalIgnoreCase)
                ? DeviceKind.Video
                : DeviceKind.Audio;
            var name = m.Groups["name"].Value;
            if (!result.Any(d => d.Kind == kind && d.Name == name))
                result.Add(new CaptureDevice { Name = name, Kind = kind });
        }

        return result;
    }

    /// <summary>
    /// Lists Blackmagic DeckLink SDI/HDMI capture cards via
    /// <c>ffmpeg -f decklink -list_devices true -i dummy</c>. Returns an empty list
    /// if no card is present or the ffmpeg build lacks DeckLink support.
    /// </summary>
    public async Task<IReadOnlyList<string>> ListDeckLinkAsync()
    {
        var result = new List<string>();
        string stderr;
        try
        {
            var psi = new ProcessStartInfo(_ffmpeg, "-hide_banner -f decklink -list_devices true -i dummy")
            {
                RedirectStandardError = true,
                UseShellExecute = false,
                CreateNoWindow = true
            };
            using var p = Process.Start(psi)!;
            stderr = await p.StandardError.ReadToEndAsync();
            await p.WaitForExitAsync();
        }
        catch
        {
            return result;
        }

        // DeckLink not compiled into this ffmpeg build.
        if (stderr.Contains("Unknown input format", StringComparison.OrdinalIgnoreCase))
            return result;

        foreach (Match m in DeckLinkLine().Matches(stderr))
        {
            var name = m.Groups["name"].Value;
            if (name.Length > 0 && !result.Contains(name))
                result.Add(name);
        }
        return result;
    }

    // Matches lines such as:  [dshow @ ...] "Integrated Camera" (video)
    [GeneratedRegex("\"(?<name>[^\"]+)\"\\s*\\((?<kind>video|audio)\\)", RegexOptions.IgnoreCase)]
    private static partial Regex DeviceLine();

    // Matches DeckLink device names, printed in single quotes: 'DeckLink Mini Recorder'
    [GeneratedRegex("'(?<name>[^']+)'")]
    private static partial Regex DeckLinkLine();
}
