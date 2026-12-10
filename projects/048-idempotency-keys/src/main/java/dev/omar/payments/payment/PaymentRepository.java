package dev.omar.payments.payment;

import java.util.Optional;

/** Persistence port for payments. */
public interface PaymentRepository {

    void save(Payment payment);

    Optional<Payment> findById(String id);
}
