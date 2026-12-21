using Library.Domain;
using Library.Infrastructure;
using Library.WriteModel;
using Xunit;
using static Library.Tests.TestData;

namespace Library.Tests;

public class WriteDatabaseTests
{
    private readonly InMemoryWriteDatabase _db = new();
    private readonly CancellationToken _ct = CancellationToken.None;

    [Fact]
    public async Task Saves_state_bump_versions_and_append_events_in_order()
    {
        var book = Book.Add(IsbnOf(CleanCode), "Clean Code", "Robert C. Martin", 2, Start);
        var member = Member.Register(MemberIdOf("ADA-1"), "Ada", Policy, Start);

        Assert.Equal(2, await _db.SaveAsync([book, member], _ct));

        var loaded = await _db.FindBookAsync(IsbnOf(CleanCode), _ct);
        Assert.Equal(1, loaded!.Version);
        Assert.Equal(book.State, loaded.State);
        var events = await _db.ReadAfterAsync(0, 10, _ct);
        Assert.Equal([1L, 2L], events.Select(e => e.Position));
        Assert.Equal(["book-9780132350884", "member-ADA-1"], events.Select(e => e.StreamId));
    }

    [Fact]
    public async Task A_stale_version_is_rejected_and_nothing_is_written()
    {
        await _db.SaveAsync([Book.Add(IsbnOf(CleanCode), "Clean Code", "R", 2, Start), Book.Add(IsbnOf(Ddia), "DDIA", "K", 2, Start)], _ct);
        var first = (await _db.FindBookAsync(IsbnOf(CleanCode), _ct))!;
        var second = (await _db.FindBookAsync(IsbnOf(CleanCode), _ct))!;
        var other = (await _db.FindBookAsync(IsbnOf(Ddia), _ct))!;

        first.AddCopies(1, Start);
        await _db.SaveAsync([first], _ct);

        second.AddCopies(5, Start);
        other.AddCopies(5, Start);
        await Assert.ThrowsAsync<ConcurrencyException>(() => _db.SaveAsync([other, second], _ct));

        Assert.Equal(2, (await _db.FindBookAsync(IsbnOf(Ddia), _ct))!.State.TotalCopies);
        Assert.Equal(3, _db.LastPosition);
    }

    [Fact]
    public async Task Creating_an_existing_aggregate_is_a_conflict()
    {
        await _db.SaveAsync([Book.Add(IsbnOf(CleanCode), "Clean Code", "R", 1, Start)], _ct);

        await Assert.ThrowsAsync<ConcurrencyException>(() => _db.SaveAsync([Book.Add(IsbnOf(CleanCode), "Dup", "R", 1, Start)], _ct));
    }

    [Fact]
    public async Task Unsaved_changes_never_leak_into_the_store()
    {
        await _db.SaveAsync([Book.Add(IsbnOf(CleanCode), "Clean Code", "R", 1, Start)], _ct);
        var loaded = (await _db.FindBookAsync(IsbnOf(CleanCode), _ct))!;

        loaded.AddCopies(10, Start);

        Assert.Equal(1, (await _db.FindBookAsync(IsbnOf(CleanCode), _ct))!.State.TotalCopies);
    }

    [Fact]
    public async Task Unchanged_aggregates_are_skipped()
    {
        await _db.SaveAsync([Book.Add(IsbnOf(CleanCode), "Clean Code", "R", 1, Start)], _ct);
        var loaded = (await _db.FindBookAsync(IsbnOf(CleanCode), _ct))!;

        Assert.Equal(1, await _db.SaveAsync([loaded], _ct));
        Assert.Equal(1, (await _db.FindBookAsync(IsbnOf(CleanCode), _ct))!.Version);
    }

    [Fact]
    public async Task Reads_page_through_the_log_and_waiters_wake_on_append()
    {
        var waiting = _db.WaitForEventsAfterAsync(0, _ct);
        Assert.False(waiting.IsCompleted);

        await _db.SaveAsync([Book.Add(IsbnOf(CleanCode), "A", "R", 1, Start), Book.Add(IsbnOf(Ddia), "B", "R", 1, Start)], _ct);
        await waiting.WaitAsync(TimeSpan.FromSeconds(5));

        Assert.Equal(2, Assert.Single(await _db.ReadAfterAsync(1, 10, _ct)).Position);
        Assert.Single(await _db.ReadAfterAsync(0, 1, _ct));
        Assert.Empty(await _db.ReadAfterAsync(2, 10, _ct));
    }
}
