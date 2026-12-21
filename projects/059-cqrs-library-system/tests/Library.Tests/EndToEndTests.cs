using System.Reflection;
using Library.Domain;
using Library.Infrastructure;
using Library.Messaging;
using Library.ReadModel;
using Library.WriteModel;
using Xunit;
using static Library.Tests.TestData;

namespace Library.Tests;

/// <summary>Commands in, queries out, through the composed system.</summary>
public class EndToEndTests
{
    private readonly ManualClock _clock = new(Start);

    [Fact]
    public async Task Queries_are_eventually_consistent_until_asked_for_a_position()
    {
        await using var library = NewLibrary(_clock);
        var position = await SeedAsync(library.Commands);

        var stale = await library.Queries.SendAsync(new SearchCatalog());
        Assert.Equal(0, stale.Value.TotalCount);
        Assert.False(stale.IsStale);

        var timedOut = await library.Queries.SendAsync(new SearchCatalog(MinPosition: position));
        Assert.True(timedOut.IsStale);

        library.StartProjections();
        var fresh = await library.Queries.SendAsync(new SearchCatalog(MinPosition: position));
        Assert.False(fresh.IsStale);
        Assert.Equal(3, fresh.Value.TotalCount);
        Assert.Equal(position, fresh.AsOfPosition);
    }

    [Fact]
    public async Task Read_your_own_writes_after_borrowing()
    {
        await using var library = NewLibrary(_clock);
        library.StartProjections();
        await SeedAsync(library.Commands);
        var loanId = Guid.NewGuid();

        var result = await library.Commands.SendAsync(new BorrowBook(loanId, "ada-1", "978-0-13-235088-4"));

        var member = (await library.Queries.SendAsync(new GetMemberLoans("ADA-1", result.Position))).Value!;
        Assert.Equal(loanId, Assert.Single(member.Loans).LoanId);
        var book = (await library.Queries.SendAsync(new GetBook("0132350882", result.Position))).Value!;
        Assert.Equal(1, book.Available);
    }

    [Fact]
    public async Task Search_filters_and_pages()
    {
        await using var library = NewLibrary(_clock);
        library.StartProjections();
        await SeedAsync(library.Commands);
        var last = await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ADA-1", DesignPatterns));

        var design = (await library.Queries.SendAsync(new SearchCatalog("design", MinPosition: last.Position))).Value;
        Assert.Equal(["Design Patterns", "Designing Data-Intensive Applications"], design.Items.Select(b => b.Title));

        var available = (await library.Queries.SendAsync(new SearchCatalog("design", AvailableOnly: true, MinPosition: last.Position))).Value;
        Assert.Equal("Designing Data-Intensive Applications", Assert.Single(available.Items).Title);

        var page2 = (await library.Queries.SendAsync(new SearchCatalog(PageNumber: 2, PageSize: 2, MinPosition: last.Position))).Value;
        Assert.Equal(3, page2.TotalCount);
        Assert.Equal(2, page2.TotalPages);
        Assert.Equal("Designing Data-Intensive Applications", Assert.Single(page2.Items).Title);

        await Assert.ThrowsAsync<ArgumentOutOfRangeException>(() => library.Queries.SendAsync(new SearchCatalog(PageSize: 1000)));
    }

    [Fact]
    public async Task Overdue_is_computed_from_the_query_time_clock()
    {
        await using var library = NewLibrary(_clock);
        library.StartProjections();
        await SeedAsync(library.Commands);
        await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ADA-1", CleanCode));
        _clock.Advance(TimeSpan.FromDays(3));
        var last = await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ALAN-2", Ddia));

        Assert.Empty((await library.Queries.SendAsync(new GetOverdueLoans(MinPosition: last.Position))).Value);

        _clock.Advance(TimeSpan.FromDays(20));
        var overdue = (await library.Queries.SendAsync(new GetOverdueLoans())).Value;

        Assert.Equal(["Ada Lovelace", "Alan Turing"], overdue.Select(o => o.MemberName));
        Assert.Equal([9, 6], overdue.Select(o => o.DaysOverdue));
    }

    [Fact]
    public async Task Popular_books_rank_by_times_borrowed()
    {
        await using var library = NewLibrary(_clock);
        library.StartProjections();
        await SeedAsync(library.Commands);
        var adaLoan = Guid.NewGuid();
        await library.Commands.SendAsync(new BorrowBook(adaLoan, "ADA-1", Ddia));
        await library.Commands.SendAsync(new ReturnBook("ADA-1", adaLoan));
        await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ALAN-2", Ddia));
        var last = await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ADA-1", CleanCode));

        var top = (await library.Queries.SendAsync(new GetPopularBooks(Top: 5, MinPosition: last.Position))).Value;

        Assert.Equal([(Ddia, 2), (CleanCode, 1)], top.Select(b => (b.Isbn, b.TimesBorrowed)));
    }

    [Fact]
    public async Task Command_errors_surface_as_typed_exceptions()
    {
        await using var library = NewLibrary(_clock);
        await SeedAsync(library.Commands);

        var invalid = await Assert.ThrowsAsync<ValidationException>(() =>
            library.Commands.SendAsync(new AddBook("123", "", "A", 0)));
        Assert.Equal(["Isbn", "Title", "Copies"], invalid.Errors.Select(e => e.Field));

        await Assert.ThrowsAsync<NotFoundException>(() => library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "NOBODY", CleanCode)));
        var duplicate = await Assert.ThrowsAsync<DomainException>(() => library.Commands.SendAsync(new AddBook("0132350882", "Again", "A", 1)));
        Assert.Equal(DomainErrors.InvalidBook, duplicate.Code);
    }

    [Fact]
    public async Task Concurrent_borrowers_never_overbook_the_last_copies()
    {
        await using var library = NewLibrary(_clock);
        await library.Commands.SendAsync(new AddBook(Ddia, "DDIA", "Martin Kleppmann", 3));
        var members = Enumerable.Range(1, 12).Select(i => $"M-{i:00}").ToList();
        foreach (var id in members)
        {
            await library.Commands.SendAsync(new RegisterMember(id, $"Member {id}"));
        }

        var attempts = members.Select(id => Task.Run(async () =>
        {
            try
            {
                await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), id, Ddia));
                return true;
            }
            catch (DomainException ex) when (ex.Code == DomainErrors.NoCopiesAvailable)
            {
                return false;
            }
        })).ToList();
        var outcomes = await Task.WhenAll(attempts);

        Assert.Equal(3, outcomes.Count(won => won));
        var book = (await library.Database.FindBookAsync(IsbnOf(Ddia), CancellationToken.None))!;
        Assert.Equal(0, book.State.Available);
        await library.Projections.CatchUpAsync();
        Assert.Equal(3, library.Catalog.Current.State[Ddia].TimesBorrowed);
    }
}

/// <summary>The CQRS split is enforced by project references; these tests keep it that way.</summary>
public class ArchitectureTests
{
    [Fact]
    public void Read_side_does_not_depend_on_the_write_side() =>
        Assert.False(References(typeof(CatalogProjection).Assembly, "Library.WriteModel"));

    [Fact]
    public void Write_side_does_not_depend_on_the_read_side() =>
        Assert.False(References(typeof(CommandHandlers).Assembly, "Library.ReadModel"));

    [Fact]
    public void Domain_depends_only_on_the_framework() =>
        Assert.Empty(typeof(Book).Assembly.GetReferencedAssemblies().Where(a => a.Name!.StartsWith("Library.", StringComparison.Ordinal)));

    private static bool References(Assembly assembly, string name) =>
        assembly.GetReferencedAssemblies().Any(a => a.Name == name);
}
