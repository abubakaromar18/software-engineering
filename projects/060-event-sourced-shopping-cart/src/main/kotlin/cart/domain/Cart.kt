package cart.domain

import cart.domain.CartCommand.Abandon
import cart.domain.CartCommand.AddItem
import cart.domain.CartCommand.ApplyCoupon
import cart.domain.CartCommand.ChangeQuantity
import cart.domain.CartCommand.Checkout
import cart.domain.CartCommand.OpenCart
import cart.domain.CartCommand.RemoveCoupon
import cart.domain.CartCommand.RemoveItem
import cart.domain.CartEvent.CartAbandoned
import cart.domain.CartEvent.CartCheckedOut
import cart.domain.CartEvent.CartOpened
import cart.domain.CartEvent.CouponApplied
import cart.domain.CartEvent.CouponRemoved
import cart.domain.CartEvent.ItemAdded
import cart.domain.CartEvent.ItemQuantityChanged
import cart.domain.CartEvent.ItemRemoved
import cart.eventsourcing.Aggregate

enum class CartStatus { NEW, OPEN, CHECKED_OUT, ABANDONED }

data class CartLine(val sku: Sku, val quantity: Int, val unitPrice: Money) {
    val lineTotal: Money get() = unitPrice * quantity
}

data class Coupon(val code: String, val percentOff: Int)

/**
 * The cart's decision state: only what [Cart.decide] needs to enforce the rules. Lines keep
 * insertion order (a [LinkedHashMap] under the hood) so output is stable.
 */
data class CartState(
    val status: CartStatus = CartStatus.NEW,
    val customerId: String? = null,
    val lines: Map<Sku, CartLine> = emptyMap(),
    val coupon: Coupon? = null,
) {
    val subtotal: Money get() = lines.values.fold(Money.ZERO) { acc, line -> acc + line.lineTotal }
    val discount: Money get() = coupon?.let { subtotal.percent(it.percentOff) } ?: Money.ZERO
    val total: Money get() = subtotal - discount
    val itemCount: Int get() = lines.values.sumOf { it.quantity }
}

/** The shopping-cart aggregate: business rules live in [decide], state transitions in [evolve]. */
object Cart : Aggregate<CartState, CartCommand, CartEvent> {
    const val MAX_LINES = 25
    const val MAX_QUANTITY = 99
    val COUPON_RANGE = 1..90

    override val initialState = CartState()

    override fun decide(state: CartState, command: CartCommand): List<CartEvent> = when (command) {
        is OpenCart -> {
            rule(state.status == CartStatus.NEW) { "cart already exists" }
            rule(command.customerId.isNotBlank()) { "customer id must not be blank" }
            listOf(CartOpened(command.customerId))
        }
        is AddItem -> {
            requireOpen(state)
            val existing = state.lines[command.sku]
            rule(command.quantity in 1..MAX_QUANTITY) { "quantity must be 1..$MAX_QUANTITY" }
            rule(command.unitPrice > Money.ZERO) { "unit price must be positive" }
            rule(existing != null || state.lines.size < MAX_LINES) { "a cart holds at most $MAX_LINES lines" }
            val newQuantity = (existing?.quantity ?: 0) + command.quantity
            rule(newQuantity <= MAX_QUANTITY) { "${command.sku} would exceed $MAX_QUANTITY units" }
            // The price is locked in when the SKU first enters the cart.
            listOf(ItemAdded(command.sku, command.quantity, existing?.unitPrice ?: command.unitPrice))
        }
        is RemoveItem -> {
            requireOpen(state)
            rule(command.sku in state.lines) { "${command.sku} is not in the cart" }
            listOf(ItemRemoved(command.sku))
        }
        is ChangeQuantity -> {
            requireOpen(state)
            val line = state.lines[command.sku] ?: throw CartRuleViolation("${command.sku} is not in the cart")
            rule(command.quantity in 0..MAX_QUANTITY) { "quantity must be 0..$MAX_QUANTITY" }
            when (command.quantity) {
                line.quantity -> emptyList()
                0 -> listOf(ItemRemoved(command.sku))
                else -> listOf(ItemQuantityChanged(command.sku, command.quantity))
            }
        }
        is ApplyCoupon -> {
            requireOpen(state)
            rule(command.percentOff in COUPON_RANGE) { "coupon discount must be ${COUPON_RANGE.first}..${COUPON_RANGE.last}%" }
            val current = state.coupon
            when {
                current == Coupon(command.code, command.percentOff) -> emptyList()
                current != null -> throw CartRuleViolation("coupon ${current.code} already applied; remove it first")
                else -> listOf(CouponApplied(command.code, command.percentOff))
            }
        }
        RemoveCoupon -> {
            requireOpen(state)
            if (state.coupon == null) emptyList() else listOf(CouponRemoved)
        }
        Checkout -> {
            requireOpen(state)
            rule(state.lines.isNotEmpty()) { "cannot check out an empty cart" }
            listOf(CartCheckedOut(state.total))
        }
        is Abandon -> {
            requireOpen(state)
            listOf(CartAbandoned(command.reason.ifBlank { "unspecified" }))
        }
    }

    override fun evolve(state: CartState, event: CartEvent): CartState = when (event) {
        is CartOpened -> state.copy(status = CartStatus.OPEN, customerId = event.customerId)
        is ItemAdded -> {
            val existing = state.lines[event.sku]
            val line = existing?.copy(quantity = existing.quantity + event.quantity)
                ?: CartLine(event.sku, event.quantity, event.unitPrice)
            state.copy(lines = state.lines + (event.sku to line))
        }
        is ItemRemoved -> state.copy(lines = state.lines - event.sku)
        is ItemQuantityChanged -> {
            // Tolerant by design: evolve must accept any recorded fact, even one for a missing line.
            val line = state.lines[event.sku] ?: return state
            state.copy(lines = state.lines + (event.sku to line.copy(quantity = event.quantity)))
        }
        is CouponApplied -> state.copy(coupon = Coupon(event.code, event.percentOff))
        CouponRemoved -> state.copy(coupon = null)
        is CartCheckedOut -> state.copy(status = CartStatus.CHECKED_OUT)
        is CartAbandoned -> state.copy(status = CartStatus.ABANDONED)
    }

    private fun requireOpen(state: CartState) = when (state.status) {
        CartStatus.OPEN -> Unit
        CartStatus.NEW -> throw CartRuleViolation("cart does not exist")
        CartStatus.CHECKED_OUT -> throw CartRuleViolation("cart is already checked out")
        CartStatus.ABANDONED -> throw CartRuleViolation("cart was abandoned")
    }

    private inline fun rule(condition: Boolean, message: () -> String) {
        if (!condition) throw CartRuleViolation(message())
    }
}
