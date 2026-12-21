using System.Globalization;

namespace Library.Domain;

/// <summary>
/// An ISBN, always normalised to the 13-digit form so "0-201-63361-2" and
/// "978-0201633610" identify the same book. Both checksums are verified.
/// </summary>
public readonly record struct Isbn
{
    private readonly string? _value;

    private Isbn(string value) => _value = value;

    public string Value => _value ?? string.Empty;

    public static Isbn Parse(string? raw) =>
        TryParse(raw, out var isbn)
            ? isbn
            : throw new DomainException(DomainErrors.InvalidIsbn, $"'{raw}' is not a valid ISBN-10 or ISBN-13.");

    public static bool TryParse(string? raw, out Isbn isbn)
    {
        isbn = default;
        if (string.IsNullOrWhiteSpace(raw))
        {
            return false;
        }

        var compact = new string(raw.Where(c => c is not ('-' or ' ')).ToArray()).ToUpperInvariant();
        string? normalised = compact.Length switch
        {
            10 when IsValidIsbn10(compact) => ToIsbn13(compact),
            13 when compact.All(char.IsAsciiDigit) && Isbn13CheckDigit(compact) == compact[12] - '0' => compact,
            _ => null,
        };

        if (normalised is null)
        {
            return false;
        }

        isbn = new Isbn(normalised);
        return true;
    }

    public override string ToString() => Value;

    private static bool IsValidIsbn10(string s)
    {
        var sum = 0;
        for (var i = 0; i < 10; i++)
        {
            int digit;
            if (char.IsAsciiDigit(s[i]))
            {
                digit = s[i] - '0';
            }
            else if (i == 9 && s[i] == 'X')
            {
                digit = 10;
            }
            else
            {
                return false;
            }

            sum += (10 - i) * digit;
        }

        return sum % 11 == 0;
    }

    private static string ToIsbn13(string isbn10)
    {
        var body = "978" + isbn10[..9];
        return body + Isbn13CheckDigit(body).ToString(CultureInfo.InvariantCulture);
    }

    /// <summary>Check digit over the first 12 digits (weights 1,3,1,3,...).</summary>
    private static int Isbn13CheckDigit(string digits)
    {
        var sum = 0;
        for (var i = 0; i < 12; i++)
        {
            sum += (digits[i] - '0') * (i % 2 == 0 ? 1 : 3);
        }

        return (10 - (sum % 10)) % 10;
    }
}

/// <summary>A library card number: 3–32 letters, digits or hyphens, case-insensitive.</summary>
public readonly record struct MemberId
{
    private readonly string? _value;

    private MemberId(string value) => _value = value;

    public string Value => _value ?? string.Empty;

    public static MemberId Parse(string? raw) =>
        TryParse(raw, out var id)
            ? id
            : throw new DomainException(DomainErrors.InvalidMemberId, $"'{raw}' is not a valid member id.");

    public static bool TryParse(string? raw, out MemberId id)
    {
        id = default;
        var trimmed = raw?.Trim();
        if (trimmed is null || trimmed.Length is < 3 or > 32 || !trimmed.All(c => char.IsAsciiLetterOrDigit(c) || c == '-'))
        {
            return false;
        }

        id = new MemberId(trimmed.ToUpperInvariant());
        return true;
    }

    public override string ToString() => Value;
}

/// <summary>
/// Loans are identified by a client-generated GUID, so a BorrowBook command needs no
/// return value and a retried command cannot silently create a second loan.
/// </summary>
public readonly record struct LoanId(Guid Value)
{
    public static LoanId New() => new(Guid.NewGuid());

    public override string ToString() => Value.ToString("N")[..8];
}
