using Shop.Application.Abstractions;

namespace Shop.Application;

public sealed record UnitOfWorkOptions
{
    /// <summary>Total attempts (first try included) when a commit hits a concurrency conflict.</summary>
    public int MaxAttempts { get; init; } = 3;
}

/// <summary>
/// Owns the transaction boundary for use cases: opens a fresh unit of work, runs the work,
/// commits, and retries the whole thing when the commit loses an optimistic-concurrency race.
/// </summary>
/// <remarks>
/// Retrying means re-running the work against freshly loaded data, never re-committing the
/// stale unit of work. Only <see cref="ConcurrencyConflictException"/> is retried: a business
/// rule failure (e.g. insufficient stock) would fail the same way again.
/// </remarks>
public sealed class UnitOfWorkRunner
{
    private readonly IUnitOfWorkFactory _factory;
    private readonly int _maxAttempts;

    public UnitOfWorkRunner(IUnitOfWorkFactory factory, UnitOfWorkOptions? options = null)
    {
        ArgumentNullException.ThrowIfNull(factory);
        options ??= new UnitOfWorkOptions();
        ArgumentOutOfRangeException.ThrowIfLessThan(options.MaxAttempts, 1, nameof(options));
        _factory = factory;
        _maxAttempts = options.MaxAttempts;
    }

    /// <summary>Runs <paramref name="work"/> in a unit of work and commits it.</summary>
    public async Task<T> ExecuteAsync<T>(Func<IUnitOfWork, CancellationToken, Task<T>> work, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(work);
        for (var attempt = 1; ; attempt++)
        {
            cancellationToken.ThrowIfCancellationRequested();
            var unitOfWork = _factory.Create();
            await using (unitOfWork.ConfigureAwait(false))
            {
                var result = await work(unitOfWork, cancellationToken).ConfigureAwait(false);
                try
                {
                    await unitOfWork.CommitAsync(cancellationToken).ConfigureAwait(false);
                    return result;
                }
                catch (ConcurrencyConflictException) when (attempt < _maxAttempts)
                {
                    // Lost the race: discard this unit of work and replay against fresh data.
                }
            }
        }
    }

    /// <summary>Runs <paramref name="work"/> in a unit of work and commits it.</summary>
    public Task ExecuteAsync(Func<IUnitOfWork, CancellationToken, Task> work, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(work);
        return ExecuteAsync<bool>(
            async (unitOfWork, ct) =>
            {
                await work(unitOfWork, ct).ConfigureAwait(false);
                return true;
            },
            cancellationToken);
    }

    /// <summary>Runs read-only <paramref name="query"/> in a unit of work that is never committed.</summary>
    public async Task<T> QueryAsync<T>(Func<IUnitOfWork, CancellationToken, Task<T>> query, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(query);
        var unitOfWork = _factory.Create();
        await using (unitOfWork.ConfigureAwait(false))
        {
            return await query(unitOfWork, cancellationToken).ConfigureAwait(false);
        }
    }
}
