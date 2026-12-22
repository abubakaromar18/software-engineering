package cart

import cart.codec.CartEventCodec
import cart.codec.CartStateCodec
import cart.codec.CodecException
import cart.codec.Record
import cart.domain.CartEvent
import cart.domain.CartId
import cart.domain.CartStatus
import cart.domain.Money
import cart.domain.Sku
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Test

class ValuesAndCodecTest {
    private val codec = CartEventCodec()

    @Test
    fun `money formats, parses and rounds half-up`() {
        assertEquals("$12.05", Money(1205).toString())
        assertEquals("-$0.07", Money(-7).toString())
        assertEquals(Money(1250), Money.parse("12.5"))
        assertEquals(Money(1000), Money.parse("10"))
        assertEquals(Money(13), Money(25).percent(50)) // 12.5 -> 13
        assertThrows(IllegalArgumentException::class.java) { Money.parse("ten") }
        assertThrows(ArithmeticException::class.java) { Money(Long.MAX_VALUE) + Money(1) }
    }

    @Test
    fun `identifiers are validated`() {
        assertThrows(IllegalArgumentException::class.java) { Sku("mug 1") }
        assertThrows(IllegalArgumentException::class.java) { CartId("has space") }
        assertEquals(CartId("a-1"), CartId.fromStreamId("cart-a-1"))
        assertNull(CartId.fromStreamId("order-1"))
    }

    @Test
    fun `every event type round-trips`() {
        val events = listOf(
            CartEvent.CartOpened("alice"),
            CartEvent.ItemAdded(MUG, 3, Money(1250)),
            CartEvent.ItemRemoved(TEE),
            CartEvent.ItemQuantityChanged(PEN, 7),
            CartEvent.CouponApplied("WELCOME10", 10),
            CartEvent.CouponRemoved,
            CartEvent.CartCheckedOut(Money(4321)),
            CartEvent.CartAbandoned("tab closed & cart lost = sad\nnew line"),
        )
        for (e in events) assertEquals(e, codec.decode(codec.encode(e)))
    }

    @Test
    fun `encoding is a single line and escapes delimiters`() {
        val text = codec.encode(CartEvent.CartAbandoned("a&b=c?d\te\nf"))
        assertEquals(false, text.contains('\n') || text.contains('\t'))
        assertEquals(1, text.count { it == '?' })
    }

    @Test
    fun `v1 ItemAdded with a dollar price is upcast to cents`() {
        val legacy = "ItemAdded@1?sku=MUG-001&quantity=2&price=12.50"
        assertEquals(CartEvent.ItemAdded(MUG, 2, Money(1250)), codec.decode(legacy))
        // Re-encoding writes the current schema.
        assertEquals("ItemAdded@2?sku=MUG-001&quantity=2&unitPriceCents=1250", codec.encode(codec.decode(legacy)))
    }

    @Test
    fun `unknown types, versions and malformed records are rejected`() {
        assertThrows(CodecException::class.java) { codec.decode("Teleported@1?x=1") }
        assertThrows(CodecException::class.java) { codec.decode("CartOpened@7?customerId=a") }
        assertThrows(CodecException::class.java) { codec.decode("CartOpened@1") }
        assertThrows(CodecException::class.java) { codec.decode("ItemAdded@2?sku=bad sku&quantity=1&unitPriceCents=1") }
        assertThrows(CodecException::class.java) { Record.decode("NoVersion?x=1") }
        assertThrows(CodecException::class.java) { Record.decode("A@1?novalue") }
    }

    @Test
    fun `cart state snapshot round-trips preserving line order`() {
        val state = stateOf(opened("bob"), added(TEE, 1, 2400), added(MUG, 2, 1250), CartEvent.CouponApplied("HOLIDAY25", 25))
        val stateCodec = CartStateCodec()
        val back = stateCodec.decode(stateCodec.encode(state))
        assertEquals(state, back)
        assertEquals(listOf(TEE, MUG), back.lines.keys.toList())
        assertEquals(CartStatus.NEW, stateCodec.decode(stateCodec.encode(stateOf())).status)
        assertThrows(CodecException::class.java) { stateCodec.decode("CartSnapshot@2?status=OPEN&lines=0") }
    }
}
