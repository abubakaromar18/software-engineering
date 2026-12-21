using System.Globalization;
using Library.Domain;
using Library.Infrastructure;
using Library.Messaging;
using Library.ReadModel;
using Library.WriteModel;

// A scripted walk through the system: commands go to the write side, queries read the
// projections, and the gap between the two is made visible on purpose.
CultureInfo.DefaultThreadCurrentCulture = CultureInfo.InvariantCulture;
var clock = new ManualClock(new DateTimeOffset(2026, 12, 1, 9, 0, 0, TimeSpan.Zero));
await using var library = LibrarySystem.Create(clock, new LibraryOptions
{
    Policy = new LoanPolicy(loanPeriodDays: 14, maxRenewals: 1, loanLimit: 2, finePerDay: 0.25m, maxFine: 5m),
});

Section("1. Commands write; the read model has not caught up yet");
await library.Commands.SendAsync(new AddBook("978-0-13-235088-4", "Clean Code", "Robert C. Martin", 2));
await library.Commands.SendAsync(new AddBook("0-201-63361-2", "Design Patterns", "Gamma, Helm, Johnson, Vlissides", 1));
await library.Commands.SendAsync(new AddBook("978-1-4493-7332-0", "Designing Data-Intensive Applications", "Martin Kleppmann", 3));
await library.Commands.SendAsync(new RegisterMember("ADA-001", "Ada Lovelace"));
var last = await library.Commands.SendAsync(new RegisterMember("ALAN-002", "Alan Turing"));
Console.WriteLine($"Write side is at log position {last.Position}.");

var early = await library.Queries.SendAsync(new SearchCatalog());
Console.WriteLine($"Catalog query (no MinPosition): {early.Value.TotalCount} books, as of position {early.AsOfPosition}.");

library.StartProjections();
var fresh = await library.Queries.SendAsync(new SearchCatalog(MinPosition: last.Position));
Console.WriteLine($"Catalog query (MinPosition {last.Position}): {fresh.Value.TotalCount} books, as of position {fresh.AsOfPosition}, stale: {fresh.IsStale}.");
PrintCatalog(fresh.Value.Items);

Section("2. Borrowing: business rules run on the write side only");
var adaCleanCode = Guid.NewGuid();
await library.Commands.SendAsync(new BorrowBook(adaCleanCode, "ADA-001", "9780132350884"));
await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ADA-001", "9780201633610"));
await Try(() => library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ADA-001", "9781449373320")));
await Try(() => library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ALAN-002", "9780201633610")));
await Try(() => library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ALAN-002", "not-an-isbn")));
var alanLoan = Guid.NewGuid();
var borrowed = await library.Commands.SendAsync(new BorrowBook(alanLoan, "ALAN-002", "9780132350884"));

var ada = await library.Queries.SendAsync(new GetMemberLoans("ada-001", borrowed.Position));
PrintMember(ada.Value!);

Section("3. Time passes: overdue loans are computed at query time");
clock.Advance(TimeSpan.FromDays(10));
var renewed = await library.Commands.SendAsync(new RenewLoan("ALAN-002", alanLoan));
Console.WriteLine("Alan renewed his loan on day 10.");
clock.Advance(TimeSpan.FromDays(9));
var overdue = await library.Queries.SendAsync(new GetOverdueLoans(MinPosition: renewed.Position));
Console.WriteLine($"Overdue on {LoanPolicy.Today(clock.GetUtcNow()):yyyy-MM-dd}:");
foreach (var loan in overdue.Value)
{
    Console.WriteLine($"  {loan.MemberName,-14} {loan.Title,-20} due {loan.DueOn:yyyy-MM-dd}  {loan.DaysOverdue} days late");
}

var returned = await library.Commands.SendAsync(new ReturnBook("ADA-001", adaCleanCode));
ada = await library.Queries.SendAsync(new GetMemberLoans("ADA-001", returned.Position));
Console.WriteLine($"Ada returned Clean Code; fines charged so far: {ada.Value!.FinesCharged:0.00}");

Section("4. Rebuild a projection from the log");
var before = (await library.Queries.SendAsync(new GetPopularBooks(MinPosition: returned.Position))).Value;
await library.Projections.RebuildAsync(library.Catalog);
var after = (await library.Queries.SendAsync(new GetPopularBooks(MinPosition: returned.Position))).Value;
Console.WriteLine($"Popular books identical after rebuild: {before.SequenceEqual(after)}");
PrintCatalog(after);

Section("5. Projection health");
foreach (var status in library.Projections.Status)
{
    Console.WriteLine($"  {status.Name,-13} position {status.Position,3}  lag {status.Lag}  {status.Fault ?? "healthy"}");
}

static void Section(string title) => Console.WriteLine($"\n== {title}");

static async Task Try(Func<Task> action)
{
    try
    {
        await action();
    }
    catch (DomainException ex)
    {
        Console.WriteLine($"  rejected [{ex.Code}]: {ex.Message}");
    }
    catch (ValidationException ex)
    {
        Console.WriteLine($"  invalid: {string.Join("; ", ex.Errors)}");
    }
}

static void PrintCatalog(IEnumerable<BookAvailabilityView> books)
{
    foreach (var book in books)
    {
        Console.WriteLine($"  {book.Isbn}  {book.Title,-40} {book.Available}/{book.TotalCopies} available, borrowed {book.TimesBorrowed}x");
    }
}

static void PrintMember(MemberLoansView member)
{
    Console.WriteLine($"{member.Name}: {member.Loans.Count} of {member.LoanLimit} loans");
    foreach (var loan in member.Loans)
    {
        Console.WriteLine($"  {loan.Title,-20} due {loan.DueOn:yyyy-MM-dd}");
    }
}
