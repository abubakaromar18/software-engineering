package dev.omar.payments.idempotency;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertSame;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.payments.idempotency.IdempotencyOutcome.Executed;
import dev.omar.payments.idempotency.IdempotencyOutcome.InProgress;
import dev.omar.payments.idempotency.IdempotencyOutcome.KeyReused;
import dev.omar.payments.idempotency.IdempotencyOutcome.Replayed;
import dev.omar.payments.testsupport.MutableClock;
import java.nio.charset.StandardCharsets;
import java.time.Duration;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CountDownLatch;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Supplier;
import org.junit.jupiter.api.Nested;
import org.junit.jupiter.api.Test;

class IdempotencyServiceTest {

    private static final IdempotencyPolicy POLICY = new IdempotencyPolicy(Duration.ofHours(24), Duration.ofSeconds(30));
    private static final ScopedKey KEY = ScopedKey.of("client-a", "pay-123");
    private static final RequestFingerprint FP = fingerprint("{\"amount\":500}");
    private static final StoredResponse CREATED = new StoredResponse(201, "{\"id\":\"pay_1\"}", Map.of("Location", "/payments/pay_1"));

    private final MutableClock clock = MutableClock.startingAt("2026-03-01T12:00:00Z");
    private final InMemoryIdempotencyStore store = new InMemoryIdempotencyStore();
    private final IdempotencyService service = new IdempotencyService(store, POLICY, clock);
    private final AtomicInteger executions = new AtomicInteger();

    private static RequestFingerprint fingerprint(String body) {
        return RequestFingerprint.of("POST /payments", body.getBytes(StandardCharsets.UTF_8));
    }

    /** An operation that counts how often it really ran, which is what idempotency is about. */
    private Supplier<StoredResponse> counting(StoredResponse response) {
        return () -> {
            executions.incrementAndGet();
            return response;
        };
    }

    @Nested
    class FirstRequest {

        @Test
        void runsTheOperationAndReturnsItsResponse() {
            var outcome = service.execute(KEY, FP, counting(CREATED));

            assertSame(CREATED, assertInstanceOf(Executed.class, outcome).response());
            assertEquals(1, executions.get());
        }

        @Test
        void storesTheResponseAgainstTheKey() {
            service.execute(KEY, FP, counting(CREATED));

            var record = store.find(KEY).orElseThrow();
            assertEquals(IdempotencyRecord.Status.COMPLETED, record.status());
            assertSame(CREATED, record.response());
        }
    }

    @Nested
    class Retry {

        @Test
        void replaysTheStoredResponseWithoutRunningAgain() {
            service.execute(KEY, FP, counting(CREATED));

            var outcome = service.execute(KEY, FP, counting(new StoredResponse(201, "SHOULD NOT RUN", Map.of())));

            assertSame(CREATED, assertInstanceOf(Replayed.class, outcome).response());
            assertEquals(1, executions.get());
        }

        @Test
        void replaysClientErrorsToo() {
            // A decline or validation failure is a definite answer; retrying must not change it.
            var declined = new StoredResponse(402, "{\"status\":\"declined\"}", Map.of());
            service.execute(KEY, FP, counting(declined));

            assertSame(declined, assertInstanceOf(Replayed.class, service.execute(KEY, FP, counting(CREATED))).response());
            assertEquals(1, executions.get());
        }

        @Test
        void withDifferentPayloadIsRejectedAsKeyReuse() {
            service.execute(KEY, FP, counting(CREATED));

            var outcome = service.execute(KEY, fingerprint("{\"amount\":9999}"), counting(CREATED));

            assertInstanceOf(KeyReused.class, outcome);
            assertEquals(1, executions.get());
        }

        @Test
        void fromAnotherClientWithTheSameRawKeyIsIndependent() {
            service.execute(KEY, FP, counting(CREATED));

            var outcome = service.execute(ScopedKey.of("client-b", "pay-123"), FP, counting(CREATED));

            assertInstanceOf(Executed.class, outcome);
            assertEquals(2, executions.get());
        }

        @Test
        void afterRetentionExpiresRunsAsANewRequest() {
            service.execute(KEY, FP, counting(CREATED));
            clock.advance(POLICY.retention());

            assertInstanceOf(Executed.class, service.execute(KEY, FP, counting(CREATED)));
            assertEquals(2, executions.get());
        }
    }

    @Nested
    class Failures {

        @Test
        void serverErrorIsReturnedButNotStoredSoTheRetryRunsAgain() {
            var unavailable = new StoredResponse(503, "{\"title\":\"unavailable\"}", Map.of("Retry-After", "1"));

            assertSame(unavailable, assertInstanceOf(Executed.class, service.execute(KEY, FP, counting(unavailable))).response());
            assertTrue(store.find(KEY).isEmpty(), "a 5xx must release the key");

            assertSame(CREATED, assertInstanceOf(Executed.class, service.execute(KEY, FP, counting(CREATED))).response());
            assertEquals(2, executions.get());
        }

        @Test
        void exceptionPropagatesAndReleasesTheKey() {
            Supplier<StoredResponse> boom = () -> {
                throw new IllegalStateException("database down");
            };

            assertThrows(IllegalStateException.class, () -> service.execute(KEY, FP, boom));
            assertTrue(store.find(KEY).isEmpty());
            assertInstanceOf(Executed.class, service.execute(KEY, FP, counting(CREATED)));
        }
    }

    @Nested
    class Concurrency {

        @Test
        void requestArrivingWhileFirstIsInFlightGetsInProgress() {
            var nested = new AtomicInteger();
            var outcome = service.execute(KEY, FP, () -> {
                // While the first request is still running, a retry arrives.
                var inner = service.execute(KEY, FP, counting(CREATED));
                var inProgress = assertInstanceOf(InProgress.class, inner);
                assertEquals(Duration.ofSeconds(5), inProgress.retryAfter());
                nested.incrementAndGet();
                return CREATED;
            });

            assertInstanceOf(Executed.class, outcome);
            assertEquals(1, nested.get());
            assertEquals(0, executions.get(), "the concurrent duplicate must not run");
        }

        @Test
        void inFlightRequestWithDifferentPayloadIsStillKeyReuse() {
            service.execute(KEY, FP, () -> {
                assertInstanceOf(KeyReused.class, service.execute(KEY, fingerprint("{\"amount\":1}"), counting(CREATED)));
                return CREATED;
            });
        }

        @Test
        void abandonedRequestCanBeTakenOverAfterTheLease() {
            service.execute(KEY, FP, () -> {
                clock.advance(POLICY.lockLease()); // the owner "hangs" past its lease
                var takeover = service.execute(KEY, FP, counting(CREATED));
                assertInstanceOf(Executed.class, takeover);
                return new StoredResponse(201, "{\"late\":true}", Map.of());
            });

            // The takeover's response won; the late original could not overwrite it.
            assertSame(CREATED, store.find(KEY).orElseThrow().response());
        }

        @Test
        void manySimultaneousRetriesExecuteExactlyOnce() throws Exception {
            int threads = 32;
            ExecutorService pool = Executors.newFixedThreadPool(threads);
            var start = new CountDownLatch(1);
            var release = new CountDownLatch(1);
            try {
                List<Future<IdempotencyOutcome>> futures = new ArrayList<>();
                for (int i = 0; i < threads; i++) {
                    futures.add(pool.submit(() -> {
                        start.await();
                        return service.execute(KEY, FP, () -> {
                            executions.incrementAndGet();
                            awaitQuietly(release); // hold the key while the others pile in
                            return CREATED;
                        });
                    }));
                }
                start.countDown();

                // Every thread except the winner returns immediately with InProgress.
                int inProgress = 0;
                for (var future : futures) {
                    if (future.isDone() || waitBriefly(future)) {
                        if (future.get() instanceof InProgress) {
                            inProgress++;
                        }
                    }
                }
                release.countDown();
                int executed = 0;
                for (var future : futures) {
                    if (future.get(5, TimeUnit.SECONDS) instanceof Executed) {
                        executed++;
                    }
                }

                assertEquals(1, executions.get());
                assertEquals(1, executed);
                assertEquals(threads - 1, inProgress);
            } finally {
                release.countDown();
                pool.shutdownNow();
            }
        }

        private static boolean waitBriefly(Future<?> future) {
            try {
                future.get(2, TimeUnit.SECONDS);
                return true;
            } catch (java.util.concurrent.TimeoutException e) {
                return false; // the winner is parked on the latch
            } catch (Exception e) {
                throw new AssertionError(e);
            }
        }

        private static void awaitQuietly(CountDownLatch latch) {
            try {
                if (!latch.await(10, TimeUnit.SECONDS)) {
                    throw new AssertionError("test latch never released");
                }
            } catch (InterruptedException e) {
                Thread.currentThread().interrupt();
                throw new AssertionError(e);
            }
        }
    }
}
