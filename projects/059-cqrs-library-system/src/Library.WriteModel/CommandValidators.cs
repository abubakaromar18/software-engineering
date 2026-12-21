using Library.Domain;
using Library.Messaging;

namespace Library.WriteModel;

/// <summary>Shape checks for every command, registered with <see cref="ValidationMiddleware"/>.</summary>
public sealed class CommandValidators :
    ICommandValidator<AddBook>,
    ICommandValidator<AddCopies>,
    ICommandValidator<RegisterMember>,
    ICommandValidator<BorrowBook>,
    ICommandValidator<RenewLoan>,
    ICommandValidator<ReturnBook>
{
    public IEnumerable<ValidationError> Validate(AddBook command)
    {
        ArgumentNullException.ThrowIfNull(command);
        return Collect(
            IsbnError(command.Isbn),
            TextError(nameof(command.Title), command.Title, Book.MaxTextLength),
            TextError(nameof(command.Author), command.Author, Book.MaxTextLength),
            command.Copies is < 1 or > Book.MaxCopies ? new(nameof(command.Copies), $"must be 1–{Book.MaxCopies}") : null);
    }

    public IEnumerable<ValidationError> Validate(AddCopies command)
    {
        ArgumentNullException.ThrowIfNull(command);
        return Collect(
            IsbnError(command.Isbn),
            command.Count is < 1 or > Book.MaxCopies ? new(nameof(command.Count), $"must be 1–{Book.MaxCopies}") : null);
    }

    public IEnumerable<ValidationError> Validate(RegisterMember command)
    {
        ArgumentNullException.ThrowIfNull(command);
        return Collect(MemberIdError(command.MemberId), TextError(nameof(command.Name), command.Name, Member.MaxNameLength));
    }

    public IEnumerable<ValidationError> Validate(BorrowBook command)
    {
        ArgumentNullException.ThrowIfNull(command);
        return Collect(LoanIdError(command.LoanId), MemberIdError(command.MemberId), IsbnError(command.Isbn));
    }

    public IEnumerable<ValidationError> Validate(RenewLoan command)
    {
        ArgumentNullException.ThrowIfNull(command);
        return Collect(MemberIdError(command.MemberId), LoanIdError(command.LoanId));
    }

    public IEnumerable<ValidationError> Validate(ReturnBook command)
    {
        ArgumentNullException.ThrowIfNull(command);
        return Collect(MemberIdError(command.MemberId), LoanIdError(command.LoanId));
    }

    private static IEnumerable<ValidationError> Collect(params ValidationError?[] errors) => errors.OfType<ValidationError>();

    private static ValidationError? IsbnError(string? isbn) =>
        Isbn.TryParse(isbn, out _) ? null : new("Isbn", "must be a valid ISBN-10 or ISBN-13");

    private static ValidationError? MemberIdError(string? id) =>
        MemberId.TryParse(id, out _) ? null : new("MemberId", "must be 3–32 letters, digits or hyphens");

    private static ValidationError? LoanIdError(Guid id) =>
        id == Guid.Empty ? new("LoanId", "must be a non-empty GUID") : null;

    private static ValidationError? TextError(string field, string? value, int maxLength) =>
        string.IsNullOrWhiteSpace(value) || value.Trim().Length > maxLength ? new(field, $"must be 1–{maxLength} characters") : null;
}
