package cart

import cart.cli.SteppingClock
import cart.domain.Cart
import cart.domain.CartCommand
import cart.domain.CartEvent
import cart.domain.CartRuleViolation
import cart.domain.CartState
import cart.domain.Money
import cart.domain.Sku
import java.nio.file.Files
import java.nio.file.Path
import java.time.Clock
import java.time.Duration
import java.time.Instant
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue

val MUG = Sku("MUG-001")
val TEE = Sku("TEE-002")
val PEN = Sku("PEN-004")

fun testClock(): Clock = SteppingClock(Instant.parse("2026-12-01T10:00:00Z"), Duration.ofMinutes(1))

fun tempDir(): Path = Files.createTempDirectory("cart-test").also { it.toFile().deleteOnExit() }

fun opened(customer: String = "alice") = CartEvent.CartOpened(customer)

fun added(sku: Sku, qty: Int, cents: Long) = CartEvent.ItemAdded(sku, qty, Money(cents))

/** Given-when-then helper for the aggregate: replays [given], decides [command]. */
fun decide(given: List<CartEvent>, command: CartCommand): List<CartEvent> =
    Cart.decide(Cart.replay(given), command)

fun assertDecides(given: List<CartEvent>, command: CartCommand, expected: List<CartEvent>) {
    assertEquals(expected, decide(given, command))
}

fun assertRejects(given: List<CartEvent>, command: CartCommand, messagePart: String) {
    val e = assertThrows(CartRuleViolation::class.java) { decide(given, command) }
    assertTrue("expected '$messagePart' in '${e.message}'", messagePart in (e.message ?: ""))
}

fun stateOf(vararg events: CartEvent): CartState = Cart.replay(events.toList())
