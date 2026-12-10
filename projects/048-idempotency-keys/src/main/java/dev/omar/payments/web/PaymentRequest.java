package dev.omar.payments.web;

import dev.omar.payments.payment.ChargeCommand;
import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.NotNull;
import jakarta.validation.constraints.Pattern;
import jakarta.validation.constraints.Positive;
import jakarta.validation.constraints.Size;

/**
 * Wire format of {@code POST /payments}. Kept separate from {@link ChargeCommand} so the public
 * contract can evolve independently of the domain model.
 *
 * @param amount amount in minor units, e.g. {@code 1999} for $19.99
 */
public record PaymentRequest(
        @NotNull @Positive Long amount,
        @NotBlank @Pattern(regexp = "[A-Z]{3}", message = "must be a three-letter upper-case ISO-4217 code") String currency,
        @NotBlank String source,
        @Size(max = 255) String description) {

    ChargeCommand toCommand() {
        return new ChargeCommand(amount, currency, source, description);
    }
}
