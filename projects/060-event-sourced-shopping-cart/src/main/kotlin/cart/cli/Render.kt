package cart.cli

import cart.domain.CartEvent
import cart.domain.CartId
import cart.domain.CartState
import cart.domain.Sku
import cart.eventsourcing.EventEnvelope
import cart.eventsourcing.Loaded
import cart.projection.CartSummaryProjection
import cart.projection.ProductStatsProjection
import cart.projection.SalesReportProjection

/** Pure text formatting for CLI output, kept apart from command dispatch so it is easy to test. */
internal object Render {
    fun cart(id: CartId, loaded: Loaded<CartState>, productName: (Sku) -> String): String = buildString {
        val s = loaded.state
        appendLine("cart $id  [${s.status}]  customer=${s.customerId ?: "-"}  version=${loaded.version}")
        val origin = loaded.snapshotVersion?.let { "snapshot@v$it + ${loaded.replayed} event(s)" }
            ?: "full replay of ${loaded.replayed} event(s)"
        appendLine("loaded from: $origin")
        if (s.lines.isEmpty()) appendLine("  (no items)")
        for (line in s.lines.values) {
            appendLine("  %-8s %-20s %3d x %8s = %9s".format(line.sku, productName(line.sku), line.quantity, line.unitPrice, line.lineTotal))
        }
        appendLine("  %-42s %9s".format("subtotal", s.subtotal))
        s.coupon?.let { appendLine("  %-42s %9s".format("coupon ${it.code} (-${it.percentOff}%)", "-${s.discount}")) }
        append("  %-42s %9s".format("total", s.total))
    }

    fun history(events: List<EventEnvelope<CartEvent>>): String =
        if (events.isEmpty()) {
            "(no events)"
        } else {
            events.joinToString("\n") { "v%-3d #%-4d %s  %s".format(it.streamVersion, it.globalPosition, it.recordedAt, describe(it.event)) }
        }

    fun describe(event: CartEvent): String = when (event) {
        is CartEvent.CartOpened -> "CartOpened customer=${event.customerId}"
        is CartEvent.ItemAdded -> "ItemAdded ${event.sku} x${event.quantity} @ ${event.unitPrice}"
        is CartEvent.ItemRemoved -> "ItemRemoved ${event.sku}"
        is CartEvent.ItemQuantityChanged -> "ItemQuantityChanged ${event.sku} -> ${event.quantity}"
        is CartEvent.CouponApplied -> "CouponApplied ${event.code} (-${event.percentOff}%)"
        CartEvent.CouponRemoved -> "CouponRemoved"
        is CartEvent.CartCheckedOut -> "CartCheckedOut total=${event.total}"
        is CartEvent.CartAbandoned -> "CartAbandoned reason=${event.reason}"
    }

    fun report(
        carts: CartSummaryProjection,
        products: ProductStatsProjection,
        sales: SalesReportProjection,
    ): String = buildString {
        appendLine("== carts ==")
        if (carts.all().isEmpty()) appendLine("  (none)")
        for (c in carts.all()) appendLine("  %-12s %-10s %-12s items=%d".format(c.cartId, c.customerId, c.status, c.itemCount))
        appendLine("== sales ==")
        appendLine("  opened=${sales.cartsOpened} checked-out=${sales.checkouts} abandoned=${sales.abandoned} with-coupon=${sales.couponsUsed}")
        appendLine("  revenue=${sales.revenue} avg-order=${sales.averageOrderValue} conversion=%.1f%%".format(sales.conversionRate))
        for (d in sales.dailySales()) appendLine("  ${d.date}  orders=${d.orders}  revenue=${d.revenue}")
        appendLine("== top sellers ==")
        val top = products.topSellers(5)
        if (top.isEmpty()) appendLine("  (none)")
        for (p in top) appendLine("  %-8s purchased=%-3d added=%-3d removed=%d".format(p.sku, p.unitsPurchased, p.unitsAdded, p.unitsRemoved))
    }.trimEnd()
}
