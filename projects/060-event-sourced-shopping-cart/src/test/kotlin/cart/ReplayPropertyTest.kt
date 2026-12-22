package cart

import cart.codec.CartEventCodec
import cart.codec.CartStateCodec
import cart.domain.Cart
import cart.domain.CartCommand
import cart.domain.CartEvent
import cart.domain.CartRuleViolation
import cart.domain.CartState
import cart.domain.CartStatus
import cart.domain.Money
import cart.domain.Sku
import cart.eventsourcing.EventSourcedRepository
import cart.eventsourcing.ProjectionRunner
import cart.eventsourcing.SnapshotPolicy
import cart.projection.CartSummaryProjection
import cart.store.FileEventStore
import cart.store.FileSnapshotStore
import kotlin.random.Random
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * Seeded randomised tests of the core event-sourcing invariants, run against the *durable*
 * stores so persistence, snapshots and replay are exercised together.
 */
class ReplayPropertyTest {
    private val skus = listOf(MUG, TEE, PEN, Sku("BAG-003"))

    private fun randomCommand(rnd: Random): CartCommand = when (rnd.nextInt(10)) {
        0 -> CartCommand.OpenCart("c${rnd.nextInt(3)}")
        1, 2, 3 -> CartCommand.AddItem(skus.random(rnd), rnd.nextInt(1, 40), Money(rnd.nextLong(1, 5000)))
        4 -> CartCommand.RemoveItem(skus.random(rnd))
        5 -> CartCommand.ChangeQuantity(skus.random(rnd), rnd.nextInt(0, 100))
        6 -> CartCommand.ApplyCoupon(listOf("A", "B").random(rnd), rnd.nextInt(1, 91))
        7 -> CartCommand.RemoveCoupon
        8 -> if (rnd.nextInt(6) == 0) CartCommand.Checkout else CartCommand.RemoveCoupon
        else -> if (rnd.nextInt(8) == 0) CartCommand.Abandon("r") else CartCommand.OpenCart("x")
    }

    @Test
    fun `snapshot+tail, full replay and a reopened store agree for random histories`() {
        repeat(40) { seed ->
            val rnd = Random(seed)
            val dir = tempDir()
            val interval = rnd.nextInt(1, 6)
            val streams = (1..3).map { "cart-s$it" }
            val expected = HashMap<String, CartState>()
            FileEventStore.open(dir.resolve("events.log"), CartEventCodec(), testClock(), fsync = false).use { store ->
                val repo = EventSourcedRepository(
                    Cart, store, FileSnapshotStore(dir.resolve("snap"), CartStateCodec()), SnapshotPolicy.everyNEvents(interval),
                )
                streams.forEach { repo.handle(it, CartCommand.OpenCart("c")) }
                repeat(150) {
                    val stream = streams.random(rnd)
                    try {
                        expected[stream] = repo.handle(stream, randomCommand(rnd)).state
                    } catch (e: CartRuleViolation) {
                        // Rejected commands must leave no trace; verified by the comparison below.
                    }
                }
                for (s in streams) {
                    val loaded = repo.load(s)
                    expected[s]?.let { assertEquals("seed $seed $s", it, loaded.state) }
                    assertInvariants(loaded.state)
                }
            }
            // Reopen from disk: full replay, and snapshot-based load, must match the in-session state.
            FileEventStore.open(dir.resolve("events.log"), CartEventCodec(), testClock(), fsync = false).use { store ->
                val withSnaps = EventSourcedRepository(Cart, store, FileSnapshotStore(dir.resolve("snap"), CartStateCodec()))
                val noSnaps = EventSourcedRepository(Cart, store)
                for (s in streams) {
                    assertEquals("seed $seed $s", noSnaps.load(s).state, withSnaps.load(s).state)
                    expected[s]?.let { assertEquals(it, noSnaps.load(s).state) }
                }
                val summaries = CartSummaryProjection()
                ProjectionRunner(store, summaries).rebuild()
                for (row in summaries.all()) {
                    val state = noSnaps.load(row.cartId.streamId).state
                    assertEquals(state.status, row.status)
                    assertEquals(state.itemCount, row.itemCount)
                }
            }
        }
    }

    private fun assertInvariants(s: CartState) {
        assertTrue(s.lines.size <= Cart.MAX_LINES)
        assertTrue(s.lines.values.all { it.quantity in 1..Cart.MAX_QUANTITY })
        assertTrue(s.total <= s.subtotal && s.total >= Money.ZERO)
        if (s.status == CartStatus.CHECKED_OUT) assertTrue(s.lines.isNotEmpty())
    }

    @Test
    fun `every decided event is accepted by evolve`() {
        val rnd = Random(7)
        var state = Cart.replay(listOf<CartEvent>(opened()))
        repeat(2000) {
            val events = try {
                Cart.decide(state, randomCommand(rnd))
            } catch (e: CartRuleViolation) {
                emptyList()
            }
            state = Cart.replay(events, state)
            if (state.status != CartStatus.OPEN) state = Cart.replay(listOf<CartEvent>(opened()))
            assertInvariants(state)
        }
    }
}
