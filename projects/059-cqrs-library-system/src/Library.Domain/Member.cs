using System.Collections.Immutable;

namespace Library.Domain;

public sealed record Loan(LoanId Id, Isbn Isbn, DateOnly DueOn, int Renewals)
{
    public bool IsOverdueOn(DateOnly today) => today > DueOn;
}

public sealed record MemberState(MemberId Id, string Name, int LoanLimit, ImmutableDictionary<LoanId, Loan> Loans);

public sealed record ReturnReceipt(int DaysLate, decimal Fine);

/// <summary>
/// A library member and their open loans. Lending rules live here because they are
/// about the member (limit, overdue items, duplicates); stock is checked by the book.
/// </summary>
public sealed class Member : AggregateRoot<MemberState>
{
    public const int MaxNameLength = 100;

    private Member(MemberState state, long version)
        : base(state, version)
    {
    }

    public override string StreamId => StreamIdFor(State.Id);

    public static string StreamIdFor(MemberId id) => $"member-{id}";

    public static Member Rehydrate(MemberState state, long version) => new(state, version);

    public static Member Register(MemberId id, string name, LoanPolicy policy, DateTimeOffset now)
    {
        var trimmed = name?.Trim();
        if (string.IsNullOrEmpty(trimmed) || trimmed.Length > MaxNameLength)
        {
            throw new DomainException(DomainErrors.InvalidMember, $"Member name must be 1–{MaxNameLength} characters.");
        }

        var member = new Member(new MemberState(id, trimmed, policy.LoanLimit, ImmutableDictionary<LoanId, Loan>.Empty), version: 0);
        member.Raise(new MemberRegistered(id, trimmed, policy.LoanLimit, now));
        return member;
    }

    public Loan? FindLoan(LoanId loanId) => State.Loans.GetValueOrDefault(loanId);

    public void Borrow(Book book, LoanId loanId, LoanPolicy policy, DateTimeOffset now)
    {
        ArgumentNullException.ThrowIfNull(book);
        var today = LoanPolicy.Today(now);
        var loans = State.Loans.Values;

        if (State.Loans.ContainsKey(loanId))
        {
            throw new DomainException(DomainErrors.DuplicateLoan, $"Loan {loanId} already exists.");
        }

        if (State.Loans.Count >= State.LoanLimit)
        {
            throw new DomainException(DomainErrors.LoanLimitReached, $"{State.Name} already has {State.LoanLimit} books on loan.");
        }

        if (loans.Any(l => l.IsOverdueOn(today)))
        {
            throw new DomainException(DomainErrors.HasOverdueLoans, $"{State.Name} must return overdue books before borrowing.");
        }

        if (loans.Any(l => l.Isbn == book.State.Isbn))
        {
            throw new DomainException(DomainErrors.AlreadyBorrowed, $"{State.Name} already has '{book.State.Title}'.");
        }

        book.Lend();
        var loan = new Loan(loanId, book.State.Isbn, today.AddDays(policy.LoanPeriodDays), Renewals: 0);
        Mutate(State with { Loans = State.Loans.Add(loanId, loan) });
        Raise(new BookBorrowed(loanId, State.Id, loan.Isbn, book.State.Title, loan.DueOn, now));
    }

    public void Renew(LoanId loanId, LoanPolicy policy, DateTimeOffset now)
    {
        var loan = RequireLoan(loanId);
        var today = LoanPolicy.Today(now);

        if (loan.IsOverdueOn(today))
        {
            throw new DomainException(DomainErrors.LoanOverdue, "Overdue loans cannot be renewed; return the book instead.");
        }

        if (loan.Renewals >= policy.MaxRenewals)
        {
            throw new DomainException(DomainErrors.RenewalLimitReached, $"A loan can be renewed at most {policy.MaxRenewals} times.");
        }

        // Renewal restarts the loan period from today, never shortening the current due date.
        var candidate = today.AddDays(policy.LoanPeriodDays);
        var renewed = loan with { DueOn = candidate > loan.DueOn ? candidate : loan.DueOn, Renewals = loan.Renewals + 1 };
        Mutate(State with { Loans = State.Loans.SetItem(loanId, renewed) });
        Raise(new LoanRenewed(loanId, State.Id, loan.Isbn, renewed.DueOn, renewed.Renewals, now));
    }

    public ReturnReceipt Return(LoanId loanId, Book book, LoanPolicy policy, DateTimeOffset now)
    {
        ArgumentNullException.ThrowIfNull(book);
        var loan = RequireLoan(loanId);
        if (loan.Isbn != book.State.Isbn)
        {
            throw new DomainException(DomainErrors.WrongBook, $"Loan {loanId} is for {loan.Isbn}, not {book.State.Isbn}.");
        }

        var daysLate = Math.Max(0, LoanPolicy.Today(now).DayNumber - loan.DueOn.DayNumber);
        var receipt = new ReturnReceipt(daysLate, policy.FineFor(daysLate));

        book.TakeBack();
        Mutate(State with { Loans = State.Loans.Remove(loanId) });
        Raise(new BookReturned(loanId, State.Id, loan.Isbn, receipt.DaysLate, receipt.Fine, now));
        return receipt;
    }

    private Loan RequireLoan(LoanId loanId) =>
        FindLoan(loanId) ?? throw new DomainException(DomainErrors.LoanNotFound, $"{State.Name} has no loan {loanId}.");
}
