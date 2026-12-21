using Library.Domain;
using Library.Infrastructure;
using Library.Messaging;
using Library.ReadModel;
using Library.WriteModel;
using Xunit;
using static Library.Tests.TestData;

namespace Library.Tests;

public class ProjectionTests
{
    private static readonly LoanId Loan1 = new(Guid.Parse("00000000-0000-0000-0000-000000000001"));
    private static readonly LoanId Loan2 = new(Guid.Parse("00000000-0000-0000-0000-000000000002"));
    private static readonly MemberId Ada = MemberIdOf("ADA-1");

    private static readonly EventEnvelope[] History =
    [
        At(1, new BookAdded(IsbnOf(CleanCode), "Clean Code", "Robert C. Martin", 2, Start)),
        At(2, new MemberRegistered(Ada, "Ada Lovelace", 2, Start)),
        At(3, new BookBorrowed(Loan1, Ada, IsbnOf(CleanCode), "Clean Code", new DateOnly(2026, 3, 16), Start)),
        At(4, new CopiesAdded(IsbnOf(CleanCode), 3, 5, Start)),
        At(5, new LoanRenewed(Loan1, Ada, IsbnOf(CleanCode), new DateOnly(2026, 3, 30), 1, Start)),
        At(6, new BookAdded(IsbnOf(Ddia), "DDIA", "Martin Kleppmann", 1, Start)),
        At(7, new BookBorrowed(Loan2, Ada, IsbnOf(Ddia), "DDIA", new DateOnly(2026, 3, 20), Start)),
        At(8, new BookReturned(Loan1, Ada, IsbnOf(CleanCode), 2, 1.0m, Start)),
    ];

    [Fact]
    public void Catalog_tracks_availability_and_popularity()
    {
        var catalog = Replay(new CatalogProjection());

        Assert.Equal(new BookAvailabilityView(CleanCode, "Clean Code", "Robert C. Martin", 5, 5, 1), catalog.Current.State[CleanCode]);
        Assert.Equal(0, catalog.Current.State[Ddia].Available);
        Assert.Equal(8, catalog.Position);
    }

    [Fact]
    public void Member_loans_follow_borrow_renew_and_return()
    {
        var view = Replay(new MemberLoansProjection()).Current.State["ADA-1"];

        var open = Assert.Single(view.Loans);
        Assert.Equal(Loan2.Value, open.LoanId);
        Assert.Equal(2, view.LifetimeLoans);
        Assert.Equal(1.0m, view.FinesCharged);
        Assert.Equal(1, view.RemainingAllowance);
    }

    [Fact]
    public void Due_date_index_is_ordered_and_reflects_renewals()
    {
        var state = Replay(new DueDateProjection(), upTo: 7).Current.State;

        Assert.Equal([Loan2.Value, Loan1.Value], state.ByDue.Select(e => e.LoanId));
        Assert.Equal("Ada Lovelace", state.ByDue.Min!.MemberName);
        Assert.Equal(new DateOnly(2026, 3, 30), state.ByLoan[Loan1.Value].DueOn);
    }

    [Fact]
    public void Redelivered_events_are_ignored()
    {
        var catalog = Replay(new CatalogProjection());
        var before = catalog.Current;

        catalog.Apply(History[2]);
        catalog.Apply(History[^1]);

        Assert.Same(before, catalog.Current);
    }

    [Fact]
    public void A_failing_event_leaves_state_and_checkpoint_untouched()
    {
        var catalog = new CatalogProjection();
        catalog.Apply(History[0]);
        var before = catalog.Current;

        // A return for a book the projection has never seen means the log is corrupt.
        Assert.Throws<InvalidOperationException>(() => catalog.Apply(At(2, new BookReturned(Loan1, Ada, IsbnOf(Ddia), 0, 0, Start))));

        Assert.Same(before, catalog.Current);
    }

    [Fact]
    public void Reset_returns_to_the_empty_state()
    {
        var members = Replay(new MemberLoansProjection());
        members.Reset();

        Assert.Equal(0, members.Position);
        Assert.Empty(members.Current.State);
    }

    private static TProjection Replay<TProjection>(TProjection projection, int upTo = int.MaxValue)
        where TProjection : IProjection
    {
        foreach (var envelope in History.Where(e => e.Position <= upTo))
        {
            projection.Apply(envelope);
        }

        return projection;
    }
}

public class ProjectionEngineTests
{
    private readonly InMemoryWriteDatabase _db = new();

    [Fact]
    public async Task Catch_up_applies_the_log_in_batches()
    {
        await SeedBooksAsync(5);
        var catalog = new CatalogProjection();
        using var engine = new ProjectionEngine(_db, [catalog], new ProjectionEngineOptions(BatchSize: 2));

        Assert.Equal(5, await engine.CatchUpAsync());
        Assert.Equal(5, catalog.Current.State.Count);
        Assert.Equal(0, await engine.CatchUpAsync());
    }

    [Fact]
    public async Task A_faulty_projection_is_quarantined_while_others_continue()
    {
        await SeedBooksAsync(3);
        var catalog = new CatalogProjection();
        var broken = new ExplodingProjection(explodeAt: 2);
        using var engine = new ProjectionEngine(_db, [broken, catalog]);

        await engine.CatchUpAsync();

        Assert.Equal(3, catalog.Position);
        var status = engine.Status.Single(s => s.Name == "exploding");
        Assert.Equal(1, status.Position);
        Assert.Equal(2, status.Lag);
        Assert.StartsWith("Failed at position 2 (BookAdded): boom", status.Fault);

        broken.ExplodeAt = long.MaxValue;
        await engine.RebuildAsync(broken);
        Assert.Null(engine.Status.Single(s => s.Name == "exploding").Fault);
        Assert.Equal(3, broken.Position);
    }

    [Fact]
    public async Task Rebuild_reproduces_the_live_state()
    {
        await using var library = NewLibrary(new ManualClock(Start));
        await SeedAsync(library.Commands);
        await library.Commands.SendAsync(new BorrowBook(Guid.NewGuid(), "ADA-1", CleanCode));
        await library.Projections.CatchUpAsync();
        var live = library.MemberLoans.Current;

        await library.Projections.RebuildAsync(library.MemberLoans);

        Assert.NotSame(live, library.MemberLoans.Current);
        Assert.Equal(live.Position, library.MemberLoans.Current.Position);
        Assert.Equal(Describe(live.State), Describe(library.MemberLoans.Current.State));
    }

    [Fact]
    public async Task Wait_returns_as_soon_as_the_position_is_reached_or_after_the_timeout()
    {
        await SeedBooksAsync(2);
        var catalog = new CatalogProjection();
        using var engine = new ProjectionEngine(_db, [catalog]);

        var stale = await engine.WaitForAsync(catalog, 2, TimeSpan.FromMilliseconds(50));
        Assert.Equal(0, stale.Position);

        var waiting = engine.WaitForAsync(catalog, 2, TimeSpan.FromSeconds(10));
        await engine.CatchUpAsync();
        Assert.Equal(2, (await waiting.WaitAsync(TimeSpan.FromSeconds(5))).Position);
    }

    [Fact]
    public async Task Background_loop_follows_new_writes()
    {
        var catalog = new CatalogProjection();
        using var engine = new ProjectionEngine(_db, [catalog]);
        using var stop = new CancellationTokenSource();
        var loop = Task.Run(() => engine.RunAsync(stop.Token));

        await SeedBooksAsync(1);
        Assert.Equal(1, (await engine.WaitForAsync(catalog, 1, TimeSpan.FromSeconds(5))).Position);
        await SeedBooksAsync(1, offset: 1);
        Assert.Equal(2, (await engine.WaitForAsync(catalog, 2, TimeSpan.FromSeconds(5))).Position);

        await stop.CancelAsync();
        try
        {
            await loop;
        }
        catch (OperationCanceledException)
        {
            // The loop may stop by observing the token or by a cancelled wait.
        }

        Assert.True(loop.IsCompleted);
    }

    [Fact]
    public void Projection_names_must_be_unique() =>
        Assert.Throws<ArgumentException>(() => new ProjectionEngine(_db, [new CatalogProjection(), new CatalogProjection()]));

    private static string Describe(IEnumerable<KeyValuePair<string, MemberLoansView>> state) =>
        string.Join("|", state.OrderBy(kv => kv.Key, StringComparer.Ordinal).Select(kv =>
            $"{kv.Value with { Loans = [] }}:{string.Join(",", kv.Value.Loans)}"));

    private async Task SeedBooksAsync(int count, int offset = 0)
    {
        string[] isbns = [CleanCode, DesignPatterns, Ddia, "9780134757599", "9780321125217"];
        foreach (var isbn in isbns.Skip(offset).Take(count))
        {
            await _db.SaveAsync([Book.Add(IsbnOf(isbn), $"Book {isbn}", "Author", 1, Start)], CancellationToken.None);
        }
    }

    private sealed class ExplodingProjection(long explodeAt) : Projection<string>("")
    {
        public long ExplodeAt { get; set; } = explodeAt;

        public override string Name => "exploding";

        protected override string Evolve(string state, EventEnvelope envelope) =>
            envelope.Position == ExplodeAt ? throw new InvalidOperationException("boom") : state + envelope.Position;
    }
}
