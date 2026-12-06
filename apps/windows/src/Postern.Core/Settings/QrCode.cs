using System.Text;

namespace Postern.Core.Settings;

/// <summary>
/// A QR code (byte mode, error correction level M, versions 1–40), for the two-step verification
/// key and the "Connect a device" code. Follows ISO/IEC 18004 the way Project Nayuki's reference
/// generator does (MIT); no dependency, no network. Modules[y, x] is true for a dark module.
/// </summary>
public sealed class QrCode
{
    // Level M: error correction codewords per block and number of blocks, by version (index 0 unused).
    private static readonly int[] EccPerBlock = [-1, 10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28, 28];
    private static readonly int[] NumBlocks = [-1, 1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33, 35, 37, 38, 40, 43, 45, 47, 49];
    private const int FormatBitsM = 0;

    public int Version { get; }
    public int Size { get; }
    public int Mask { get; private set; }
    private readonly bool[,] _modules;
    private readonly bool[,] _function;

    public bool this[int x, int y] => x >= 0 && y >= 0 && x < Size && y < Size && _modules[y, x];

    private QrCode(int version, byte[] dataCodewords)
    {
        Version = version;
        Size = version * 4 + 17;
        _modules = new bool[Size, Size];
        _function = new bool[Size, Size];
        DrawFunctionPatterns();
        DrawCodewords(AddEccAndInterleave(dataCodewords));
        var best = 0;
        var minPenalty = int.MaxValue;
        for (var m = 0; m < 8; m++)
        {
            ApplyMask(m);
            DrawFormatBits(m);
            var p = Penalty();
            if (p < minPenalty)
            {
                best = m;
                minPenalty = p;
            }
            ApplyMask(m); // XOR again: undo
        }
        Mask = best;
        ApplyMask(best);
        DrawFormatBits(best);
    }

    /// <summary>Encodes text as UTF-8 in the smallest version that holds it.</summary>
    public static QrCode Encode(string text)
    {
        var data = Encoding.UTF8.GetBytes(text);
        int version;
        for (version = 1; ; version++)
        {
            if (version > 40) throw new ArgumentException("The text is too long for a QR code.", nameof(text));
            var used = 4 + (version <= 9 ? 8 : 16) + data.Length * 8;
            if (used <= DataCodewords(version) * 8) break;
        }
        var bits = new List<bool>();
        void Append(int value, int len)
        {
            for (var i = len - 1; i >= 0; i--) bits.Add(((value >> i) & 1) != 0);
        }
        Append(0x4, 4);
        Append(data.Length, version <= 9 ? 8 : 16);
        foreach (var b in data) Append(b, 8);
        var capacity = DataCodewords(version) * 8;
        Append(0, Math.Min(4, capacity - bits.Count));
        Append(0, (8 - bits.Count % 8) % 8);
        for (var pad = 0xEC; bits.Count < capacity; pad ^= 0xEC ^ 0x11) Append(pad, 8);
        var bytes = new byte[bits.Count / 8];
        for (var i = 0; i < bits.Count; i++) if (bits[i]) bytes[i >> 3] |= (byte)(1 << (7 - (i & 7)));
        return new QrCode(version, bytes);
    }

    private static int RawDataModules(int ver)
    {
        var result = (16 * ver + 128) * ver + 64;
        if (ver >= 2)
        {
            var numAlign = ver / 7 + 2;
            result -= (25 * numAlign - 10) * numAlign - 55;
            if (ver >= 7) result -= 36;
        }
        return result;
    }

    private static int DataCodewords(int ver) => RawDataModules(ver) / 8 - EccPerBlock[ver] * NumBlocks[ver];

    // ───────────────────────────── drawing ──

    private void SetFunction(int x, int y, bool dark)
    {
        _modules[y, x] = dark;
        _function[y, x] = true;
    }

    private void DrawFunctionPatterns()
    {
        for (var i = 0; i < Size; i++)
        {
            SetFunction(6, i, i % 2 == 0);
            SetFunction(i, 6, i % 2 == 0);
        }
        DrawFinder(3, 3);
        DrawFinder(Size - 4, 3);
        DrawFinder(3, Size - 4);
        var pos = AlignmentPositions();
        var n = pos.Length;
        for (var i = 0; i < n; i++)
            for (var j = 0; j < n; j++)
                if (!(i == 0 && j == 0 || i == 0 && j == n - 1 || i == n - 1 && j == 0)) DrawAlignment(pos[i], pos[j]);
        DrawFormatBits(0); // reserved; drawn for real after masking
        DrawVersion();
    }

    private void DrawFinder(int x, int y)
    {
        for (var dy = -4; dy <= 4; dy++)
            for (var dx = -4; dx <= 4; dx++)
            {
                var dist = Math.Max(Math.Abs(dx), Math.Abs(dy));
                int xx = x + dx, yy = y + dy;
                if (xx >= 0 && xx < Size && yy >= 0 && yy < Size) SetFunction(xx, yy, dist != 2 && dist != 4);
            }
    }

    private void DrawAlignment(int x, int y)
    {
        for (var dy = -2; dy <= 2; dy++)
            for (var dx = -2; dx <= 2; dx++)
                SetFunction(x + dx, y + dy, Math.Max(Math.Abs(dx), Math.Abs(dy)) != 1);
    }

    private int[] AlignmentPositions()
    {
        if (Version == 1) return [];
        var numAlign = Version / 7 + 2;
        var step = (Version * 8 + numAlign * 3 + 5) / (numAlign * 4 - 4) * 2;
        var result = new List<int> { 6 };
        for (var pos = Size - 7; result.Count < numAlign; pos -= step) result.Insert(1, pos);
        return [.. result];
    }

    private void DrawFormatBits(int mask)
    {
        var data = FormatBitsM << 3 | mask;
        var rem = data;
        for (var i = 0; i < 10; i++) rem = (rem << 1) ^ ((rem >> 9) * 0x537);
        var bits = (data << 10 | rem) ^ 0x5412;
        bool Bit(int i) => ((bits >> i) & 1) != 0;
        for (var i = 0; i <= 5; i++) SetFunction(8, i, Bit(i));
        SetFunction(8, 7, Bit(6));
        SetFunction(8, 8, Bit(7));
        SetFunction(7, 8, Bit(8));
        for (var i = 9; i < 15; i++) SetFunction(14 - i, 8, Bit(i));
        for (var i = 0; i < 8; i++) SetFunction(Size - 1 - i, 8, Bit(i));
        for (var i = 8; i < 15; i++) SetFunction(8, Size - 15 + i, Bit(i));
        SetFunction(8, Size - 8, true);
    }

    private void DrawVersion()
    {
        if (Version < 7) return;
        var rem = Version;
        for (var i = 0; i < 12; i++) rem = (rem << 1) ^ ((rem >> 11) * 0x1F25);
        var bits = Version << 12 | rem;
        for (var i = 0; i < 18; i++)
        {
            var bit = ((bits >> i) & 1) != 0;
            int a = Size - 11 + i % 3, b = i / 3;
            SetFunction(a, b, bit);
            SetFunction(b, a, bit);
        }
    }

    private byte[] AddEccAndInterleave(byte[] data)
    {
        int numBlocks = NumBlocks[Version], eccLen = EccPerBlock[Version], raw = RawDataModules(Version) / 8;
        var numShort = numBlocks - raw % numBlocks;
        var shortLen = raw / numBlocks;
        var divisor = RsDivisor(eccLen);
        var blocks = new List<byte[]>();
        for (int i = 0, k = 0; i < numBlocks; i++)
        {
            var datLen = shortLen - eccLen + (i < numShort ? 0 : 1);
            var dat = data[k..(k + datLen)];
            k += datLen;
            var ecc = RsRemainder(dat, divisor);
            var block = new List<byte>(dat);
            if (i < numShort) block.Add(0);
            block.AddRange(ecc);
            blocks.Add([.. block]);
        }
        var result = new List<byte>(raw);
        for (var i = 0; i < blocks[0].Length; i++)
            for (var j = 0; j < blocks.Count; j++)
                if (i != shortLen - eccLen || j >= numShort) result.Add(blocks[j][i]);
        return [.. result];
    }

    private static byte[] RsDivisor(int degree)
    {
        var result = new byte[degree];
        result[degree - 1] = 1;
        var root = 1;
        for (var i = 0; i < degree; i++)
        {
            for (var j = 0; j < result.Length; j++)
            {
                result[j] = (byte)GfMul(result[j], root);
                if (j + 1 < result.Length) result[j] ^= result[j + 1];
            }
            root = GfMul(root, 0x02);
        }
        return result;
    }

    private static byte[] RsRemainder(byte[] data, byte[] divisor)
    {
        var result = new List<byte>(new byte[divisor.Length]);
        foreach (var b in data)
        {
            var factor = b ^ result[0];
            result.RemoveAt(0);
            result.Add(0);
            for (var i = 0; i < result.Count; i++) result[i] ^= (byte)GfMul(divisor[i], factor);
        }
        return [.. result];
    }

    private static int GfMul(int x, int y)
    {
        var z = 0;
        for (var i = 7; i >= 0; i--)
        {
            z = (z << 1) ^ ((z >> 7) * 0x11D);
            z ^= ((y >> i) & 1) * x;
        }
        return z;
    }

    private void DrawCodewords(byte[] data)
    {
        var i = 0;
        for (var right = Size - 1; right >= 1; right -= 2)
        {
            if (right == 6) right = 5;
            for (var vert = 0; vert < Size; vert++)
                for (var j = 0; j < 2; j++)
                {
                    var x = right - j;
                    var upward = ((right + 1) & 2) == 0;
                    var y = upward ? Size - 1 - vert : vert;
                    if (!_function[y, x] && i < data.Length * 8)
                    {
                        _modules[y, x] = ((data[i >> 3] >> (7 - (i & 7))) & 1) != 0;
                        i++;
                    }
                }
        }
    }

    private void ApplyMask(int mask)
    {
        for (var y = 0; y < Size; y++)
            for (var x = 0; x < Size; x++)
            {
                var invert = mask switch
                {
                    0 => (x + y) % 2 == 0,
                    1 => y % 2 == 0,
                    2 => x % 3 == 0,
                    3 => (x + y) % 3 == 0,
                    4 => (x / 3 + y / 2) % 2 == 0,
                    5 => x * y % 2 + x * y % 3 == 0,
                    6 => (x * y % 2 + x * y % 3) % 2 == 0,
                    _ => ((x + y) % 2 + x * y % 3) % 2 == 0,
                };
                if (invert && !_function[y, x]) _modules[y, x] = !_modules[y, x];
            }
    }

    // ───────────────────────────── mask choice ──

    private int Penalty()
    {
        const int n1 = 3, n2 = 3, n3 = 40, n4 = 10;
        var result = 0;
        for (var pass = 0; pass < 2; pass++)
        {
            for (var a = 0; a < Size; a++)
            {
                var runColor = false;
                var run = 0;
                var history = new int[7];
                for (var b = 0; b < Size; b++)
                {
                    var c = pass == 0 ? _modules[a, b] : _modules[b, a];
                    if (c == runColor)
                    {
                        run++;
                        if (run == 5) result += n1;
                        else if (run > 5) result++;
                    }
                    else
                    {
                        AddHistory(run, history);
                        if (!runColor) result += CountPatterns(history) * n3;
                        runColor = c;
                        run = 1;
                    }
                }
                result += TerminateAndCount(runColor, run, history) * n3;
            }
        }
        for (var y = 0; y < Size - 1; y++)
            for (var x = 0; x < Size - 1; x++)
            {
                var c = _modules[y, x];
                if (c == _modules[y, x + 1] && c == _modules[y + 1, x] && c == _modules[y + 1, x + 1]) result += n2;
            }
        var dark = 0;
        foreach (var m in _modules) if (m) dark++;
        var total = Size * Size;
        var k = (int)Math.Ceiling(Math.Abs(dark * 20.0 - total * 10.0) / total) - 1;
        result += k * n4;
        return result;
    }

    private void AddHistory(int run, int[] h)
    {
        if (h[0] == 0) run += Size;
        Array.Copy(h, 0, h, 1, h.Length - 1);
        h[0] = run;
    }

    private static int CountPatterns(int[] h)
    {
        var n = h[1];
        var core = n > 0 && h[2] == n && h[3] == n * 3 && h[4] == n && h[5] == n;
        return (core && h[0] >= n * 4 && h[6] >= n ? 1 : 0) + (core && h[6] >= n * 4 && h[0] >= n ? 1 : 0);
    }

    private int TerminateAndCount(bool runColor, int run, int[] h)
    {
        if (runColor)
        {
            AddHistory(run, h);
            run = 0;
        }
        run += Size;
        AddHistory(run, h);
        return CountPatterns(h);
    }

    /// <summary>An SVG path (one "M x y h1v1h-1z" per dark module) in module units, with a quiet zone of <paramref name="border"/>.</summary>
    public string ToSvgPath(int border = 0)
    {
        var sb = new StringBuilder();
        for (var y = 0; y < Size; y++)
            for (var x = 0; x < Size; x++)
                if (_modules[y, x]) sb.Append('M').Append(x + border).Append(' ').Append(y + border).Append("h1v1h-1z");
        return sb.ToString();
    }
}
