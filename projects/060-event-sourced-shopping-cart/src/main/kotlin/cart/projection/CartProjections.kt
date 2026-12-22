package cart.projection

import cart.domain.CartEvent
import cart.domain.CartEvent.CartAbandoned
import cart.domain.CartEvent.CartCheckedOut
import cart.domain.CartEvent.CartOpened
import cart.domain.CartEvent.CouponApplied
import cart.domain.CartEvent.CouponRemoved
import cart.domain.CartEvent.ItemAdded
import cart.domain.CartEvent.ItemQuantityChanged
import cart.domain.CartEvent.ItemRemoved
import cart.domain.CartId
import cart.domain.CartStatus
import cart.domain.Money
import cart.domain.Sku
import cart.eventsourcing.EventEnvelope
import cart.eventsourcing.Projection
import java.time.LocalDate
import java.time.ZoneOffset

/** Row of the "carts" read model, shaped for listing screens. */
data class CartSummary(
    val cartId: CartId,
    val customerId: String,
    val status: CartStatus,
    val itemCount: Int,
    val lastChangedVersion: Long,
)

/**
 * One row per cart with status and item count. Deliberately does *not* reuse the aggregate:
 * a read model only tracks what its queries need.
 */
class CartSummaryProjection : Projection<CartEvent> {
    override val name = "cart-summaries"
    private val rows = LinkedHashMap<CartId, CartSummary>()
    private val quantities = HashMap<CartId, MutableMap<Sku, Int>>()

    override fun apply(envelope: EventEnvelope<CartEvent>) {
        val id = CartId.fromStreamId(envelope.streamId) ?: return
        val event = envelope.event
        if (event is CartOpened) {
            rows[id] = CartSummary(id, event.customerId, CartStatus.OPEN, 0, envelope.streamVersion)
            quantities[id] = HashMap()
            return
        }
        val row = rows[id] ?: return
        val qty = quantities.getValue(id)
        val status = when (event) {
            is ItemAdded -> row.status.also { qty.merge(event.sku, event.quantity, Int::plus) }
            is ItemRemoved -> row.status.also { qty.remove(event.sku) }
            is ItemQuantityChanged -> row.status.also { if (event.sku in qty) qty[event.sku] = event.quantity }
            is CartCheckedOut -> CartStatus.CHECKED_OUT
            is CartAbandoned -> CartStatus.ABANDONED
            else -> row.status
        }
        rows[id] = row.copy(status = status, itemCount = qty.values.sum(), lastChangedVersion = envelope.streamVersion)
    }

    override fun reset() {
        rows.clear()
        quantities.clear()
    }

    fun all(): List<CartSummary> = rows.values.toList()

    fun byStatus(status: CartStatus): List<CartSummary> = rows.values.filter { it.status == status }

    fun byCustomer(customerId: String): List<CartSummary> = rows.values.filter { it.customerId == customerId }
}

data class ProductStats(val sku: Sku, val unitsAdded: Int, val unitsRemoved: Int, val unitsPurchased: Int)

/**
 * Per-SKU funnel: how many units were added, removed and finally purchased. "Purchased" is only
 * known at checkout, so the projection keeps its own per-cart line quantities to resolve it.
 */
class ProductStatsProjection : Projection<CartEvent> {
    override val name = "product-stats"
    private val stats = LinkedHashMap<Sku, ProductStats>()
    private val openLines = HashMap<String, MutableMap<Sku, Int>>()

    override fun apply(envelope: EventEnvelope<CartEvent>) {
        val lines = openLines.getOrPut(envelope.streamId) { LinkedHashMap() }
        when (val e = envelope.event) {
            is ItemAdded -> {
                lines.merge(e.sku, e.quantity, Int::plus)
                update(e.sku) { it.copy(unitsAdded = it.unitsAdded + e.quantity) }
            }
            is ItemRemoved -> {
                val removed = lines.remove(e.sku) ?: 0
                update(e.sku) { it.copy(unitsRemoved = it.unitsRemoved + removed) }
            }
            is ItemQuantityChanged -> {
                val before = lines[e.sku] ?: return
                lines[e.sku] = e.quantity
                val delta = e.quantity - before
                update(e.sku) {
                    if (delta > 0) it.copy(unitsAdded = it.unitsAdded + delta) else it.copy(unitsRemoved = it.unitsRemoved - delta)
                }
            }
            is CartCheckedOut -> {
                lines.forEach { (sku, q) -> update(sku) { it.copy(unitsPurchased = it.unitsPurchased + q) } }
                openLines.remove(envelope.streamId)
            }
            is CartAbandoned -> openLines.remove(envelope.streamId)
            is CartOpened, is CouponApplied, CouponRemoved -> Unit
        }
    }

    private inline fun update(sku: Sku, change: (ProductStats) -> ProductStats) {
        stats[sku] = change(stats[sku] ?: ProductStats(sku, 0, 0, 0))
    }

    override fun reset() {
        stats.clear()
        openLines.clear()
    }

    fun get(sku: Sku): ProductStats? = stats[sku]

    /** Best sellers by units purchased, ties broken by SKU for deterministic output. */
    fun topSellers(n: Int): List<ProductStats> =
        stats.values.sortedWith(compareByDescending<ProductStats> { it.unitsPurchased }.thenBy { it.sku.value }).take(n)
}

/** Daily sales figures, bucketed by the UTC date the checkout was recorded. */
data class DailySales(val date: LocalDate, val orders: Int, val revenue: Money)

/** Conversion funnel and revenue. Uses only event facts (the recorded total), never recomputes prices. */
class SalesReportProjection : Projection<CartEvent> {
    override val name = "sales-report"
    var cartsOpened = 0
        private set
    var checkouts = 0
        private set
    var abandoned = 0
        private set
    var couponsUsed = 0
        private set
    var revenue = Money.ZERO
        private set
    private val daily = java.util.TreeMap<LocalDate, DailySales>()
    private val withCoupon = HashSet<String>()

    override fun apply(envelope: EventEnvelope<CartEvent>) {
        when (val e = envelope.event) {
            is CartOpened -> cartsOpened++
            is CouponApplied -> withCoupon += envelope.streamId
            CouponRemoved -> withCoupon -= envelope.streamId
            is CartCheckedOut -> {
                checkouts++
                revenue += e.total
                if (withCoupon.remove(envelope.streamId)) couponsUsed++
                val day = envelope.recordedAt.atZone(ZoneOffset.UTC).toLocalDate()
                val prev = daily[day] ?: DailySales(day, 0, Money.ZERO)
                daily[day] = prev.copy(orders = prev.orders + 1, revenue = prev.revenue + e.total)
            }
            is CartAbandoned -> {
                abandoned++
                withCoupon -= envelope.streamId
            }
            is ItemAdded, is ItemRemoved, is ItemQuantityChanged -> Unit
        }
    }

    override fun reset() {
        cartsOpened = 0
        checkouts = 0
        abandoned = 0
        couponsUsed = 0
        revenue = Money.ZERO
        daily.clear()
        withCoupon.clear()
    }

    /** Checked-out carts as a percentage of carts that reached a final state. */
    val conversionRate: Double
        get() = if (checkouts + abandoned == 0) 0.0 else 100.0 * checkouts / (checkouts + abandoned)

    val averageOrderValue: Money
        get() = if (checkouts == 0) Money.ZERO else Money(revenue.cents / checkouts)

    fun dailySales(): List<DailySales> = daily.values.toList()
}
