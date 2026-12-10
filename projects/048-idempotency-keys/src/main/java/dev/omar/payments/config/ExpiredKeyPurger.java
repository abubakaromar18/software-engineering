package dev.omar.payments.config;

import dev.omar.payments.idempotency.IdempotencyStore;
import java.time.Clock;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.scheduling.annotation.Scheduled;
import org.springframework.stereotype.Component;

/**
 * Periodically drops expired idempotency records so memory stays bounded. Correctness never
 * depends on this running: an expired record is treated as absent when a key is claimed.
 */
@Component
class ExpiredKeyPurger {

    private static final Logger LOG = LoggerFactory.getLogger(ExpiredKeyPurger.class);

    private final IdempotencyStore store;
    private final Clock clock;

    ExpiredKeyPurger(IdempotencyStore store, Clock clock) {
        this.store = store;
        this.clock = clock;
    }

    @Scheduled(fixedDelayString = "${idempotency.purge-interval-ms:300000}")
    void purge() {
        int removed = store.purgeExpired(clock.instant());
        if (removed > 0) {
            LOG.info("Purged {} expired idempotency records", removed);
        }
    }
}
