package cart

import cart.codec.CartEventCodec
import cart.domain.CartEvent
import cart.eventsourcing.ConcurrencyException
import cart.eventsourcing.EventStore
import cart.eventsourcing.ExpectedVersion
import cart.store.FileEventStore
import cart.store.InMemoryEventStore
import java.util.concurrent.CountDownLatch
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Behaviour every [EventStore] must share. Each implementation gets a subclass, so a new store
 * (e.g. Postgres) only has to provide [newStore] to be held to the same contract.
 */
abstract class EventStoreContract {
    protected abstract fun newStore(): EventStore<CartEvent>

    private val store by lazy { newStore() }

    @After
    fun closeStore() {
        (store as? AutoCloseable)?.close()
    }

    @Test
    fun `append assigns contiguous stream versions and global positions`() {
        val a = store.append("cart-a", ExpectedVersion.NoStream, listOf(opened(), added(MUG, 1, 100)))
        val b = store.append("cart-b", ExpectedVersion.NoStream, listOf(opened("bob")))
        val a2 = store.append("cart-a", ExpectedVersion.Exactly(2), listOf(added(TEE, 1, 200)))
        assertEquals(listOf(1L, 2L), a.map { it.streamVersion })
        assertEquals(listOf(1L, 2L), a.map { it.globalPosition })
        assertEquals(3L, b.single().globalPosition)
        assertEquals(3L, a2.single().streamVersion)
        assertEquals(4L, store.lastPosition())
        assertEquals(3L, store.streamVersion("cart-a"))
        assertEquals(0L, store.streamVersion("cart-zzz"))
    }

    @Test
    fun `reads honour stream version and global position bounds`() {
        store.append("cart-a", ExpectedVersion.Any, listOf(opened(), added(MUG, 1, 100), added(PEN, 1, 5)))
        store.append("cart-b", ExpectedVersion.Any, listOf(opened("bob")))
        assertEquals(listOf(2L, 3L), store.readStream("cart-a", fromVersion = 2).map { it.streamVersion })
        assertEquals(emptyList<Any>(), store.readStream("cart-a", fromVersion = 10))
        assertEquals(listOf(3L, 4L), store.readAll(afterPosition = 2).map { it.globalPosition })
        assertEquals(listOf(2L), store.readAll(afterPosition = 1, limit = 1).map { it.globalPosition })
        assertEquals("cart-b", store.readAll(afterPosition = 3).single().streamId)
    }

    @Test
    fun `stale expectations are rejected and nothing is written`() {
        store.append("cart-a", ExpectedVersion.NoStream, listOf(opened()))
        val e = assertThrows(ConcurrencyException::class.java) {
            store.append("cart-a", ExpectedVersion.Exactly(0), listOf(added(MUG, 1, 100)))
        }
        assertEquals(1L, e.actual)
        assertThrows(ConcurrencyException::class.java) { store.append("cart-a", ExpectedVersion.NoStream, listOf(opened())) }
        assertEquals(1L, store.lastPosition())
    }

    @Test
    fun `empty batches and bad stream ids are refused`() {
        assertThrows(IllegalArgumentException::class.java) { store.append("cart-a", ExpectedVersion.Any, emptyList()) }
        assertThrows(IllegalArgumentException::class.java) { store.append("cart a", ExpectedVersion.Any, listOf(opened())) }
    }

    @Test
    fun `exactly one of many concurrent writers with the same expectation wins`() {
        store.append("cart-a", ExpectedVersion.NoStream, listOf(opened()))
        val writers = 8
        val pool = Executors.newFixedThreadPool(writers)
        val start = CountDownLatch(1)
        val wins = AtomicInteger()
        val conflicts = AtomicInteger()
        repeat(writers) { i ->
            pool.execute {
                start.await()
                try {
                    store.append("cart-a", ExpectedVersion.Exactly(1), listOf(added(MUG, i + 1, 100)))
                    wins.incrementAndGet()
                } catch (e: ConcurrencyException) {
                    conflicts.incrementAndGet()
                }
            }
        }
        start.countDown()
        pool.shutdown()
        assertTrue(pool.awaitTermination(10, TimeUnit.SECONDS))
        assertEquals(1, wins.get())
        assertEquals(writers - 1, conflicts.get())
        assertEquals(2L, store.streamVersion("cart-a"))
    }
}

class InMemoryEventStoreTest : EventStoreContract() {
    override fun newStore(): EventStore<CartEvent> = InMemoryEventStore(testClock())
}

class FileEventStoreContractTest : EventStoreContract() {
    override fun newStore(): EventStore<CartEvent> =
        FileEventStore.open(tempDir().resolve("events.log"), CartEventCodec(), testClock(), fsync = false)
}
