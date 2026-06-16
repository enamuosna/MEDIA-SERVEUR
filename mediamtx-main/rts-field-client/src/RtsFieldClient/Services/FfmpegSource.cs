using RtsFieldClient.Models;

namespace RtsFieldClient.Services;

/// <summary>
/// Builds the ffmpeg input arguments for a capture source, so the field unit
/// is not limited to a webcam: DirectShow (USB cam / HDMI-SDI capture cards),
/// Blackmagic DeckLink (professional SDI cameras), or a network feed
/// (SRT / RTSP / RTMP / HLS) to be re-broadcast.
/// </summary>
public static class FfmpegSource
{
    /// <param name="videoOnly">When true, omit audio (used by the local preview).</param>
    public static IEnumerable<string> InputArgs(SourceSpec s, bool videoOnly = false)
    {
        switch (s.Kind)
        {
            case SourceKind.DeckLink:
                // SDI carries embedded audio; a single input exposes 0:v and 0:a.
                return new[] { "-f", "decklink", "-i", s.Primary };

            case SourceKind.Network:
                var net = new List<string> { "-fflags", "nobuffer" };
                if (s.Primary.StartsWith("rtsp", StringComparison.OrdinalIgnoreCase))
                    net.AddRange(new[] { "-rtsp_transport", "tcp" });
                net.AddRange(new[] { "-i", s.Primary });
                return net;

            case SourceKind.DirectShow:
            default:
                var dev = (s.HasAudio && !videoOnly && !string.IsNullOrWhiteSpace(s.AudioDevice))
                    ? $"video={s.Primary}:audio={s.AudioDevice}"
                    : $"video={s.Primary}";
                return new[] { "-f", "dshow", "-rtbufsize", "200M", "-i", dev };
        }
    }

    /// <summary>
    /// Audio stream mapping. For DirectShow audio presence is known, so it's
    /// mandatory; for SDI/network it's embedded/uncertain, so map it optionally ("?").
    /// </summary>
    public static string AudioMap(SourceKind kind) =>
        kind == SourceKind.DirectShow ? "0:a:0" : "0:a:0?";
}
