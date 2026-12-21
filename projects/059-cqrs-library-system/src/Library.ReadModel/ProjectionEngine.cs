using Library.Messaging;

namespace Library.ReadModel;

public sealed record ProjectionEngineOptions(int BatchSize = 256)
{
    public static ProjectionEngineOptions Default { get; } = new();
}

/// <summary>Health of one projection: how far behind the log it is, and why it stopped if it did.</summary>
public sealed record ProjectionStatus(string Name, long Position, long Lag, string? Fault);

/// <summary>
/// Moves events from the log into projections: on demand (<see cref="CatchUpAsync"/>), as a
/// background loop (<see cref="RunAsync"/>), or from scratch (<see cref="RebuildAsync"/>).
/// One applier runs at a time, so projections have a single writer; readers never block.
/// A projection that throws is quarantined (its fault recorded, its checkpoint frozen)
/// while the others keep going: one bad read model must not stall the whole read side.
/// </summary>
public sealed class ProjectionEngine : IDisposable
{
    private readonly IEventLog _log;
    private readonly IReadOnlyList<IProjection> _projections;
    private readonly ProjectionEngineOptions _options;
    private readonly SemaphoreSlim _applyLock = new(1, 1);
    private readonly Dictionary<string, string> _faults = [];
    private TaskCompletionSource _progress = NewSignal();

    public ProjectionEngine(IEventLog log, IEnumerable<IProjection> projections, ProjectionEngineOptions? options = null)
    {
        _log = log ?? throw new ArgumentNullException(nameof(log));
        _projections = projections?.ToList() ?? throw new ArgumentNullException(nameof(projections));
        _options = options ?? ProjectionEngineOptions.Default;
        ArgumentOutOfRangeException.ThrowIfLessThan(_options.BatchSize, 1);

        var duplicate = _projections.GroupBy(p => p.Name).FirstOrDefault(g => g.Count() > 1);
        if (duplicate is not null)
        {
            throw new ArgumentException($"Projection name '{duplicate.Key}' is used twice.", nameof(projections));
        }
    }

    public IReadOnlyList<ProjectionStatus> Status
    {
        get
        {
            var last = _log.LastPosition;
            lock (_faults)
            {
                return _projections
                    .Select(p => new ProjectionStatus(p.Name, p.Position, last - p.Position, _faults.GetValueOrDefault(p.Name)))
                    .ToList();
            }
        }
    }

    /// <summary>Applies every available event to every healthy projection.</summary>
    /// <returns>The number of events read from the log.</returns>
    public async Task<int> CatchUpAsync(CancellationToken cancellationToken = default)
    {
        await _applyLock.WaitAsync(cancellationToken);
        try
        {
            var total = 0;
            while (true)
            {
                var healthy = HealthyProjections();
                if (healthy.Count == 0)
                {
                    return total;
                }

                var from = healthy.Min(p => p.Position);
                var batch = await _log.ReadAfterAsync(from, _options.BatchSize, cancellationToken);
                if (batch.Count == 0)
                {
                    return total;
                }

                foreach (var projection in healthy)
                {
                    ApplyBatch(projection, batch);
                }

                total += batch.Count;
                SignalProgress();
            }
        }
        finally
        {
            _applyLock.Release();
        }
    }

    /// <summary>Keeps projections up to date until cancelled. Sleeps while the log is idle.</summary>
    public async Task RunAsync(CancellationToken cancellationToken)
    {
        while (!cancellationToken.IsCancellationRequested)
        {
            await CatchUpAsync(cancellationToken);
            var seen = HealthyProjections().Select(p => p.Position).DefaultIfEmpty(_log.LastPosition).Min();
            await _log.WaitForEventsAfterAsync(seen, cancellationToken);
        }
    }

    /// <summary>
    /// Discards a projection's state and replays the whole log into it, e.g. after fixing
    /// a bug in its <c>Evolve</c> or adding a new view. Clears any fault.
    /// </summary>
    public async Task RebuildAsync(IProjection projection, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(projection);
        if (!_projections.Contains(projection))
        {
            throw new ArgumentException($"Projection '{projection.Name}' is not managed by this engine.", nameof(projection));
        }

        await _applyLock.WaitAsync(cancellationToken);
        try
        {
            projection.Reset();
            lock (_faults)
            {
                _faults.Remove(projection.Name);
            }
        }
        finally
        {
            _applyLock.Release();
        }

        await CatchUpAsync(cancellationToken);
    }

    /// <summary>
    /// Waits until <paramref name="projection"/> has applied <paramref name="position"/>
    /// or <paramref name="timeout"/> passes. Never throws on timeout: callers compare the
    /// returned position with what they asked for (see <see cref="ReadResult{T}.IsStale"/>).
    /// </summary>
    public async Task<ProjectionSnapshot<TState>> WaitForAsync<TState>(
        Projection<TState> projection, long position, TimeSpan timeout, CancellationToken cancellationToken = default)
        where TState : class
    {
        ArgumentNullException.ThrowIfNull(projection);
        using var deadline = CancellationTokenSource.CreateLinkedTokenSource(cancellationToken);
        deadline.CancelAfter(timeout);
        while (true)
        {
            // Take the signal before checking, so progress made in between is not missed.
            var signal = Volatile.Read(ref _progress).Task;
            var snapshot = projection.Current;
            if (snapshot.Position >= position || IsFaulted(projection))
            {
                return snapshot;
            }

            try
            {
                await signal.WaitAsync(deadline.Token);
            }
            catch (OperationCanceledException) when (!cancellationToken.IsCancellationRequested)
            {
                return projection.Current;
            }
        }
    }

    public void Dispose() => _applyLock.Dispose();

    private static TaskCompletionSource NewSignal() => new(TaskCreationOptions.RunContinuationsAsynchronously);

    private void ApplyBatch(IProjection projection, IReadOnlyList<EventEnvelope> batch)
    {
        foreach (var envelope in batch)
        {
            try
            {
                projection.Apply(envelope);
            }
#pragma warning disable CA1031 // Any failure in user projection code quarantines that projection only.
            catch (Exception ex)
#pragma warning restore CA1031
            {
                lock (_faults)
                {
                    _faults[projection.Name] = $"Failed at position {envelope.Position} ({envelope.Event.GetType().Name}): {ex.Message}";
                }

                return;
            }
        }
    }

    private List<IProjection> HealthyProjections()
    {
        lock (_faults)
        {
            return _projections.Where(p => !_faults.ContainsKey(p.Name)).ToList();
        }
    }

    private bool IsFaulted(IProjection projection)
    {
        lock (_faults)
        {
            return _faults.ContainsKey(projection.Name);
        }
    }

    private void SignalProgress() => Interlocked.Exchange(ref _progress, NewSignal()).TrySetResult();
}
