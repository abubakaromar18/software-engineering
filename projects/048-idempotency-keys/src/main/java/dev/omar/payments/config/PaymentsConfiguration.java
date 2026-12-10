package dev.omar.payments.config;

import dev.omar.payments.idempotency.IdempotencyService;
import dev.omar.payments.idempotency.IdempotencyStore;
import dev.omar.payments.idempotency.InMemoryIdempotencyStore;
import dev.omar.payments.payment.InMemoryPaymentRepository;
import dev.omar.payments.payment.PaymentGateway;
import dev.omar.payments.payment.PaymentRepository;
import dev.omar.payments.payment.PaymentService;
import dev.omar.payments.payment.SimulatedPaymentGateway;
import java.time.Clock;
import org.springframework.boot.context.properties.EnableConfigurationProperties;
import org.springframework.context.annotation.Bean;
import org.springframework.context.annotation.Configuration;
import org.springframework.scheduling.annotation.EnableScheduling;

/**
 * Composition root. The domain and idempotency classes are plain Java with constructor injection,
 * so all the wiring lives here rather than in annotations scattered over the core. Swapping the
 * in-memory adapters for Redis/Postgres ones means changing only these bean methods.
 */
@Configuration
@EnableScheduling
@EnableConfigurationProperties(IdempotencyProperties.class)
public class PaymentsConfiguration {

    @Bean
    Clock clock() {
        return Clock.systemUTC();
    }

    @Bean
    IdempotencyStore idempotencyStore() {
        return new InMemoryIdempotencyStore();
    }

    @Bean
    IdempotencyService idempotencyService(IdempotencyStore store, IdempotencyProperties properties, Clock clock) {
        return new IdempotencyService(store, properties.toPolicy(), clock);
    }

    @Bean
    SimulatedPaymentGateway paymentGateway() {
        return new SimulatedPaymentGateway();
    }

    @Bean
    PaymentRepository paymentRepository() {
        return new InMemoryPaymentRepository();
    }

    @Bean
    PaymentService paymentService(PaymentGateway gateway, PaymentRepository repository, Clock clock) {
        return new PaymentService(gateway, repository, clock);
    }
}
