package cart.app

import cart.domain.Cart
import cart.domain.CartCommand
import cart.domain.CartEvent
import cart.domain.CartId
import cart.domain.CartRuleViolation
import cart.domain.CartState
import cart.domain.Money
import cart.domain.Sku
import cart.eventsourcing.CommandResult
import cart.eventsourcing.EventEnvelope
import cart.eventsourcing.EventSourcedRepository
import cart.eventsourcing.EventStore
import cart.eventsourcing.Loaded
import cart.eventsourcing.SnapshotPolicy
import cart.eventsourcing.SnapshotStore

data class Product(val sku: Sku, val name: String, val price: Money)

/** Read-only product lookup. In production this would call a catalog service; here it is mocked. */
fun interface ProductCatalog {
    fun find(sku: Sku): Product?
}

/** Resolves coupon codes to a percentage discount (null when the code is unknown). */
fun interface CouponBook {
    fun percentOff(code: String): Int?
}

/**
 * Application service: translates user intents into cart commands, enriching them with data
 * from outside the aggregate (current prices, coupon values) *before* the decision is made.
 * Once enriched, the values are captured in events, so replay never depends on these lookups.
 */
class CartService(
    private val repository: EventSourcedRepository<CartState, CartCommand, CartEvent>,
    private val events: EventStore<CartEvent>,
    private val catalog: ProductCatalog,
    private val coupons: CouponBook,
) {
    fun open(cartId: CartId, customerId: String) = execute(cartId, CartCommand.OpenCart(customerId))

    fun addItem(cartId: CartId, sku: Sku, quantity: Int = 1): CommandResult<CartState, CartEvent> {
        val product = catalog.find(sku) ?: throw CartRuleViolation("unknown product $sku")
        return execute(cartId, CartCommand.AddItem(sku, quantity, product.price))
    }

    fun removeItem(cartId: CartId, sku: Sku) = execute(cartId, CartCommand.RemoveItem(sku))

    fun changeQuantity(cartId: CartId, sku: Sku, quantity: Int) = execute(cartId, CartCommand.ChangeQuantity(sku, quantity))

    fun applyCoupon(cartId: CartId, code: String): CommandResult<CartState, CartEvent> {
        val normalized = code.trim().uppercase()
        val percent = coupons.percentOff(normalized) ?: throw CartRuleViolation("unknown coupon '$code'")
        return execute(cartId, CartCommand.ApplyCoupon(normalized, percent))
    }

    fun removeCoupon(cartId: CartId) = execute(cartId, CartCommand.RemoveCoupon)

    fun checkout(cartId: CartId) = execute(cartId, CartCommand.Checkout)

    fun abandon(cartId: CartId, reason: String) = execute(cartId, CartCommand.Abandon(reason))

    fun load(cartId: CartId): Loaded<CartState> = repository.load(cartId.streamId)

    fun history(cartId: CartId): List<EventEnvelope<CartEvent>> = events.readStream(cartId.streamId)

    fun productName(sku: Sku): String = catalog.find(sku)?.name ?: sku.value

    private fun execute(cartId: CartId, command: CartCommand) = repository.handle(cartId.streamId, command)

    companion object {
        fun create(
            events: EventStore<CartEvent>,
            snapshots: SnapshotStore<CartState>?,
            snapshotPolicy: SnapshotPolicy,
            catalog: ProductCatalog = DemoCatalog,
            coupons: CouponBook = DemoCoupons,
        ) = CartService(EventSourcedRepository(Cart, events, snapshots, snapshotPolicy), events, catalog, coupons)
    }
}

/** A small fixed catalog standing in for a real product service. */
object DemoCatalog : ProductCatalog {
    val products: List<Product> = listOf(
        Product(Sku("MUG-001"), "Ceramic mug", Money(1250)),
        Product(Sku("TEE-002"), "Logo t-shirt", Money(2400)),
        Product(Sku("BAG-003"), "Canvas tote bag", Money(1800)),
        Product(Sku("PEN-004"), "Gel pen 3-pack", Money(499)),
        Product(Sku("NBK-005"), "Dot-grid notebook", Money(899)),
    )
    private val bySku = products.associateBy { it.sku }

    override fun find(sku: Sku) = bySku[sku]
}

object DemoCoupons : CouponBook {
    val codes = mapOf("WELCOME10" to 10, "HOLIDAY25" to 25)

    override fun percentOff(code: String) = codes[code]
}
