package cart

import cart.app.CartService
import cart.domain.CartEvent
import cart.domain.CartId
import cart.domain.CartStatus
import cart.domain.Money
import cart.eventsourcing.InMemorySnapshotStore
import cart.eventsourcing.Projection
import cart.eventsourcing.ProjectionRunner
import cart.eventsourcing.SnapshotPolicy
import cart.projection.CartSummaryProjection
import cart.projection.ProductStatsProjection
import cart.projection.SalesReportProjection
import cart.store.InMemoryEventStore
import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ProjectionTest {
    private val store = InMemoryEventStore<CartEvent>(testClock())
    private val service = CartService.create(store, InMemorySnapshotStore(), SnapshotPolicy.everyNEvents(2))
    private val a = CartId("a")
    private val b = CartId("b")
    private val c = CartId("c")

    private fun scenario() {
        service.open(a, "alice")
        service.addItem(a, MUG, 2)
        service.addItem(a, PEN, 3)
        service.changeQuantity(a, PEN, 1)
        service.applyCoupon(a, "welcome10")
        service.checkout(a) // (2500 + 499) * 0.9 = 2699.1 -> 2999 - 300 = 2699
        service.open(b, "bob")
        service.addItem(b, TEE)
        service.applyCoupon(b, "HOLIDAY25")
        service.abandon(b, "timeout")
        service.open(c, "alice")
        service.addItem(c, MUG)
    }

    @Test
    fun `cart summaries track status and item counts`() {
        scenario()
        val p = CartSummaryProjection()
        ProjectionRunner(store, p).catchUp()
        assertEquals(listOf(a, b, c), p.all().map { it.cartId })
        assertEquals(3, p.all().first().itemCount)
        assertEquals(listOf(c), p.byStatus(CartStatus.OPEN).map { it.cartId })
        assertEquals(listOf(a, c), p.byCustomer("alice").map { it.cartId })
    }

    @Test
    fun `product stats resolve purchases at checkout`() {
        scenario()
        val p = ProductStatsProjection()
        ProjectionRunner(store, p).catchUp()
        val pen = p.get(PEN)!!
        assertEquals(3, pen.unitsAdded)
        assertEquals(2, pen.unitsRemoved)
        assertEquals(1, pen.unitsPurchased)
        assertEquals(0, p.get(TEE)!!.unitsPurchased)
        assertEquals(listOf(MUG, PEN, TEE), p.topSellers(5).map { it.sku })
        assertEquals(3, p.get(MUG)!!.unitsAdded)
    }

    @Test
    fun `sales report uses recorded totals`() {
        scenario()
        val p = SalesReportProjection()
        ProjectionRunner(store, p).catchUp()
        assertEquals(3, p.cartsOpened)
        assertEquals(1, p.checkouts)
        assertEquals(1, p.abandoned)
        assertEquals(1, p.couponsUsed)
        assertEquals(Money(2699), p.revenue)
        assertEquals(50.0, p.conversionRate, 1e-9)
        assertEquals(listOf(LocalDate.parse("2026-12-01")), p.dailySales().map { it.date })
    }

    @Test
    fun `catch-up is incremental and idempotent`() {
        val counter = CountingProjection()
        val runner = ProjectionRunner(store, counter, batchSize = 2)
        service.open(a, "alice")
        service.addItem(a, MUG)
        assertEquals(2, runner.catchUp())
        assertEquals(0, runner.catchUp())
        service.addItem(a, PEN)
        assertFalse(runner.isCaughtUp())
        assertEquals(1, runner.catchUp())
        assertTrue(runner.isCaughtUp())
        assertEquals(listOf(1L, 2L, 3L), counter.seen)
    }

    @Test
    fun `rebuild from zero equals the incrementally maintained read model`() {
        val incremental = listOf(CartSummaryProjection(), ProductStatsProjection(), SalesReportProjection())
        val runners = incremental.map { ProjectionRunner(store, it) }
        service.open(a, "alice")
        runners.forEach { it.catchUp() }
        scenarioAfterOpen()
        runners.forEach { it.catchUp() }
        val snapshotBefore = describe(incremental)
        runners.forEach { it.rebuild() }
        assertEquals(snapshotBefore, describe(incremental))
    }

    private fun scenarioAfterOpen() {
        service.addItem(a, MUG, 4)
        service.removeItem(a, MUG)
        service.addItem(a, TEE, 2)
        service.checkout(a)
    }

    private fun describe(ps: List<Projection<CartEvent>>): String = ps.joinToString("|") {
        when (it) {
            is CartSummaryProjection -> it.all().toString()
            is ProductStatsProjection -> it.topSellers(10).toString()
            is SalesReportProjection -> "${it.checkouts}/${it.revenue}/${it.dailySales()}"
            else -> error("unexpected projection")
        }
    }

    private class CountingProjection : Projection<CartEvent> {
        override val name = "counter"
        val seen = ArrayList<Long>()

        override fun apply(envelope: cart.eventsourcing.EventEnvelope<CartEvent>) {
            seen += envelope.globalPosition
        }

        override fun reset() = seen.clear()
    }
}
