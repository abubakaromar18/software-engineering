namespace Library.Domain;

/// <summary>
/// Base for write-model aggregates. State is an immutable record that is replaced on
/// every change, so a persistence adapter can store it without copying and a loaded
/// aggregate can never alias the stored state.
/// </summary>
public abstract class AggregateRoot
{
    private readonly List<DomainEvent> _pendingEvents = [];

    protected AggregateRoot(long version) => Version = version;

    /// <summary>Identity of the aggregate in the store and the event log, e.g. "book-978...".</summary>
    public abstract string StreamId { get; }

    /// <summary>Version as loaded; 0 for an aggregate that has never been saved.</summary>
    public long Version { get; }

    public bool HasChanges { get; private set; }

    public IReadOnlyList<DomainEvent> PendingEvents => _pendingEvents;

    /// <summary>The current state, as an opaque object for persistence adapters.</summary>
    public abstract object StateObject { get; }

    protected void Raise(DomainEvent domainEvent)
    {
        _pendingEvents.Add(domainEvent);
        HasChanges = true;
    }

    protected void MarkChanged() => HasChanges = true;
}

public abstract class AggregateRoot<TState> : AggregateRoot
    where TState : class
{
    protected AggregateRoot(TState state, long version)
        : base(version) => State = state;

    public TState State { get; private set; }

    public override object StateObject => State;

    protected void Mutate(TState next)
    {
        State = next;
        MarkChanged();
    }
}
