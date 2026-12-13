namespace Shop.Application.Abstractions;

/// <summary>
/// One business transaction. Repositories obtained from it share a change tracker; nothing
/// reaches the store until <see cref="CommitAsync"/>, which writes every change atomically
/// or none of them. Disposing without committing discards all changes.
/// </summary>
/// <remarks>
/// A unit of work is short-lived and not thread-safe: create one per use case attempt
/// (see <see cref="UnitOfWorkRunner"/>). After a failed commit it must be thrown away.
/// </remarks>
public interface IUnitOfWork : IAsyncDisposable
{
    IProductRepository Products { get; }

    IOrderRepository Orders { get; }

    /// <exception cref="ConcurrencyConflictException">Another unit of work changed an
    /// aggregate this one modified since it was loaded. Nothing was written.</exception>
    Task CommitAsync(CancellationToken cancellationToken = default);
}

public interface IUnitOfWorkFactory
{
    IUnitOfWork Create();
}

/// <summary>
/// An optimistic-concurrency check failed at commit. Persistence adapters translate their
/// own exception types into this one so the application layer stays provider-agnostic.
/// </summary>
public sealed class ConcurrencyConflictException : Exception
{
    public ConcurrencyConflictException(string message)
        : base(message)
    {
    }

    public ConcurrencyConflictException(string message, Exception innerException)
        : base(message, innerException)
    {
    }

    public ConcurrencyConflictException()
        : base("The data was changed by someone else.")
    {
    }
}
