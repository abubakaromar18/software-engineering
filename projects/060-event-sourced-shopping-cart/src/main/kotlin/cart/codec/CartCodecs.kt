package cart.codec

import cart.domain.CartEvent
import cart.domain.CartEvent.CartAbandoned
import cart.domain.CartEvent.CartCheckedOut
import cart.domain.CartEvent.CartOpened
import cart.domain.CartEvent.CouponApplied
import cart.domain.CartEvent.CouponRemoved
import cart.domain.CartEvent.ItemAdded
import cart.domain.CartEvent.ItemQuantityChanged
import cart.domain.CartEvent.ItemRemoved
import cart.domain.CartLine
import cart.domain.CartState
import cart.domain.CartStatus
import cart.domain.Coupon
import cart.domain.Money
import cart.domain.Sku

/**
 * Rewrites an old record shape into the current one *while reading*. Stored events are immutable,
 * so schema evolution happens here instead of by migrating the log.
 */
fun interface Upcaster {
    /** Returns the upgraded record, or the input unchanged if this upcaster does not apply. */
    fun upcast(record: Record): Record
}

/**
 * `ItemAdded@1` stored the price as a dollar string (`price=12.50`); version 2 stores integer
 * cents (`unitPriceCents=1250`) to remove any parsing ambiguity.
 */
val itemAddedV1toV2 = Upcaster { r ->
    if (r.type != "ItemAdded" || r.schemaVersion != 1) {
        r
    } else {
        val fields = LinkedHashMap(r.fields)
        val price = fields.remove("price") ?: throw CodecException("ItemAdded@1 is missing field 'price'")
        fields["unitPriceCents"] = Money.parse(price).cents.toString()
        Record("ItemAdded", 2, fields)
    }
}

/** Codec for [CartEvent], applying [upcasters] in order before decoding. */
class CartEventCodec(private val upcasters: List<Upcaster> = listOf(itemAddedV1toV2)) : Codec<CartEvent> {
    override fun toRecord(value: CartEvent): Record = when (value) {
        is CartOpened -> Record("CartOpened", 1, mapOf("customerId" to value.customerId))
        is ItemAdded -> Record(
            "ItemAdded", 2,
            mapOf("sku" to value.sku.value, "quantity" to "${value.quantity}", "unitPriceCents" to "${value.unitPrice.cents}"),
        )
        is ItemRemoved -> Record("ItemRemoved", 1, mapOf("sku" to value.sku.value))
        is ItemQuantityChanged -> Record("ItemQuantityChanged", 1, mapOf("sku" to value.sku.value, "quantity" to "${value.quantity}"))
        is CouponApplied -> Record("CouponApplied", 1, mapOf("code" to value.code, "percentOff" to "${value.percentOff}"))
        CouponRemoved -> Record("CouponRemoved", 1, emptyMap())
        is CartCheckedOut -> Record("CartCheckedOut", 1, mapOf("totalCents" to "${value.total.cents}"))
        is CartAbandoned -> Record("CartAbandoned", 1, mapOf("reason" to value.reason))
    }

    override fun fromRecord(record: Record): CartEvent {
        val r = upcasters.fold(record) { acc, u -> u.upcast(acc) }
        val expectedVersion = if (r.type == "ItemAdded") 2 else 1
        if (r.schemaVersion != expectedVersion) {
            throw CodecException("no upcaster from ${r.type}@${r.schemaVersion} to @$expectedVersion")
        }
        return when (r.type) {
            "CartOpened" -> CartOpened(r.field("customerId"))
            "ItemAdded" -> ItemAdded(sku(r), r.intField("quantity"), Money(r.longField("unitPriceCents")))
            "ItemRemoved" -> ItemRemoved(sku(r))
            "ItemQuantityChanged" -> ItemQuantityChanged(sku(r), r.intField("quantity"))
            "CouponApplied" -> CouponApplied(r.field("code"), r.intField("percentOff"))
            "CouponRemoved" -> CouponRemoved
            "CartCheckedOut" -> CartCheckedOut(Money(r.longField("totalCents")))
            "CartAbandoned" -> CartAbandoned(r.field("reason"))
            else -> throw CodecException("unknown event type '${r.type}'")
        }
    }

    private fun sku(r: Record) = try {
        Sku(r.field("sku"))
    } catch (e: IllegalArgumentException) {
        throw CodecException(e.message ?: "bad sku", e)
    }
}

/**
 * Codec for snapshots of [CartState]. Lines are flattened as `line.N.sku`, `line.N.qty`,
 * `line.N.price` to fit the flat record model.
 *
 * Snapshots are *not* upcast: when the state shape changes, bump [SCHEMA_VERSION]; old snapshots
 * then fail to decode and the repository silently falls back to a full replay.
 */
class CartStateCodec : Codec<CartState> {
    override fun toRecord(value: CartState): Record {
        val fields = linkedMapOf("status" to value.status.name)
        value.customerId?.let { fields["customerId"] = it }
        value.coupon?.let {
            fields["coupon.code"] = it.code
            fields["coupon.percentOff"] = "${it.percentOff}"
        }
        fields["lines"] = "${value.lines.size}"
        value.lines.values.forEachIndexed { i, line ->
            fields["line.$i.sku"] = line.sku.value
            fields["line.$i.qty"] = "${line.quantity}"
            fields["line.$i.price"] = "${line.unitPrice.cents}"
        }
        return Record(TYPE, SCHEMA_VERSION, fields)
    }

    override fun fromRecord(record: Record): CartState {
        if (record.type != TYPE || record.schemaVersion != SCHEMA_VERSION) {
            throw CodecException("unsupported snapshot ${record.type}@${record.schemaVersion}")
        }
        val status = CartStatus.entries.firstOrNull { it.name == record.field("status") }
            ?: throw CodecException("unknown cart status '${record.field("status")}'")
        val lines = LinkedHashMap<Sku, CartLine>()
        repeat(record.intField("lines")) { i ->
            val sku = Sku(record.field("line.$i.sku"))
            lines[sku] = CartLine(sku, record.intField("line.$i.qty"), Money(record.longField("line.$i.price")))
        }
        val coupon = record.fields["coupon.code"]?.let { Coupon(it, record.intField("coupon.percentOff")) }
        return CartState(status, record.fields["customerId"], lines, coupon)
    }

    companion object {
        const val TYPE = "CartSnapshot"
        const val SCHEMA_VERSION = 1
    }
}
