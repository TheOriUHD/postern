using System.Buffers.Binary;
using System.IO.Compression;

namespace Postern.Core.Compose;

/// <summary>A point of a drawn stroke, in the drawing surface's coordinates (DIPs).</summary>
public readonly record struct InkPoint(double X, double Y);

/// <summary>
/// The strokes of a handwritten signature drawn with pen, finger or mouse: kept as points,
/// smoothed (quadratic curves through the midpoints, so a fast stroke doesn't look like a
/// polygon), and exported as a PNG with a transparent background for
/// POST /api/v1/uploads (signature=handwriting). Rasterised here, not by XAML, so the export is
/// exactly 2× the drawing size on every screen, has no paper behind it, and is tested.
/// </summary>
public sealed class SignatureInk
{
    /// <summary>Stroke width in DIPs.</summary>
    public const double Thickness = 2.6;

    private readonly List<List<InkPoint>> _strokes = [];
    private List<InkPoint>? _current;

    public IReadOnlyList<IReadOnlyList<InkPoint>> Strokes => _strokes;
    public bool IsEmpty => _strokes.Count == 0;
    public bool IsDrawing => _current is not null;

    public void BeginStroke(InkPoint p)
    {
        _current = [p];
        _strokes.Add(_current);
    }

    /// <summary>Adds a point to the stroke being drawn; points closer than half a DIP to the last are skipped. True when it was added.</summary>
    public bool AddPoint(InkPoint p)
    {
        if (_current is null) return false;
        var last = _current[^1];
        if (Math.Abs(p.X - last.X) < 0.5 && Math.Abs(p.Y - last.Y) < 0.5) return false;
        _current.Add(p);
        return true;
    }

    public void EndStroke() => _current = null;

    /// <summary>Takes the last stroke away; false when there is none.</summary>
    public bool Undo()
    {
        _current = null;
        if (_strokes.Count == 0) return false;
        _strokes.RemoveAt(_strokes.Count - 1);
        return true;
    }

    public void Clear()
    {
        _current = null;
        _strokes.Clear();
    }

    /// <summary>The stroke as a smooth line: quadratic curves from midpoint to midpoint, the points as control points.</summary>
    public static IReadOnlyList<InkPoint> Smooth(IReadOnlyList<InkPoint> points, int steps = 6)
    {
        if (points.Count < 3) return [.. points];
        var o = new List<InkPoint>(points.Count * steps) { points[0] };
        var from = points[0];
        for (var i = 1; i < points.Count - 1; i++)
        {
            var c = points[i];
            var to = new InkPoint((c.X + points[i + 1].X) / 2, (c.Y + points[i + 1].Y) / 2);
            for (var s = 1; s <= steps; s++)
            {
                var t = (double)s / steps;
                var u = 1 - t;
                o.Add(new InkPoint(u * u * from.X + 2 * u * t * c.X + t * t * to.X, u * u * from.Y + 2 * u * t * c.Y + t * t * to.Y));
            }
            from = to;
        }
        o.Add(points[^1]);
        return o;
    }

    /// <summary>
    /// The drawing as RGBA pixels (not premultiplied), <paramref name="scale"/> × the surface size,
    /// ink in <paramref name="ink"/> (RGB), everything else fully transparent.
    /// </summary>
    public byte[] Rasterize(int width, int height, double scale, (byte R, byte G, byte B) ink, out int pixelWidth, out int pixelHeight)
    {
        pixelWidth = Math.Max(1, (int)Math.Ceiling(width * scale));
        pixelHeight = Math.Max(1, (int)Math.Ceiling(height * scale));
        var w = pixelWidth;
        var h = pixelHeight;
        var alpha = new float[w * h];
        var r = Thickness * scale / 2;
        foreach (var stroke in _strokes)
        {
            var pts = Smooth(stroke).Select(p => new InkPoint(p.X * scale, p.Y * scale)).ToList();
            if (pts.Count == 1) Segment(alpha, w, h, pts[0], pts[0], r);
            for (var i = 1; i < pts.Count; i++) Segment(alpha, w, h, pts[i - 1], pts[i], r);
        }
        var rgba = new byte[w * h * 4];
        for (var i = 0; i < alpha.Length; i++)
        {
            if (alpha[i] <= 0) continue;
            rgba[i * 4] = ink.R;
            rgba[i * 4 + 1] = ink.G;
            rgba[i * 4 + 2] = ink.B;
            rgba[i * 4 + 3] = (byte)Math.Round(Math.Clamp(alpha[i], 0, 1) * 255);
        }
        return rgba;
    }

    /// <summary>A round-capped line from <paramref name="a"/> to <paramref name="b"/>, antialiased by distance.</summary>
    private static void Segment(float[] alpha, int w, int h, InkPoint a, InkPoint b, double r)
    {
        var x0 = Math.Max(0, (int)Math.Floor(Math.Min(a.X, b.X) - r - 1));
        var x1 = Math.Min(w - 1, (int)Math.Ceiling(Math.Max(a.X, b.X) + r + 1));
        var y0 = Math.Max(0, (int)Math.Floor(Math.Min(a.Y, b.Y) - r - 1));
        var y1 = Math.Min(h - 1, (int)Math.Ceiling(Math.Max(a.Y, b.Y) + r + 1));
        var dx = b.X - a.X;
        var dy = b.Y - a.Y;
        var len2 = dx * dx + dy * dy;
        for (var y = y0; y <= y1; y++)
        {
            var py = y + 0.5;
            for (var x = x0; x <= x1; x++)
            {
                var px = x + 0.5;
                var t = len2 > 0 ? Math.Clamp(((px - a.X) * dx + (py - a.Y) * dy) / len2, 0, 1) : 0;
                var ex = px - (a.X + t * dx);
                var ey = py - (a.Y + t * dy);
                var cov = (float)Math.Clamp(r + 0.5 - Math.Sqrt(ex * ex + ey * ey), 0, 1);
                var at = y * w + x;
                if (cov > alpha[at]) alpha[at] = cov;
            }
        }
    }

    /// <summary>The drawing as a PNG with a transparent background, at <paramref name="scale"/> × (2× by default).</summary>
    public byte[] ToPng(int width, int height, double scale = 2, (byte R, byte G, byte B)? ink = null)
    {
        var rgba = Rasterize(width, height, scale, ink ?? (0x14, 0x14, 0x1C), out var w, out var h);
        return Png.Encode(rgba, w, h);
    }
}

/// <summary>A minimal PNG writer: 8-bit RGBA, no filtering, one zlib IDAT.</summary>
public static class Png
{
    private static readonly uint[] CrcTable = MakeTable();

    private static uint[] MakeTable()
    {
        var t = new uint[256];
        for (uint n = 0; n < 256; n++)
        {
            var c = n;
            for (var k = 0; k < 8; k++) c = (c & 1) != 0 ? 0xEDB88320u ^ (c >> 1) : c >> 1;
            t[n] = c;
        }
        return t;
    }

    public static uint Crc32(ReadOnlySpan<byte> data, uint crc = 0)
    {
        var c = crc ^ 0xFFFFFFFFu;
        foreach (var b in data) c = CrcTable[(c ^ b) & 0xFF] ^ (c >> 8);
        return c ^ 0xFFFFFFFFu;
    }

    public static byte[] Encode(byte[] rgba, int width, int height)
    {
        if (rgba.Length != width * height * 4) throw new ArgumentException("The pixel buffer doesn't match the size.", nameof(rgba));
        using var o = new MemoryStream();
        o.Write([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]);
        var ihdr = new byte[13];
        BinaryPrimitives.WriteInt32BigEndian(ihdr, width);
        BinaryPrimitives.WriteInt32BigEndian(ihdr.AsSpan(4), height);
        ihdr[8] = 8; // bit depth
        ihdr[9] = 6; // RGBA
        Chunk(o, "IHDR", ihdr);
        using (var raw = new MemoryStream())
        {
            using (var z = new ZLibStream(raw, CompressionLevel.Optimal, leaveOpen: true))
            {
                var stride = width * 4;
                for (var y = 0; y < height; y++)
                {
                    z.WriteByte(0); // filter: none
                    z.Write(rgba, y * stride, stride);
                }
            }
            Chunk(o, "IDAT", raw.ToArray());
        }
        Chunk(o, "IEND", []);
        return o.ToArray();
    }

    private static void Chunk(Stream o, string type, byte[] data)
    {
        Span<byte> len = stackalloc byte[4];
        BinaryPrimitives.WriteInt32BigEndian(len, data.Length);
        o.Write(len);
        var head = System.Text.Encoding.ASCII.GetBytes(type);
        o.Write(head);
        o.Write(data);
        BinaryPrimitives.WriteUInt32BigEndian(len, Crc32(data, Crc32(head)));
        o.Write(len);
    }
}
