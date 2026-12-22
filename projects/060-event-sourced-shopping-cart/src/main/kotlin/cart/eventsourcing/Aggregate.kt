package cart.eventsourcing

/**
 * The behaviour of an event-sourced aggregate, expressed as two pure functions.
 *
 * - [decide] validates a command against the current state and answers with the events that
 *   *should* happen (or throws a domain error). It never mutates anything.
 * - [evolve] folds one already-happened event into the state. It must never fail: an event is a
 *   fact, so rejecting one during replay would make history unreadable.
 *
 * Keeping both pure means the aggregate is trivially testable ("given events, when command,
 * then events") and that the same [evolve] serves command handling, snapshots and replay.
 */
interface Aggregate<S, C, E> {
    /** State of a stream that has no events yet. */
    val initialState: S

    fun decide(state: S, command: C): List<E>

    fun evolve(state: S, event: E): S

    /** Replays [events] on top of [from]. */
    fun replay(events: Iterable<E>, from: S = initialState): S = events.fold(from, ::evolve)
}
