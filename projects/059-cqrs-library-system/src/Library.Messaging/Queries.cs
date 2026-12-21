namespace Library.Messaging;

/// <summary>A request for data. Queries never change state.</summary>
#pragma warning disable CA1040 // Marker interface: TResult ties a query to its result type at compile time.
public interface IQuery<TResult>;
#pragma warning restore CA1040

public interface IQueryHandler<in TQuery, TResult>
    where TQuery : IQuery<TResult>
{
    Task<TResult> HandleAsync(TQuery query, CancellationToken cancellationToken);
}

/// <summary>
/// Routes queries to handlers. Unlike <see cref="CommandBus"/> there is no middleware:
/// queries are side-effect free, so validation lives in the handler and retries are pointless.
/// </summary>
public sealed class QueryBus
{
    private readonly Dictionary<Type, Delegate> _handlers = [];

    public QueryBus Register<TQuery, TResult>(IQueryHandler<TQuery, TResult> handler)
        where TQuery : IQuery<TResult>
    {
        ArgumentNullException.ThrowIfNull(handler);
        Func<IQuery<TResult>, CancellationToken, Task<TResult>> invoke = (query, ct) => handler.HandleAsync((TQuery)query, ct);
        if (!_handlers.TryAdd(typeof(TQuery), invoke))
        {
            throw new InvalidOperationException($"A handler for {typeof(TQuery).Name} is already registered.");
        }

        return this;
    }

    public Task<TResult> SendAsync<TResult>(IQuery<TResult> query, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(query);
        return _handlers.TryGetValue(query.GetType(), out var handler)
            ? ((Func<IQuery<TResult>, CancellationToken, Task<TResult>>)handler)(query, cancellationToken)
            : throw new InvalidOperationException($"No handler registered for {query.GetType().Name}.");
    }
}
