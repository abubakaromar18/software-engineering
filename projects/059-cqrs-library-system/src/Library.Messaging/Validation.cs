namespace Library.Messaging;

public sealed record ValidationError(string Field, string Message)
{
    public override string ToString() => $"{Field}: {Message}";
}

/// <summary>Checks the shape of a command (required fields, formats, ranges) before any I/O.</summary>
public interface ICommandValidator<in TCommand>
    where TCommand : ICommand
{
    IEnumerable<ValidationError> Validate(TCommand command);
}

public sealed class ValidationException : Exception
{
    public ValidationException(IReadOnlyList<ValidationError> errors)
        : base("Command is invalid: " + string.Join("; ", errors)) => Errors = errors;

    public ValidationException()
        : this(Array.Empty<ValidationError>())
    {
    }

    public ValidationException(string message)
        : base(message) => Errors = [];

    public ValidationException(string message, Exception innerException)
        : base(message, innerException) => Errors = [];

    public IReadOnlyList<ValidationError> Errors { get; }
}

/// <summary>
/// Rejects malformed commands with every error at once, so handlers can assume
/// well-formed input. Business rules that need state stay in the domain.
/// </summary>
public sealed class ValidationMiddleware : ICommandMiddleware
{
    private readonly Dictionary<Type, Func<ICommand, IEnumerable<ValidationError>>> _validators = [];

    public ValidationMiddleware Register<TCommand>(ICommandValidator<TCommand> validator)
        where TCommand : ICommand
    {
        ArgumentNullException.ThrowIfNull(validator);
        _validators.Add(typeof(TCommand), command => validator.Validate((TCommand)command));
        return this;
    }

    public Task<CommandResult> InvokeAsync(ICommand command, CommandStep continuation, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(command);
        ArgumentNullException.ThrowIfNull(continuation);
        if (_validators.TryGetValue(command.GetType(), out var validate))
        {
            var errors = validate(command).ToList();
            if (errors.Count > 0)
            {
                throw new ValidationException(errors);
            }
        }

        return continuation();
    }
}
