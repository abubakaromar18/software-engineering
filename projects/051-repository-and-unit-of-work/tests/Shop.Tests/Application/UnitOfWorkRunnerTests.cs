using Shop.Application;
using Shop.Application.Abstractions;
using Xunit;

namespace Shop.Tests.Application;

public class UnitOfWorkRunnerTests
{
    private readonly ScriptedFactory _factory = new();

    [Fact]
    public async Task Commits_once_and_returns_the_result()
    {
        var runner = new UnitOfWorkRunner(_factory);

        var result = await runner.ExecuteAsync((_, _) => Task.FromResult(42));

        Assert.Equal(42, result);
        var unitOfWork = Assert.Single(_factory.Created);
        Assert.Equal(1, unitOfWork.Commits);
        Assert.True(unitOfWork.Disposed);
    }

    [Fact]
    public async Task Retries_conflicts_with_a_fresh_unit_of_work_each_time()
    {
        _factory.ConflictsBeforeSuccess = 2;
        var runner = new UnitOfWorkRunner(_factory, new UnitOfWorkOptions { MaxAttempts = 3 });
        var seen = new List<IUnitOfWork>();

        await runner.ExecuteAsync((unitOfWork, _) =>
        {
            seen.Add(unitOfWork);
            return Task.CompletedTask;
        });

        Assert.Equal(3, seen.Distinct().Count());
        Assert.All(_factory.Created, unitOfWork => Assert.True(unitOfWork.Disposed));
    }

    [Fact]
    public async Task Rethrows_the_conflict_once_attempts_run_out()
    {
        _factory.ConflictsBeforeSuccess = 5;
        var runner = new UnitOfWorkRunner(_factory, new UnitOfWorkOptions { MaxAttempts = 2 });

        await Assert.ThrowsAsync<ConcurrencyConflictException>(() => runner.ExecuteAsync((_, _) => Task.CompletedTask));

        Assert.Equal(2, _factory.Created.Count);
    }

    [Fact]
    public async Task Other_failures_are_not_retried_and_never_commit()
    {
        var runner = new UnitOfWorkRunner(_factory);

        await Assert.ThrowsAsync<InvalidOperationException>(
            () => runner.ExecuteAsync((_, _) => Task.FromException(new InvalidOperationException("boom"))));

        var unitOfWork = Assert.Single(_factory.Created);
        Assert.Equal(0, unitOfWork.Commits);
        Assert.True(unitOfWork.Disposed);
    }

    [Fact]
    public async Task Queries_never_commit()
    {
        var runner = new UnitOfWorkRunner(_factory);

        var result = await runner.QueryAsync((_, _) => Task.FromResult("read"));

        Assert.Equal("read", result);
        Assert.Equal(0, Assert.Single(_factory.Created).Commits);
    }

    [Fact]
    public async Task Cancellation_is_honoured_before_starting()
    {
        var runner = new UnitOfWorkRunner(_factory);
        using var cts = new CancellationTokenSource();
        await cts.CancelAsync();

        await Assert.ThrowsAsync<OperationCanceledException>(() => runner.ExecuteAsync((_, _) => Task.CompletedTask, cts.Token));

        Assert.Empty(_factory.Created);
    }

    [Fact]
    public void MaxAttempts_must_be_at_least_one() =>
        Assert.Throws<ArgumentOutOfRangeException>(() => new UnitOfWorkRunner(_factory, new UnitOfWorkOptions { MaxAttempts = 0 }));

    /// <summary>Hands out recording units of work whose first N commits conflict.</summary>
    private sealed class ScriptedFactory : IUnitOfWorkFactory
    {
        public int ConflictsBeforeSuccess { get; set; }

        public List<RecordingUnitOfWork> Created { get; } = [];

        public IUnitOfWork Create()
        {
            var unitOfWork = new RecordingUnitOfWork(conflict: Created.Count < ConflictsBeforeSuccess);
            Created.Add(unitOfWork);
            return unitOfWork;
        }
    }

    private sealed class RecordingUnitOfWork(bool conflict) : IUnitOfWork
    {
        public int Commits { get; private set; }

        public bool Disposed { get; private set; }

        public IProductRepository Products => throw new NotSupportedException();

        public IOrderRepository Orders => throw new NotSupportedException();

        public Task CommitAsync(CancellationToken cancellationToken = default)
        {
            if (conflict)
            {
                throw new ConcurrencyConflictException("scripted conflict");
            }

            Commits++;
            return Task.CompletedTask;
        }

        public ValueTask DisposeAsync()
        {
            Disposed = true;
            return ValueTask.CompletedTask;
        }
    }
}
