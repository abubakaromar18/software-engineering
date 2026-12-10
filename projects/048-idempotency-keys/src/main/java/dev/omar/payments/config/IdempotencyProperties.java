package dev.omar.payments.config;

import dev.omar.payments.idempotency.IdempotencyPolicy;
import java.time.Duration;
import org.springframework.boot.context.properties.ConfigurationProperties;
import org.springframework.boot.context.properties.bind.DefaultValue;

/**
 * Externalised idempotency settings ({@code idempotency.*} in application.yml or environment
 * variables such as {@code IDEMPOTENCY_RETENTION=12h}).
 */
@ConfigurationProperties(prefix = "idempotency")
public record IdempotencyProperties(
        @DefaultValue("24h") Duration retention,
        @DefaultValue("30s") Duration lockLease) {

    public IdempotencyPolicy toPolicy() {
        return new IdempotencyPolicy(retention, lockLease);
    }
}
