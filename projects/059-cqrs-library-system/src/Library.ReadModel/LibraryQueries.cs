using Library.Messaging;

namespace Library.ReadModel;

// Every query takes an optional MinPosition: pass a CommandResult.Position to read your
// own write. The default (0) means "whatever the read model has now" and never waits.

public sealed record GetBook(string Isbn, long MinPosition = 0) : IQuery<ReadResult<BookAvailabilityView?>>;

public sealed record SearchCatalog(string? Text = null, bool AvailableOnly = false, int PageNumber = 1, int PageSize = 20, long MinPosition = 0)
    : IQuery<ReadResult<Page<BookAvailabilityView>>>;

public sealed record GetPopularBooks(int Top = 5, long MinPosition = 0) : IQuery<ReadResult<IReadOnlyList<BookAvailabilityView>>>;

public sealed record GetMemberLoans(string MemberId, long MinPosition = 0) : IQuery<ReadResult<MemberLoansView?>>;

/// <summary>Loans whose due date is before today (as of the query, not the projection).</summary>
public sealed record GetOverdueLoans(int Limit = 50, long MinPosition = 0) : IQuery<ReadResult<IReadOnlyList<OverdueLoanView>>>;
