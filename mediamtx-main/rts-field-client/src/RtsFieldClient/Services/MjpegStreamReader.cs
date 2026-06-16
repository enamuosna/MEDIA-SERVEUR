using System.IO;

namespace RtsFieldClient.Services;

/// <summary>
/// Reads concatenated JPEG frames (each delimited by the SOI marker 0xFFD8 and
/// the EOI marker 0xFFD9) from a byte stream — the format produced by
/// <c>ffmpeg ... -c:v mjpeg -f image2pipe pipe:1</c>. Invokes <paramref name="onFrame"/>
/// for every complete JPEG.
/// </summary>
public static class MjpegStreamReader
{
    public static async Task ReadAsync(Stream stream, Action<byte[]> onFrame, CancellationToken ct)
    {
        using var frame = new MemoryStream();
        var chunk = new byte[64 * 1024];
        int prev = -1;
        var inFrame = false;

        while (!ct.IsCancellationRequested)
        {
            int read;
            try
            {
                read = await stream.ReadAsync(chunk.AsMemory(0, chunk.Length), ct);
            }
            catch
            {
                break;
            }

            if (read <= 0)
                break;

            for (var i = 0; i < read; i++)
            {
                var b = chunk[i];

                if (!inFrame)
                {
                    if (prev == 0xFF && b == 0xD8)
                    {
                        inFrame = true;
                        frame.SetLength(0);
                        frame.WriteByte(0xFF);
                        frame.WriteByte(0xD8);
                    }
                }
                else
                {
                    frame.WriteByte(b);
                    if (prev == 0xFF && b == 0xD9)
                    {
                        onFrame(frame.ToArray());
                        inFrame = false;
                    }
                }

                prev = b;
            }
        }
    }
}
