package cart.domain

/**
 * Facts about a cart, named in the past tense. Events carry every value needed to replay them
 * (e.g. the unit price at the time of adding), so replay never consults the current catalog.
 */
sealed interface CartEvent {
    data class CartOpened(val customerId: String) : CartEvent

    /** Adds [quantity] units; if the SKU is already in the cart the quantities are summed. */
    data class ItemAdded(val sku: Sku, val quantity: Int, val unitPrice: Money) : CartEvent

    data class ItemRemoved(val sku: Sku) : CartEvent

    data class ItemQuantityChanged(val sku: Sku, val quantity: Int) : CartEvent

    data class CouponApplied(val code: String, val percentOff: Int) : CartEvent

    data object CouponRemoved : CartEvent

    /** Records the charged total so downstream consumers need not recompute pricing rules. */
    data class CartCheckedOut(val total: Money) : CartEvent

    data class CartAbandoned(val reason: String) : CartEvent
}

/** Intentions sent to the cart. Prices and coupon values are resolved by the application layer. */
sealed interface CartCommand {
    data class OpenCart(val customerId: String) : CartCommand

    data class AddItem(val sku: Sku, val quantity: Int, val unitPrice: Money) : CartCommand

    data class RemoveItem(val sku: Sku) : CartCommand

    /** Sets the line's quantity; 0 removes the line. */
    data class ChangeQuantity(val sku: Sku, val quantity: Int) : CartCommand

    data class ApplyCoupon(val code: String, val percentOff: Int) : CartCommand

    data object RemoveCoupon : CartCommand

    data object Checkout : CartCommand

    data class Abandon(val reason: String) : CartCommand
}

/** A business-rule violation. Distinct from technical failures so callers can report it plainly. */
class CartRuleViolation(message: String) : RuntimeException(message)
