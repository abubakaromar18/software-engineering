namespace Library.Messaging;

/// <summary>Marker for an intent to change state. Commands return no domain data.</summary>
public interface ICommand;

/// <summary>
/// The only thing a command returns: the log position of the last event it wrote.
/// Callers pass it to a query as <c>MinPosition</c> to read their own writes.
/// </summary>
public sealed record CommandResult(long Position);

public interface ICommandHandler<in TCommand>
    where TCommand : ICommand
{
    Task<CommandResult> HandleAsync(TCommand command, CancellationToken cancellationToken);
}

public delegate Task<CommandResult> CommandStep();

/// <summary>A cross-cutting step wrapped around every command handler (validation, retries, ...).</summary>
public interface ICommandMiddleware
{
    Task<CommandResult> InvokeAsync(ICommand command, CommandStep continuation, CancellationToken cancellationToken);
}

/// <summary>
/// Routes each command type to exactly one handler through a middleware pipeline.
/// Middleware runs in registration order: the first registered is the outermost.
/// Configure the bus fully before sending; it is not designed for concurrent registration.
/// </summary>
public sealed class CommandBus
{
    private readonly Dictionary<Type, Func<ICommand, CancellationToken, Task<CommandResult>>> _handlers = [];
    private readonly List<ICommandMiddleware> _middleware = [];

    public CommandBus Register<TCommand>(ICommandHandler<TCommand> handler)
        where TCommand : ICommand
    {
        ArgumentNullException.ThrowIfNull(handler);
        if (!_handlers.TryAdd(typeof(TCommand), (command, ct) => handler.HandleAsync((TCommand)command, ct)))
        {
            throw new InvalidOperationException($"A handler for {typeof(TCommand).Name} is already registered.");
        }

        return this;
    }

    public CommandBus Use(ICommandMiddleware middleware)
    {
        ArgumentNullException.ThrowIfNull(middleware);
        _middleware.Add(middleware);
        return this;
    }

    public Task<CommandResult> SendAsync(ICommand command, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(command);
        if (!_handlers.TryGetValue(command.GetType(), out var handler))
        {
            throw new InvalidOperationException($"No handler registered for {command.GetType().Name}.");
        }

        CommandStep pipeline = () => handler(command, cancellationToken);
        for (var i = _middleware.Count - 1; i >= 0; i--)
        {
            var middleware = _middleware[i];
            var next = pipeline;
            pipeline = () => middleware.InvokeAsync(command, next, cancellationToken);
        }

        return pipeline();
    }
}
