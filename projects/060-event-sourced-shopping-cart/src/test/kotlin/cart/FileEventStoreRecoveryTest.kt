package cart

import cart.codec.CartEventCodec
import cart.eventsourcing.ExpectedVersion
import cart.store.CorruptLogException
import cart.store.FileEventStore
import java.nio.file.Files
import java.nio.file.Path
import java.nio.file.StandardOpenOption.APPEND
import org.junit.Assert.assertEquals
import org.junit.Assert.assertThrows
import org.junit.Test

class FileEventStoreRecoveryTest {
    private val codec = CartEventCodec()
    private val log: Path = tempDir().resolve("events.log")

    private fun open() = FileEventStore.open(log, codec, testClock(), fsync = false)

    private fun seed() = open().use {
        it.append("cart-a", ExpectedVersion.NoStream, listOf(opened(), added(MUG, 2, 1250)))
        it.append("cart-b", ExpectedVersion.NoStream, listOf(opened("bob")))
    }

    private fun lines() = Files.readAllLines(log)

    @Test
    fun `events survive reopening with identical metadata`() {
        val before = open().use {
            it.append("cart-a", ExpectedVersion.NoStream, listOf(opened(), added(MUG, 2, 1250)))
            it.readAll()
        }
        open().use { reopened ->
            assertEquals(before, reopened.readAll())
            assertEquals(0L, reopened.recoveredBytes)
            reopened.append("cart-a", ExpectedVersion.Exactly(2), listOf(added(PEN, 1, 499)))
            assertEquals(3L, reopened.lastPosition())
        }
    }

    @Test
    fun `only the last event of a batch carries the commit marker`() {
        seed()
        assertEquals(listOf("0", "1", "1"), lines().map { it.split('\t')[5] })
    }

    @Test
    fun `a torn final line is truncated on open`() {
        seed()
        val torn = "deadbeef\t4\tcart-b\t2\t2026"
        Files.writeString(log, torn, APPEND)
        open().use {
            assertEquals(3L, it.lastPosition())
            assertEquals(torn.length.toLong(), it.recoveredBytes)
        }
        assertEquals(3, lines().size)
    }

    @Test
    fun `an unfinished multi-event batch is rolled back as a whole`() {
        seed()
        // Simulate a crash after the first line of a two-event batch reached disk.
        val partial = open().use {
            it.append("cart-c", ExpectedVersion.NoStream, listOf(opened("cara"), added(TEE, 1, 2400)))
            lines()[3]
        }
        val committed = lines().take(3)
        Files.write(log, committed + partial)
        open().use {
            assertEquals(3L, it.lastPosition())
            assertEquals(0L, it.streamVersion("cart-c"))
            // The store is usable again and positions continue from the committed prefix.
            assertEquals(4L, it.append("cart-c", ExpectedVersion.NoStream, listOf(opened("cara"))).single().globalPosition)
        }
    }

    @Test
    fun `corruption followed by committed data is reported, not silently dropped`() {
        seed()
        val ls = lines().toMutableList()
        ls[1] = ls[1].replace("MUG-001", "MUG-009") // checksum no longer matches
        Files.write(log, ls)
        assertThrows(CorruptLogException::class.java) { open() }
    }

    @Test
    fun `an intact line whose payload cannot be decoded is reported`() {
        seed()
        open().close()
        val body = "4\tcart-b\t2\t2026-12-01T10:00:00Z\t1\tTeleported@1"
        val crc = java.util.zip.CRC32().apply { update(body.toByteArray()) }.value.toString(16).padStart(8, '0')
        Files.writeString(log, "$crc\t$body\n", APPEND)
        assertThrows(CorruptLogException::class.java) { open() }
    }
}
