package cart.domain

/** Money as an integer number of cents, so totals never suffer floating-point drift. */
@JvmInline
value class Money(val cents: Long) : Comparable<Money> {
    operator fun plus(other: Money) = Money(Math.addExact(cents, other.cents))

    operator fun minus(other: Money) = Money(Math.subtractExact(cents, other.cents))

    operator fun times(quantity: Int) = Money(Math.multiplyExact(cents, quantity.toLong()))

    /** [percent]% of this amount, rounded half-up to the nearest cent. */
    fun percent(percent: Int): Money = Money((cents * percent + 50) / 100)

    override fun compareTo(other: Money) = cents.compareTo(other.cents)

    override fun toString(): String {
        val sign = if (cents < 0) "-" else ""
        val abs = Math.abs(cents)
        return "$sign$%d.%02d".format(abs / 100, abs % 100)
    }

    companion object {
        val ZERO = Money(0)

        /** Parses "12", "12.5" or "12.50" (dollars) into cents. Used by the v1 event upcaster. */
        fun parse(text: String): Money {
            val value = text.trim().toBigDecimalOrNull()
                ?: throw IllegalArgumentException("not a money amount: '$text'")
            return Money(value.movePointRight(2).setScale(0, java.math.RoundingMode.HALF_UP).longValueExact())
        }
    }
}

/** Stock-keeping unit: upper-case letters, digits and dashes, e.g. `MUG-001`. */
@JvmInline
value class Sku(val value: String) {
    init {
        require(PATTERN.matches(value)) { "invalid SKU '$value' (expected e.g. MUG-001)" }
    }

    override fun toString() = value

    companion object {
        private val PATTERN = Regex("[A-Z0-9][A-Z0-9-]{1,31}")
    }
}

/** Identifier of a cart; also used as its event-stream id (prefixed, see [streamId]). */
@JvmInline
value class CartId(val value: String) {
    init {
        require(PATTERN.matches(value)) { "invalid cart id '$value' (letters, digits, '-', '_')" }
    }

    val streamId: String get() = "cart-$value"

    override fun toString() = value

    companion object {
        private val PATTERN = Regex("[A-Za-z0-9_-]{1,64}")

        fun fromStreamId(streamId: String): CartId? =
            streamId.takeIf { it.startsWith("cart-") }?.let { CartId(it.removePrefix("cart-")) }
    }
}
