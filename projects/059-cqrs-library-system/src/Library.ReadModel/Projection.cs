using Library.Messaging;

namespace Library.ReadModel;

/// <summary>A consistent view of a projection: its state and the last event folded into it.</summary>
public sealed record ProjectionSnapshot<TState>(TState State, long Position);

/// <summary>The engine's untyped handle on a projection.</summary>
public interface IProjection
{
    string Name { get; }

    /// <summary>Position of the last event applied (the projection's checkpoint).</summary>
    long Position { get; }

    /// <summary>Folds one event in. Events at or before <see cref="Position"/> are ignored.</summary>
    void Apply(EventEnvelope envelope);

    /// <summary>Back to the empty state at position 0, ready to be replayed.</summary>
    void Reset();
}

/// <summary>
/// A read model built as a pure left fold over the event log:
/// <c>state' = Evolve(state, event)</c>. State is immutable and published together with its
/// checkpoint in one reference swap, which gives three properties for free:
/// <list type="bullet">
/// <item>Readers are lock-free and always see a state that matches its position.</item>
/// <item>Applying an event is atomic: if <see cref="Evolve"/> throws, nothing changes.</item>
/// <item>Re-delivery is harmless: events at or before the checkpoint are skipped.</item>
/// </list>
/// A single writer (the <see cref="ProjectionEngine"/>) calls <see cref="Apply"/>.
/// </summary>
public abstract class Projection<TState> : IProjection
    where TState : class
{
    private readonly TState _initialState;
    private volatile ProjectionSnapshot<TState> _current;

    /// <param name="initialState">The empty state. Immutable, so <see cref="Reset"/> can reuse it.</param>
    protected Projection(TState initialState)
    {
        _initialState = initialState ?? throw new ArgumentNullException(nameof(initialState));
        _current = new(initialState, 0);
    }

    public abstract string Name { get; }

    public ProjectionSnapshot<TState> Current => _current;

    public long Position => _current.Position;

    public void Apply(EventEnvelope envelope)
    {
        ArgumentNullException.ThrowIfNull(envelope);
        var current = _current;
        if (envelope.Position <= current.Position)
        {
            return;
        }

        _current = new(Evolve(current.State, envelope), envelope.Position);
    }

    public void Reset() => _current = new(_initialState, 0);

    /// <summary>Returns the next state. Events the projection does not care about return <paramref name="state"/>.</summary>
    protected abstract TState Evolve(TState state, EventEnvelope envelope);
}
