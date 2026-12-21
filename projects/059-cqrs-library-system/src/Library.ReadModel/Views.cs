using System.Collections.Immutable;

namespace Library.ReadModel;

// Views are denormalised, query-shaped records: each answers a screen's question with a
// single lookup and no joins. They use strings, not domain value objects, because they
// are the read side's public contract and must not depend on write-model types.

public sealed record BookAvailabilityView(string Isbn, string Title, string Author, int TotalCopies, int Available, int TimesBorrowed);

public sealed record ActiveLoanView(Guid LoanId, string Isbn, string Title, DateOnly DueOn, int Renewals);

public sealed record MemberLoansView(
    string MemberId,
    string Name,
    int LoanLimit,
    ImmutableList<ActiveLoanView> Loans,
    int LifetimeLoans,
    decimal FinesCharged)
{
    public int RemainingAllowance => LoanLimit - Loans.Count;
}

public sealed record OverdueLoanView(Guid LoanId, string MemberId, string MemberName, string Isbn, string Title, DateOnly DueOn, int DaysOverdue);

public sealed record Page<T>(IReadOnlyList<T> Items, int PageNumber, int PageSize, int TotalCount)
{
    public int TotalPages => (TotalCount + PageSize - 1) / PageSize;
}

/// <summary>
/// A query answer plus how fresh it is. <see cref="IsStale"/> means the projection had not
/// yet reached the caller's <c>MinPosition</c> when the wait timed out; the caller decides
/// whether to show it ("updating…") or retry.
/// </summary>
public sealed record ReadResult<T>(T Value, long AsOfPosition, bool IsStale);
