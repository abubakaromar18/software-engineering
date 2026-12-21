namespace Library.Domain;

/// <summary>
/// Facts the write model publishes for the read side. Events carry the data their
/// consumers need (event-carried state transfer): <see cref="BookBorrowed"/> includes
/// the title so projections never have to query the write model.
/// </summary>
public abstract record DomainEvent(DateTimeOffset OccurredAt);

public sealed record BookAdded(Isbn Isbn, string Title, string Author, int Copies, DateTimeOffset OccurredAt)
    : DomainEvent(OccurredAt);

public sealed record CopiesAdded(Isbn Isbn, int Added, int TotalCopies, DateTimeOffset OccurredAt)
    : DomainEvent(OccurredAt);

public sealed record MemberRegistered(MemberId MemberId, string Name, int LoanLimit, DateTimeOffset OccurredAt)
    : DomainEvent(OccurredAt);

public sealed record BookBorrowed(LoanId LoanId, MemberId MemberId, Isbn Isbn, string Title, DateOnly DueOn, DateTimeOffset OccurredAt)
    : DomainEvent(OccurredAt);

public sealed record LoanRenewed(LoanId LoanId, MemberId MemberId, Isbn Isbn, DateOnly NewDueOn, int Renewals, DateTimeOffset OccurredAt)
    : DomainEvent(OccurredAt);

public sealed record BookReturned(LoanId LoanId, MemberId MemberId, Isbn Isbn, int DaysLate, decimal Fine, DateTimeOffset OccurredAt)
    : DomainEvent(OccurredAt);
