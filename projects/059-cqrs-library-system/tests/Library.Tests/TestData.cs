using Library.Domain;
using Library.Infrastructure;
using Library.Messaging;
using Library.WriteModel;

namespace Library.Tests;

/// <summary>Shared fixtures: valid ISBNs, a fixed start date, and a seeded library.</summary>
internal static class TestData
{
    public const string CleanCode = "9780132350884";
    public const string DesignPatterns = "9780201633610";
    public const string Ddia = "9781449373320";

    public static readonly DateTimeOffset Start = new(2026, 3, 2, 10, 0, 0, TimeSpan.Zero);

    public static LoanPolicy Policy { get; } = new(loanPeriodDays: 14, maxRenewals: 1, loanLimit: 2, finePerDay: 0.5m, maxFine: 5m);

    public static Isbn IsbnOf(string value) => Isbn.Parse(value);

    public static MemberId MemberIdOf(string value) => MemberId.Parse(value);

    public static LibrarySystem NewLibrary(ManualClock clock) =>
        LibrarySystem.Create(clock, new LibraryOptions { Policy = Policy, ConsistencyTimeout = TimeSpan.FromMilliseconds(200) });

    /// <summary>Three titles (2, 1 and 3 copies) and two members.</summary>
    public static async Task<long> SeedAsync(CommandBus commands)
    {
        await commands.SendAsync(new AddBook(CleanCode, "Clean Code", "Robert C. Martin", 2));
        await commands.SendAsync(new AddBook(DesignPatterns, "Design Patterns", "Erich Gamma", 1));
        await commands.SendAsync(new AddBook(Ddia, "Designing Data-Intensive Applications", "Martin Kleppmann", 3));
        await commands.SendAsync(new RegisterMember("ADA-1", "Ada Lovelace"));
        return (await commands.SendAsync(new RegisterMember("ALAN-2", "Alan Turing"))).Position;
    }

    public static EventEnvelope At(long position, DomainEvent domainEvent) => new(position, "test", domainEvent);
}
