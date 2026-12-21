using Library.Domain;

namespace Library.Messaging;

/// <summary>An event as recorded in the log. Positions are global, gap-free and start at 1.</summary>
public sealed record EventEnvelope(long Position, string StreamId, DomainEvent Event);

/// <summary>
/// The ordered stream of committed events: the only channel between the write model
/// and the read model. The write store appends to it in the same transaction as the
/// state change (a transactional outbox), so no committed change is ever missed.
/// </summary>
public interface IEventLog
{
    long LastPosition { get; }

    Task<IReadOnlyList<EventEnvelope>> ReadAfterAsync(long position, int maxCount, CancellationToken cancellationToken);

    /// <summary>Completes once an event after <paramref name="position"/> exists.</summary>
    Task WaitForEventsAfterAsync(long position, CancellationToken cancellationToken);
}
