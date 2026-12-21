namespace Library.Domain;

/// <summary>A business rule was violated. <see cref="Code"/> is stable and machine-readable.</summary>
public sealed class DomainException : Exception
{
    public DomainException(string code, string message)
        : base(message) => Code = code;

    public DomainException()
        : this(DomainErrors.Unknown, "A business rule was violated.")
    {
    }

    public DomainException(string message)
        : this(DomainErrors.Unknown, message)
    {
    }

    public DomainException(string message, Exception innerException)
        : base(message, innerException) => Code = DomainErrors.Unknown;

    public string Code { get; }
}

/// <summary>Error codes carried by <see cref="DomainException"/>.</summary>
public static class DomainErrors
{
    public const string Unknown = "unknown";
    public const string InvalidIsbn = "isbn.invalid";
    public const string InvalidMemberId = "member.invalid-id";
    public const string InvalidBook = "book.invalid";
    public const string InvalidCopies = "book.invalid-copies";
    public const string NoCopiesAvailable = "book.no-copies-available";
    public const string InvalidMember = "member.invalid";
    public const string LoanLimitReached = "loan.limit-reached";
    public const string HasOverdueLoans = "loan.member-has-overdue";
    public const string AlreadyBorrowed = "loan.already-borrowed";
    public const string DuplicateLoan = "loan.duplicate-id";
    public const string LoanNotFound = "loan.not-found";
    public const string RenewalLimitReached = "loan.renewal-limit-reached";
    public const string LoanOverdue = "loan.overdue";
    public const string WrongBook = "loan.wrong-book";
}
