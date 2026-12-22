package cart

import cart.domain.Cart
import cart.domain.CartCommand.Abandon
import cart.domain.CartCommand.AddItem
import cart.domain.CartCommand.ApplyCoupon
import cart.domain.CartCommand.ChangeQuantity
import cart.domain.CartCommand.Checkout
import cart.domain.CartCommand.OpenCart
import cart.domain.CartCommand.RemoveCoupon
import cart.domain.CartCommand.RemoveItem
import cart.domain.CartEvent
import cart.domain.CartEvent.CartAbandoned
import cart.domain.CartEvent.CartCheckedOut
import cart.domain.CartEvent.CouponApplied
import cart.domain.CartEvent.CouponRemoved
import cart.domain.CartEvent.ItemQuantityChanged
import cart.domain.CartEvent.ItemRemoved
import cart.domain.CartStatus
import cart.domain.Money
import cart.domain.Sku
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class CartAggregateTest {
    private val withMug = listOf(opened(), added(MUG, 2, 1250))

    @Test
    fun `opening a new cart emits CartOpened`() =
        assertDecides(emptyList(), OpenCart("alice"), listOf(opened("alice")))

    @Test
    fun `a cart cannot be opened twice`() = assertRejects(listOf(opened()), OpenCart("bob"), "already exists")

    @Test
    fun `commands on a cart that was never opened are rejected`() =
        assertRejects(emptyList(), AddItem(MUG, 1, Money(100)), "does not exist")

    @Test
    fun `adding an existing sku keeps the original price`() =
        assertDecides(withMug, AddItem(MUG, 1, Money(9999)), listOf(added(MUG, 1, 1250)))

    @Test
    fun `quantity limits are enforced per line`() {
        assertRejects(withMug, AddItem(MUG, 98, Money(1250)), "exceed 99")
        assertRejects(withMug, AddItem(TEE, 0, Money(100)), "quantity must be")
        assertRejects(withMug, ChangeQuantity(MUG, 100), "quantity must be")
    }

    @Test
    fun `line count is capped`() {
        val full = listOf<CartEvent>(opened()) + (1..Cart.MAX_LINES).map { added(Sku("SKU-%03d".format(it)), 1, 100) }
        assertRejects(full, AddItem(Sku("SKU-999"), 1, Money(100)), "at most")
        // Topping up an existing line is still allowed when the cart is full.
        assertDecides(full, AddItem(Sku("SKU-001"), 1, Money(100)), listOf(added(Sku("SKU-001"), 1, 100)))
    }

    @Test
    fun `changing quantity to zero removes the line and same quantity is a no-op`() {
        assertDecides(withMug, ChangeQuantity(MUG, 0), listOf(ItemRemoved(MUG)))
        assertDecides(withMug, ChangeQuantity(MUG, 2), emptyList())
        assertDecides(withMug, ChangeQuantity(MUG, 5), listOf(ItemQuantityChanged(MUG, 5)))
        assertRejects(withMug, RemoveItem(TEE), "not in the cart")
    }

    @Test
    fun `coupons apply once, are idempotent and can be removed`() {
        val withCoupon = withMug + CouponApplied("WELCOME10", 10)
        assertDecides(withMug, ApplyCoupon("WELCOME10", 10), listOf(CouponApplied("WELCOME10", 10)))
        assertDecides(withCoupon, ApplyCoupon("WELCOME10", 10), emptyList())
        assertRejects(withCoupon, ApplyCoupon("HOLIDAY25", 25), "already applied")
        assertRejects(withMug, ApplyCoupon("HUGE", 95), "coupon discount")
        assertDecides(withCoupon, RemoveCoupon, listOf(CouponRemoved))
        assertDecides(withMug, RemoveCoupon, emptyList())
    }

    @Test
    fun `checkout records the discounted total and closes the cart`() {
        val given = withMug + added(PEN, 1, 499) + CouponApplied("HOLIDAY25", 25)
        // subtotal 2999, 25% = 749.75 -> 750 (half-up), total 2249
        assertDecides(given, Checkout, listOf(CartCheckedOut(Money(2249))))
        val closed = given + CartCheckedOut(Money(2249))
        assertRejects(closed, AddItem(MUG, 1, Money(1250)), "already checked out")
        assertRejects(closed, Abandon("x"), "already checked out")
    }

    @Test
    fun `empty carts cannot be checked out`() = assertRejects(listOf(opened()), Checkout, "empty cart")

    @Test
    fun `abandoned carts reject further changes`() {
        assertDecides(withMug, Abandon(" "), listOf(CartAbandoned("unspecified")))
        assertRejects(withMug + CartAbandoned("timeout"), Checkout, "abandoned")
    }

    @Test
    fun `evolve folds events into state with derived totals`() {
        val s = stateOf(opened(), added(MUG, 2, 1250), added(TEE, 1, 2400), added(MUG, 1, 1250), ItemRemoved(TEE), CouponApplied("X", 10))
        assertEquals(CartStatus.OPEN, s.status)
        assertEquals(listOf(MUG), s.lines.keys.toList())
        assertEquals(3, s.itemCount)
        assertEquals(Money(3750), s.subtotal)
        assertEquals(Money(375), s.discount)
        assertEquals(Money(3375), s.total)
        assertNull(stateOf(opened()).coupon)
    }

    @Test
    fun `evolve tolerates a quantity change for a missing line`() {
        val s = stateOf(opened(), ItemQuantityChanged(MUG, 3))
        assertEquals(0, s.lines.size)
    }
}
