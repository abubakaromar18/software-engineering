using System.Collections.Immutable;
using Library.Domain;
using Library.Messaging;

namespace Library.ReadModel;

/// <summary>Catalogue search and availability, keyed by ISBN.</summary>
public sealed class CatalogProjection : Projection<ImmutableSortedDictionary<string, BookAvailabilityView>>
{
    public CatalogProjection()
        : base(ImmutableSortedDictionary<string, BookAvailabilityView>.Empty.WithComparers(StringComparer.Ordinal))
    {
    }

    public override string Name => "catalog";

    protected override ImmutableSortedDictionary<string, BookAvailabilityView> Evolve(
        ImmutableSortedDictionary<string, BookAvailabilityView> state, EventEnvelope envelope)
    {
        ArgumentNullException.ThrowIfNull(state);
        ArgumentNullException.ThrowIfNull(envelope);
        return envelope.Event switch
        {
            BookAdded e => state.Add(e.Isbn.Value, new(e.Isbn.Value, e.Title, e.Author, e.Copies, e.Copies, TimesBorrowed: 0)),
            CopiesAdded e => Update(state, e.Isbn, v => v with { TotalCopies = e.TotalCopies, Available = v.Available + e.Added }),
            BookBorrowed e => Update(state, e.Isbn, v => v with { Available = v.Available - 1, TimesBorrowed = v.TimesBorrowed + 1 }),
            BookReturned e => Update(state, e.Isbn, v => v with { Available = v.Available + 1 }),
            _ => state,
        };
    }

    private static ImmutableSortedDictionary<string, BookAvailabilityView> Update(
        ImmutableSortedDictionary<string, BookAvailabilityView> state, Isbn isbn, Func<BookAvailabilityView, BookAvailabilityView> change) =>
        state.SetItem(isbn.Value, change(Require(state, isbn.Value)));

    private static BookAvailabilityView Require(ImmutableSortedDictionary<string, BookAvailabilityView> state, string isbn) =>
        state.TryGetValue(isbn, out var view)
            ? view
            : throw new InvalidOperationException($"Event refers to unknown book {isbn}; the log is out of order or corrupt.");
}

/// <summary>"My account" page: a member's open loans and history, keyed by member id.</summary>
public sealed class MemberLoansProjection : Projection<ImmutableDictionary<string, MemberLoansView>>
{
    public MemberLoansProjection()
        : base(ImmutableDictionary<string, MemberLoansView>.Empty)
    {
    }

    public override string Name => "member-loans";

    protected override ImmutableDictionary<string, MemberLoansView> Evolve(ImmutableDictionary<string, MemberLoansView> state, EventEnvelope envelope)
    {
        ArgumentNullException.ThrowIfNull(state);
        ArgumentNullException.ThrowIfNull(envelope);
        return envelope.Event switch
        {
            MemberRegistered e => state.Add(e.MemberId.Value, new(e.MemberId.Value, e.Name, e.LoanLimit, [], LifetimeLoans: 0, FinesCharged: 0m)),
            BookBorrowed e => Update(state, e.MemberId, v => v with
            {
                Loans = v.Loans.Add(new(e.LoanId.Value, e.Isbn.Value, e.Title, e.DueOn, Renewals: 0)),
                LifetimeLoans = v.LifetimeLoans + 1,
            }),
            LoanRenewed e => Update(state, e.MemberId, v => v with
            {
                Loans = v.Loans.ConvertAll(l => l.LoanId == e.LoanId.Value ? l with { DueOn = e.NewDueOn, Renewals = e.Renewals } : l),
            }),
            BookReturned e => Update(state, e.MemberId, v => v with
            {
                Loans = v.Loans.RemoveAll(l => l.LoanId == e.LoanId.Value),
                FinesCharged = v.FinesCharged + e.Fine,
            }),
            _ => state,
        };
    }

    private static ImmutableDictionary<string, MemberLoansView> Update(
        ImmutableDictionary<string, MemberLoansView> state, MemberId id, Func<MemberLoansView, MemberLoansView> change) =>
        state.TryGetValue(id.Value, out var view)
            ? state.SetItem(id.Value, change(view))
            : throw new InvalidOperationException($"Event refers to unknown member {id}; the log is out of order or corrupt.");
}

/// <summary>
/// Open loans ordered by due date, so "what is overdue today?" is a prefix scan rather
/// than a scan of every member. Keeps its own private lookup of member names: a
/// projection may maintain whatever tables it needs, but never reads another projection.
/// </summary>
public sealed class DueDateProjection : Projection<DueDateProjection.DueDateState>
{
    private static readonly IComparer<DueEntry> ByDueDate = Comparer<DueEntry>.Create((a, b) =>
    {
        var byDate = a.DueOn.CompareTo(b.DueOn);
        return byDate != 0 ? byDate : a.LoanId.CompareTo(b.LoanId);
    });

    public DueDateProjection()
        : base(new(ImmutableSortedSet.Create(ByDueDate), ImmutableDictionary<Guid, DueEntry>.Empty, ImmutableDictionary<string, string>.Empty))
    {
    }

    public override string Name => "due-dates";

    protected override DueDateState Evolve(DueDateState state, EventEnvelope envelope)
    {
        ArgumentNullException.ThrowIfNull(state);
        ArgumentNullException.ThrowIfNull(envelope);
        switch (envelope.Event)
        {
            case MemberRegistered e:
                return state with { MemberNames = state.MemberNames.SetItem(e.MemberId.Value, e.Name) };

            case BookBorrowed e:
                var entry = new DueEntry(e.DueOn, e.LoanId.Value, e.MemberId.Value, state.MemberNames.GetValueOrDefault(e.MemberId.Value, "?"), e.Isbn.Value, e.Title);
                return state with { ByDue = state.ByDue.Add(entry), ByLoan = state.ByLoan.Add(entry.LoanId, entry) };

            case LoanRenewed e when state.ByLoan.TryGetValue(e.LoanId.Value, out var old):
                var renewed = old with { DueOn = e.NewDueOn };
                return state with { ByDue = state.ByDue.Remove(old).Add(renewed), ByLoan = state.ByLoan.SetItem(old.LoanId, renewed) };

            case BookReturned e when state.ByLoan.TryGetValue(e.LoanId.Value, out var returned):
                return state with { ByDue = state.ByDue.Remove(returned), ByLoan = state.ByLoan.Remove(returned.LoanId) };

            default:
                return state;
        }
    }

    public sealed record DueEntry(DateOnly DueOn, Guid LoanId, string MemberId, string MemberName, string Isbn, string Title);

    public sealed record DueDateState(
        ImmutableSortedSet<DueEntry> ByDue,
        ImmutableDictionary<Guid, DueEntry> ByLoan,
        ImmutableDictionary<string, string> MemberNames);
}
