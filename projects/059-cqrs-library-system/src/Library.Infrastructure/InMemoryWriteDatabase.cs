using Library.Domain;
using Library.Messaging;
using Library.WriteModel;

namespace Library.Infrastructure;

/// <summary>
/// The write database: current aggregate state with a version per row, plus an
/// append-only event table (the outbox). One lock stands in for a database transaction,
/// so a save either updates every row and appends every event, or does nothing.
/// Stored state is immutable, so handing it to an aggregate never aliases the store.
/// </summary>
public sealed class InMemoryWriteDatabase : IWriteStore, IEventLog
{
    private readonly object _gate = new();
    private readonly Dictionary<string, (object State, long Version)> _rows = new(StringComparer.Ordinal);
    private readonly List<EventEnvelope> _events = [];
    private TaskCompletionSource _appended = NewSignal();

    public long LastPosition
    {
        get
        {
            lock (_gate)
            {
                return _events.Count;
            }
        }
    }

    public Task<Book?> FindBookAsync(Isbn isbn, CancellationToken cancellationToken) =>
        Task.FromResult(Find<BookState>(Book.StreamIdFor(isbn)) is var (state, version) && state is not null
            ? Book.Rehydrate(state, version)
            : null);

    public Task<Member?> FindMemberAsync(MemberId id, CancellationToken cancellationToken) =>
        Task.FromResult(Find<MemberState>(Member.StreamIdFor(id)) is var (state, version) && state is not null
            ? Member.Rehydrate(state, version)
            : null);

    public Task<long> SaveAsync(IReadOnlyCollection<AggregateRoot> aggregates, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(aggregates);
        cancellationToken.ThrowIfCancellationRequested();
        var changed = aggregates.Where(a => a.HasChanges).ToList();
        if (changed.Select(a => a.StreamId).Distinct(StringComparer.Ordinal).Count() != changed.Count)
        {
            throw new ArgumentException("The same aggregate was passed twice.", nameof(aggregates));
        }

        long position;
        lock (_gate)
        {
            // Check every version before writing anything: all-or-nothing.
            foreach (var aggregate in changed)
            {
                var current = _rows.TryGetValue(aggregate.StreamId, out var row) ? row.Version : 0;
                if (current != aggregate.Version)
                {
                    throw new ConcurrencyException(aggregate.StreamId, aggregate.Version, current);
                }
            }

            foreach (var aggregate in changed)
            {
                _rows[aggregate.StreamId] = (aggregate.StateObject, aggregate.Version + 1);
                foreach (var domainEvent in aggregate.PendingEvents)
                {
                    _events.Add(new EventEnvelope(_events.Count + 1, aggregate.StreamId, domainEvent));
                }
            }

            position = _events.Count;
        }

        if (changed.Any(a => a.PendingEvents.Count > 0))
        {
            Interlocked.Exchange(ref _appended, NewSignal()).TrySetResult();
        }

        return Task.FromResult(position);
    }

    public Task<IReadOnlyList<EventEnvelope>> ReadAfterAsync(long position, int maxCount, CancellationToken cancellationToken)
    {
        ArgumentOutOfRangeException.ThrowIfNegative(position);
        ArgumentOutOfRangeException.ThrowIfLessThan(maxCount, 1);
        lock (_gate)
        {
            var start = (int)Math.Min(position, _events.Count);
            IReadOnlyList<EventEnvelope> page = _events.GetRange(start, Math.Min(maxCount, _events.Count - start));
            return Task.FromResult(page);
        }
    }

    public async Task WaitForEventsAfterAsync(long position, CancellationToken cancellationToken)
    {
        while (true)
        {
            // Grab the signal before checking, so an append in between still wakes us.
            var signal = Volatile.Read(ref _appended).Task;
            if (LastPosition > position)
            {
                return;
            }

            await signal.WaitAsync(cancellationToken);
        }
    }

    private static TaskCompletionSource NewSignal() => new(TaskCreationOptions.RunContinuationsAsynchronously);

    private (TState? State, long Version) Find<TState>(string streamId)
        where TState : class
    {
        lock (_gate)
        {
            return _rows.TryGetValue(streamId, out var row) ? ((TState)row.State, row.Version) : (null, 0);
        }
    }
}
