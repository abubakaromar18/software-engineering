using System.Collections.Immutable;
using Library.Domain;
using Library.Messaging;

namespace Library.ReadModel;

/// <summary>
/// Read-side use cases. Handlers only ever touch projections: no write store, no domain
/// logic, no locks. Each is a lookup or a scan of a pre-shaped view.
/// </summary>
public sealed class QueryHandlers :
    IQueryHandler<GetBook, ReadResult<BookAvailabilityView?>>,
    IQueryHandler<SearchCatalog, ReadResult<Page<BookAvailabilityView>>>,
    IQueryHandler<GetPopularBooks, ReadResult<IReadOnlyList<BookAvailabilityView>>>,
    IQueryHandler<GetMemberLoans, ReadResult<MemberLoansView?>>,
    IQueryHandler<GetOverdueLoans, ReadResult<IReadOnlyList<OverdueLoanView>>>
{
    public const int MaxPageSize = 100;

    private readonly ProjectionEngine _engine;
    private readonly CatalogProjection _catalog;
    private readonly MemberLoansProjection _members;
    private readonly DueDateProjection _dueDates;
    private readonly TimeProvider _clock;
    private readonly TimeSpan _consistencyTimeout;

    public QueryHandlers(
        ProjectionEngine engine,
        CatalogProjection catalog,
        MemberLoansProjection members,
        DueDateProjection dueDates,
        TimeProvider clock,
        TimeSpan consistencyTimeout)
    {
        _engine = engine ?? throw new ArgumentNullException(nameof(engine));
        _catalog = catalog ?? throw new ArgumentNullException(nameof(catalog));
        _members = members ?? throw new ArgumentNullException(nameof(members));
        _dueDates = dueDates ?? throw new ArgumentNullException(nameof(dueDates));
        _clock = clock ?? throw new ArgumentNullException(nameof(clock));
        _consistencyTimeout = consistencyTimeout;
    }

    public Task<ReadResult<BookAvailabilityView?>> HandleAsync(GetBook query, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(query);
        // Accept any ISBN spelling the write side accepts; an invalid one simply matches nothing.
        var key = Isbn.TryParse(query.Isbn, out var isbn) ? isbn.Value : null;
        return ReadAsync(_catalog, query.MinPosition, state => key is null ? null : state.GetValueOrDefault(key), cancellationToken);
    }

    public Task<ReadResult<Page<BookAvailabilityView>>> HandleAsync(SearchCatalog query, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(query);
        ArgumentOutOfRangeException.ThrowIfLessThan(query.PageNumber, 1);
        ArgumentOutOfRangeException.ThrowIfLessThan(query.PageSize, 1);
        ArgumentOutOfRangeException.ThrowIfGreaterThan(query.PageSize, MaxPageSize);

        var text = query.Text?.Trim();
        return ReadAsync(_catalog, query.MinPosition, state =>
        {
            var matches = state.Values
                .Where(b => !query.AvailableOnly || b.Available > 0)
                .Where(b => string.IsNullOrEmpty(text)
                    || b.Title.Contains(text, StringComparison.OrdinalIgnoreCase)
                    || b.Author.Contains(text, StringComparison.OrdinalIgnoreCase))
                .OrderBy(b => b.Title, StringComparer.OrdinalIgnoreCase)
                .ToList();
            var items = matches.Skip((query.PageNumber - 1) * query.PageSize).Take(query.PageSize).ToList();
            return new Page<BookAvailabilityView>(items, query.PageNumber, query.PageSize, matches.Count);
        }, cancellationToken);
    }

    public Task<ReadResult<IReadOnlyList<BookAvailabilityView>>> HandleAsync(GetPopularBooks query, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(query);
        ArgumentOutOfRangeException.ThrowIfLessThan(query.Top, 1);
        return ReadAsync<ImmutableSortedDictionary<string, BookAvailabilityView>, IReadOnlyList<BookAvailabilityView>>(_catalog, query.MinPosition, state => state.Values
            .Where(b => b.TimesBorrowed > 0)
            .OrderByDescending(b => b.TimesBorrowed)
            .ThenBy(b => b.Title, StringComparer.OrdinalIgnoreCase)
            .Take(query.Top)
            .ToList(), cancellationToken);
    }

    public Task<ReadResult<MemberLoansView?>> HandleAsync(GetMemberLoans query, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(query);
        var key = MemberId.TryParse(query.MemberId, out var id) ? id.Value : null;
        return ReadAsync(_members, query.MinPosition, state => key is null ? null : state.GetValueOrDefault(key), cancellationToken);
    }

    public Task<ReadResult<IReadOnlyList<OverdueLoanView>>> HandleAsync(GetOverdueLoans query, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(query);
        ArgumentOutOfRangeException.ThrowIfLessThan(query.Limit, 1);

        // "Overdue" depends on today's date, which the projection cannot know, so it is
        // computed at read time from the due-date index rather than stored.
        var today = LoanPolicy.Today(_clock.GetUtcNow());
        return ReadAsync<DueDateProjection.DueDateState, IReadOnlyList<OverdueLoanView>>(_dueDates, query.MinPosition, state => state.ByDue
            .TakeWhile(e => e.DueOn < today)
            .Take(query.Limit)
            .Select(e => new OverdueLoanView(e.LoanId, e.MemberId, e.MemberName, e.Isbn, e.Title, e.DueOn, today.DayNumber - e.DueOn.DayNumber))
            .ToList(), cancellationToken);
    }

    private async Task<ReadResult<TResult>> ReadAsync<TState, TResult>(
        Projection<TState> projection, long minPosition, Func<TState, TResult> select, CancellationToken cancellationToken)
        where TState : class
    {
        var snapshot = await _engine.WaitForAsync(projection, minPosition, _consistencyTimeout, cancellationToken);
        return new ReadResult<TResult>(select(snapshot.State), snapshot.Position, IsStale: snapshot.Position < minPosition);
    }
}
