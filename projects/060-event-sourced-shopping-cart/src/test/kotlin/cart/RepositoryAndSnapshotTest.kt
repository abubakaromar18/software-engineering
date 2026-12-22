package cart

import cart.codec.CartStateCodec
import cart.domain.Cart
import cart.domain.CartCommand
import cart.domain.CartEvent
import cart.domain.CartRuleViolation
import cart.domain.CartState
import cart.domain.Money
import cart.eventsourcing.ConcurrencyException
import cart.eventsourcing.EventEnvelope
import cart.eventsourcing.EventSourcedRepository
import cart.eventsourcing.EventStore
import cart.eventsourcing.ExpectedVersion
import cart.eventsourcing.InMemorySnapshotStore
import cart.eventsourcing.Snapshot
import cart.eventsourcing.SnapshotPolicy
import cart.store.FileSnapshotStore
import cart.store.InMemoryEventStore
import java.nio.file.Files
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class RepositoryAndSnapshotTest {
    private val store = InMemoryEventStore<CartEvent>(testClock())
    private val snapshots = InMemorySnapshotStore<CartState>()
    private val repo = EventSourcedRepository(Cart, store, snapshots, SnapshotPolicy.everyNEvents(3))
    private val id = "cart-a"

    private fun fill(units: Int) {
        repo.handle(id, CartCommand.OpenCart("alice"))
        repeat(units) { repo.handle(id, CartCommand.AddItem(MUG, 1, Money(1250))) }
    }

    @Test
    fun `snapshot policy fires on boundary crossings, including batch jumps`() {
        val every3 = SnapshotPolicy.everyNEvents(3)
        assertFalse(every3.shouldSnapshot(0, 2))
        assertTrue(every3.shouldSnapshot(2, 3))
        assertTrue(every3.shouldSnapshot(2, 4))
        assertFalse(every3.shouldSnapshot(3, 5))
        assertThrows(IllegalArgumentException::class.java) { SnapshotPolicy.everyNEvents(0) }
    }

    @Test
    fun `loading replays only the events after the latest snapshot`() {
        fill(7) // 8 events: snapshots taken at v3 and v6
        val loaded = repo.load(id)
        assertEquals(6L, loaded.snapshotVersion)
        assertEquals(2, loaded.replayed)
        assertEquals(8L, loaded.version)
        assertEquals(7, loaded.state.itemCount)
    }

    @Test
    fun `snapshot load and full replay always agree`() {
        fill(10)
        val fromSnapshot = repo.load(id)
        val full = EventSourcedRepository(Cart, store).load(id)
        assertNull(full.snapshotVersion)
        assertEquals(11, full.replayed)
        assertEquals(full.state, fromSnapshot.state)
        assertEquals(full.version, fromSnapshot.version)
    }

    @Test
    fun `a snapshot ahead of the log is ignored`() {
        fill(1)
        snapshots.save(id, Snapshot(99, CartState()))
        val loaded = repo.load(id)
        assertNull(loaded.snapshotVersion)
        assertEquals(1, loaded.state.itemCount)
    }

    @Test
    fun `no-op commands append nothing and domain errors are not retried`() {
        fill(1)
        val result = repo.handle(id, CartCommand.ChangeQuantity(MUG, 1))
        assertTrue(result.appended.isEmpty())
        assertEquals(2L, store.lastPosition())
        assertThrows(CartRuleViolation::class.java) { repo.handle(id, CartCommand.OpenCart("again")) }
    }

    @Test
    fun `a conflicting writer causes a retry against fresh state`() {
        fill(0)
        // On the first append, sneak in a competing event so the expectation goes stale.
        val racing = RacingStore(store) { store.append(id, ExpectedVersion.Any, listOf(added(TEE, 1, 2400))) }
        val result = EventSourcedRepository(Cart, racing).handle(id, CartCommand.AddItem(MUG, 1, Money(1250)))
        assertEquals(2, result.attempts)
        assertEquals(3L, result.version)
        assertEquals(setOf(MUG, TEE), result.state.lines.keys)
    }

    @Test
    fun `retries give up after maxAttempts`() {
        fill(0)
        val alwaysRacing = RacingStore(store, every = true) { store.append(id, ExpectedVersion.Any, listOf(added(TEE, 1, 2400))) }
        val repo2 = EventSourcedRepository(Cart, alwaysRacing, maxAttempts = 3)
        assertThrows(ConcurrencyException::class.java) { repo2.handle(id, CartCommand.AddItem(MUG, 1, Money(1250))) }
    }

    @Test
    fun `file snapshot store persists atomically and treats damage as a cache miss`() {
        val dir = tempDir()
        val fileStore = FileSnapshotStore(dir, CartStateCodec())
        val state = stateOf(opened(), added(MUG, 2, 1250))
        fileStore.save(id, Snapshot(2, state))
        fileStore.save(id, Snapshot(1, CartState())) // older snapshot must not overwrite
        assertEquals(Snapshot(2, state), FileSnapshotStore(dir, CartStateCodec()).load(id))
        assertEquals(listOf("cart-a.snap"), Files.list(dir).map { it.fileName.toString() }.toList())

        Files.writeString(dir.resolve("cart-a.snap"), "2\nCartSnapshot@99?status=OPEN\n")
        assertNull(fileStore.load(id))
        Files.writeString(dir.resolve("cart-a.snap"), "garbage")
        assertNull(fileStore.load(id))
        assertThrows(IllegalArgumentException::class.java) { fileStore.load("../escape") }
    }

    /** Store decorator that runs [interference] just before delegating an append. */
    private class RacingStore(
        private val inner: EventStore<CartEvent>,
        private val every: Boolean = false,
        private val interference: () -> Unit,
    ) : EventStore<CartEvent> by inner {
        private var fired = false

        override fun append(streamId: String, expected: ExpectedVersion, events: List<CartEvent>): List<EventEnvelope<CartEvent>> {
            if (every || !fired) {
                fired = true
                interference()
            }
            return inner.append(streamId, expected, events)
        }
    }
}
