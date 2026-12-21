namespace Library.Domain;

/// <summary>Configurable lending rules. Validated once, at construction.</summary>
public sealed record LoanPolicy
{
    public LoanPolicy(int loanPeriodDays, int maxRenewals, int loanLimit, decimal finePerDay, decimal maxFine)
    {
        ArgumentOutOfRangeException.ThrowIfLessThan(loanPeriodDays, 1);
        ArgumentOutOfRangeException.ThrowIfNegative(maxRenewals);
        ArgumentOutOfRangeException.ThrowIfLessThan(loanLimit, 1);
        ArgumentOutOfRangeException.ThrowIfNegative(finePerDay);
        ArgumentOutOfRangeException.ThrowIfLessThan(maxFine, finePerDay);

        LoanPeriodDays = loanPeriodDays;
        MaxRenewals = maxRenewals;
        LoanLimit = loanLimit;
        FinePerDay = finePerDay;
        MaxFine = maxFine;
    }

    public static LoanPolicy Default { get; } = new(loanPeriodDays: 14, maxRenewals: 2, loanLimit: 5, finePerDay: 0.25m, maxFine: 10m);

    public int LoanPeriodDays { get; }

    public int MaxRenewals { get; }

    public int LoanLimit { get; }

    public decimal FinePerDay { get; }

    public decimal MaxFine { get; }

    public decimal FineFor(int daysLate) => Math.Min(daysLate * FinePerDay, MaxFine);

    /// <summary>The library's calendar day. UTC keeps the demo deterministic; a real system would use a branch time zone.</summary>
    public static DateOnly Today(DateTimeOffset now) => DateOnly.FromDateTime(now.UtcDateTime);
}
