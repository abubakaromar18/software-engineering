package dev.omar.payments.payment;

import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * An in-process stand-in for a real processor, so the service runs and is testable with no
 * network and no credentials. It behaves like the real thing in the ways that matter here:
 * <ul>
 *   <li>it de-duplicates on the idempotency key it is given,</li>
 *   <li>certain test tokens are declined or make the processor unavailable,</li>
 *   <li>it can be told to fail the next N calls, to simulate a flaky network.</li>
 * </ul>
 *
 * <p>Test tokens: {@code tok_declined} is declined with {@code card_declined};
 * {@code tok_unavailable} always fails as unavailable; anything else is approved.
 */
public final class SimulatedPaymentGateway implements PaymentGateway {

    public static final String DECLINED_TOKEN = "tok_declined";
    public static final String UNAVAILABLE_TOKEN = "tok_unavailable";

    private final Map<String, ChargeResult> resultsByKey = new ConcurrentHashMap<>();
    private final AtomicInteger chargesMade = new AtomicInteger();
    private final AtomicInteger chargeSequence = new AtomicInteger();
    private final AtomicInteger failuresToInject = new AtomicInteger();

    @Override
    public ChargeResult charge(ChargeCommand command, String idempotencyKey) {
        if (failuresToInject.getAndUpdate(n -> Math.max(0, n - 1)) > 0) {
            throw new GatewayUnavailableException("Simulated processor timeout");
        }
        if (UNAVAILABLE_TOKEN.equals(command.sourceToken())) {
            throw new GatewayUnavailableException("Processor unavailable");
        }
        // computeIfAbsent is atomic per key, so concurrent duplicates still produce one charge.
        return resultsByKey.computeIfAbsent(idempotencyKey, key -> decide(command));
    }

    private ChargeResult decide(ChargeCommand command) {
        if (DECLINED_TOKEN.equals(command.sourceToken())) {
            return new ChargeResult.Declined("card_declined");
        }
        chargesMade.incrementAndGet();
        return new ChargeResult.Approved("ch_%06d".formatted(chargeSequence.incrementAndGet()));
    }

    /** Makes the next {@code count} calls fail with {@link GatewayUnavailableException}. */
    public void failNextCalls(int count) {
        if (count < 0) {
            throw new IllegalArgumentException("count must not be negative");
        }
        failuresToInject.set(count);
    }

    /** How many times money actually moved. The number every test in this project cares about. */
    public int chargesMade() {
        return chargesMade.get();
    }
}
