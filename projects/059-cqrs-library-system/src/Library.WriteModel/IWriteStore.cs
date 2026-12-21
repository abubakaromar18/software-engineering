using Library.Domain;

namespace Library.WriteModel;

/// <summary>
/// Persistence for the write model. Optimised for loading one aggregate by id and
/// saving it consistently, never for listing or searching: that is the read model's job.
/// </summary>
public interface IWriteStore
{
    Task<Book?> FindBookAsync(Isbn isbn, CancellationToken cancellationToken);

    Task<Member?> FindMemberAsync(MemberId id, CancellationToken cancellationToken);

    /// <summary>
    /// Atomically saves every changed aggregate and appends their pending events to the
    /// event log. Each aggregate's loaded <see cref="AggregateRoot.Version"/> must still
    /// be current, or nothing is saved and <see cref="ConcurrencyException"/> is thrown.
    /// </summary>
    /// <returns>The log position after the save (the read-your-writes token).</returns>
    Task<long> SaveAsync(IReadOnlyCollection<AggregateRoot> aggregates, CancellationToken cancellationToken);
}

/// <summary>Another writer changed an aggregate between this command's load and save.</summary>
public sealed class ConcurrencyException : Exception
{
    public ConcurrencyException(string streamId, long expectedVersion, long actualVersion)
        : base($"{streamId} was modified concurrently (expected version {expectedVersion}, found {actualVersion}).") =>
        StreamId = streamId;

    public ConcurrencyException()
        : this("unknown", 0, 0)
    {
    }

    public ConcurrencyException(string message)
        : base(message) => StreamId = "unknown";

    public ConcurrencyException(string message, Exception innerException)
        : base(message, innerException) => StreamId = "unknown";

    public string StreamId { get; }
}

/// <summary>A command referred to a book or member that does not exist.</summary>
public sealed class NotFoundException : Exception
{
    public NotFoundException(string kind, string id)
        : base($"{kind} '{id}' was not found.")
    {
    }

    public NotFoundException()
        : base("The requested item was not found.")
    {
    }

    public NotFoundException(string message)
        : base(message)
    {
    }

    public NotFoundException(string message, Exception innerException)
        : base(message, innerException)
    {
    }
}
