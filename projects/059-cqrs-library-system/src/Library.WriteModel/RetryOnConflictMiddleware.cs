using Library.Messaging;

namespace Library.WriteModel;

/// <summary>
/// Re-runs a command whose save lost an optimistic-concurrency race. Safe because a
/// handler reloads every aggregate on each attempt and nothing was saved on failure;
/// the rules are then re-checked against the winner's state (e.g. the last copy is gone).
/// </summary>
public sealed class RetryOnConflictMiddleware : ICommandMiddleware
{
    private readonly int _maxAttempts;

    public RetryOnConflictMiddleware(int maxAttempts = 5)
    {
        ArgumentOutOfRangeException.ThrowIfLessThan(maxAttempts, 1);
        _maxAttempts = maxAttempts;
    }

    public async Task<CommandResult> InvokeAsync(ICommand command, CommandStep continuation, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(continuation);
        for (var attempt = 1; ; attempt++)
        {
            try
            {
                return await continuation();
            }
            catch (ConcurrencyException) when (attempt < _maxAttempts)
            {
                cancellationToken.ThrowIfCancellationRequested();
            }
        }
    }
}
