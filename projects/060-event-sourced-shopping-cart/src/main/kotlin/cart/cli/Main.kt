package cart.cli

import cart.app.CartService
import cart.app.DemoCatalog
import cart.app.DemoCoupons
import cart.codec.CartEventCodec
import cart.codec.CartStateCodec
import cart.codec.CodecException
import cart.domain.CartEvent
import cart.domain.CartId
import cart.domain.CartRuleViolation
import cart.domain.Sku
import cart.eventsourcing.ConcurrencyException
import cart.eventsourcing.EventStore
import cart.eventsourcing.InMemorySnapshotStore
import cart.eventsourcing.ProjectionRunner
import cart.eventsourcing.SnapshotPolicy
import cart.projection.CartSummaryProjection
import cart.projection.ProductStatsProjection
import cart.projection.SalesReportProjection
import cart.store.CorruptLogException
import cart.store.FileEventStore
import cart.store.FileSnapshotStore
import cart.store.InMemoryEventStore
import java.io.PrintStream
import java.nio.file.Path
import java.time.Clock
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import kotlin.system.exitProcess

private const val USAGE = """usage: cart [--data DIR] [--snapshot-every N] <command> [args]

commands:
  open <cart> <customer>         open a new cart
  add <cart> <sku> [qty]         add units of a product (price comes from the catalog)
  remove <cart> <sku>            remove a line
  qty <cart> <sku> <n>           set a line's quantity (0 removes it)
  coupon <cart> <code>           apply a coupon (WELCOME10, HOLIDAY25)
  uncoupon <cart>                remove the coupon
  checkout <cart>                check the cart out
  abandon <cart> [reason]        abandon the cart
  show <cart>                    current state, and whether it came from a snapshot
  history <cart>                 the cart's event stream
  report                         rebuild all projections from the log and print them
  catalog                        list products and coupons
  demo                           run a scripted, in-memory walkthrough

options:
  --data DIR           event log + snapshot directory (default: ${'$'}CART_DATA_DIR or ./cart-data)
  --snapshot-every N   snapshot a cart every N events (default 5, 0 disables)"""

/** Parsed command line. */
internal data class Options(val dataDir: Path, val snapshotEvery: Int, val command: String, val args: List<String>)

internal class UsageException(message: String) : RuntimeException(message)

/**
 * Command-line front end. Streams and environment are injected so the CLI can be tested
 * in-process with exact output and exit codes.
 */
internal class Cli(
    private val out: PrintStream,
    private val err: PrintStream,
    private val env: Map<String, String> = System.getenv(),
) {
    fun run(argv: List<String>): Int = try {
        val options = parse(argv)
        if (options.command == "demo") {
            Demo(out).run()
        } else {
            execute(options)
        }
        0
    } catch (e: UsageException) {
        err.println("error: ${e.message}\n\n$USAGE")
        2
    } catch (e: CartRuleViolation) {
        err.println("rejected: ${e.message}")
        1
    } catch (e: ConcurrencyException) {
        err.println("conflict: ${e.message}")
        1
    } catch (e: CorruptLogException) {
        err.println("corrupt event log: ${e.message}")
        3
    } catch (e: CodecException) {
        err.println("corrupt event log: ${e.message}")
        3
    } catch (e: IllegalArgumentException) {
        err.println("invalid input: ${e.message}")
        2
    }

    internal fun parse(argv: List<String>): Options {
        var dataDir = Path.of(env["CART_DATA_DIR"] ?: "cart-data")
        var snapshotEvery = 5
        val rest = ArrayList<String>()
        val it = argv.iterator()
        while (it.hasNext()) {
            when (val arg = it.next()) {
                "--data" -> dataDir = Path.of(valueOf(it, arg))
                "--snapshot-every" -> snapshotEvery = valueOf(it, arg).toIntOrNull()?.takeIf { n -> n >= 0 }
                    ?: throw UsageException("--snapshot-every needs a non-negative integer")
                "-h", "--help" -> throw UsageException("help requested")
                else -> rest += arg
            }
        }
        if (rest.isEmpty()) throw UsageException("missing command")
        return Options(dataDir, snapshotEvery, rest.first(), rest.drop(1))
    }

    private fun valueOf(it: Iterator<String>, flag: String) =
        if (it.hasNext()) it.next() else throw UsageException("$flag needs a value")

    private fun execute(o: Options) {
        FileEventStore.open(o.dataDir.resolve("events.log"), CartEventCodec()).use { store ->
            val policy = if (o.snapshotEvery == 0) SnapshotPolicy.NEVER else SnapshotPolicy.everyNEvents(o.snapshotEvery)
            val service = CartService.create(store, FileSnapshotStore(o.dataDir.resolve("snapshots"), CartStateCodec()), policy)
            dispatch(o, service, store)
        }
    }

    private fun dispatch(o: Options, service: CartService, store: EventStore<CartEvent>) {
        val a = o.args
        fun arg(i: Int, name: String) = a.getOrNull(i) ?: throw UsageException("${o.command}: missing <$name>")
        fun cart() = CartId(arg(0, "cart"))
        fun sku() = Sku(arg(1, "sku").uppercase())
        fun int(i: Int, name: String) = arg(i, name).toIntOrNull() ?: throw UsageException("<$name> must be an integer")

        val result = when (o.command) {
            "open" -> service.open(cart(), arg(1, "customer"))
            "add" -> service.addItem(cart(), sku(), if (a.size > 2) int(2, "qty") else 1)
            "remove" -> service.removeItem(cart(), sku())
            "qty" -> service.changeQuantity(cart(), sku(), int(2, "n"))
            "coupon" -> service.applyCoupon(cart(), arg(1, "code"))
            "uncoupon" -> service.removeCoupon(cart())
            "checkout" -> service.checkout(cart())
            "abandon" -> service.abandon(cart(), a.drop(1).joinToString(" "))
            "show" -> return out.println(Render.cart(cart(), service.load(cart()), service::productName))
            "history" -> return out.println(Render.history(service.history(cart())))
            "report" -> return out.println(report(store))
            "catalog" -> return printCatalog()
            else -> throw UsageException("unknown command '${o.command}'")
        }
        if (result.appended.isEmpty()) {
            out.println("no change (cart ${cart()} at v${result.version})")
        } else {
            result.appended.forEach { out.println("v${it.streamVersion}  ${Render.describe(it.event)}") }
            out.println("total ${result.state.total}" + if (result.snapshotTaken) "  (snapshot saved at v${result.version})" else "")
        }
    }

    private fun printCatalog() {
        DemoCatalog.products.forEach { out.println("%-8s %-20s %8s".format(it.sku, it.name, it.price)) }
        DemoCoupons.codes.forEach { (code, pct) -> out.println("coupon %-10s -%d%%".format(code, pct)) }
    }
}

/** Builds every projection from scratch; read models are disposable and rebuilt on demand. */
internal fun report(store: EventStore<CartEvent>): String {
    val carts = CartSummaryProjection()
    val products = ProductStatsProjection()
    val sales = SalesReportProjection()
    listOf(carts, products, sales).forEach { ProjectionRunner(store, it).rebuild() }
    return Render.report(carts, products, sales)
}

/** Scripted walkthrough on an in-memory store with a deterministic clock. */
internal class Demo(private val out: PrintStream) {
    fun run() {
        val clock = SteppingClock(Instant.parse("2026-12-01T09:00:00Z"), Duration.ofMinutes(7))
        val store = InMemoryEventStore<CartEvent>(clock)
        val service = CartService.create(store, InMemorySnapshotStore(), SnapshotPolicy.everyNEvents(4))
        val (alice, bob, cara) = listOf("alice-1", "bob-1", "cara-1").map(::CartId)
        val mug = Sku("MUG-001")
        val tee = Sku("TEE-002")
        val pen = Sku("PEN-004")

        out.println("# 1. Commands become events")
        service.open(alice, "alice")
        service.addItem(alice, mug, 2)
        service.addItem(alice, tee)
        service.addItem(alice, pen, 3)
        service.changeQuantity(alice, pen, 1)
        service.applyCoupon(alice, "welcome10")
        out.println(Render.history(service.history(alice)))

        out.println("\n# 2. Loading uses the latest snapshot plus the tail of the stream")
        out.println(Render.cart(alice, service.load(alice), service::productName))

        out.println("\n# 3. Business rules are enforced by the aggregate")
        try {
            service.addItem(alice, mug, 98)
        } catch (e: CartRuleViolation) {
            out.println("rejected: ${e.message}")
        }

        service.checkout(alice)
        service.open(bob, "bob")
        service.addItem(bob, tee, 2)
        service.addItem(bob, mug)
        service.checkout(bob)
        service.open(cara, "cara")
        service.addItem(cara, pen, 2)
        service.abandon(cara, "timeout")

        out.println("\n# 4. Projections are built from the global log")
        val text = report(store)
        out.println(text)

        out.println("\n# 5. Rebuilding every projection from position 0 gives the same answer")
        out.println(if (report(store) == text) "rebuild matches: yes" else "rebuild matches: NO")
    }
}

/** A clock that advances by [step] each time it is read, giving distinct, readable timestamps. */
internal class SteppingClock(start: Instant, private val step: Duration) : Clock() {
    private var next = start

    override fun instant(): Instant = synchronized(this) { next.also { next = next + step } }

    override fun getZone() = ZoneOffset.UTC

    override fun withZone(zone: java.time.ZoneId?): Clock = this
}

fun main(args: Array<String>) {
    exitProcess(Cli(System.out, System.err).run(args.toList()))
}
