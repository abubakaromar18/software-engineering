package dev.omar.payments.payment;

import java.util.regex.Pattern;

/**
 * A validated request to move money.
 *
 * @param amountMinor amount in the currency's minor unit (cents for USD); never a floating point
 * @param currency ISO-4217 alphabetic code, upper case
 * @param sourceToken tokenised card or account reference; raw card numbers never reach this service
 * @param description free text shown on the receipt
 */
public record ChargeCommand(long amountMinor, String currency, String sourceToken, String description) {

    private static final Pattern CURRENCY = Pattern.compile("[A-Z]{3}");

    public ChargeCommand {
        if (amountMinor <= 0) {
            throw new IllegalArgumentException("amountMinor must be positive");
        }
        if (currency == null || !CURRENCY.matcher(currency).matches()) {
            throw new IllegalArgumentException("currency must be a three-letter upper-case ISO-4217 code");
        }
        if (sourceToken == null || sourceToken.isBlank()) {
            throw new IllegalArgumentException("sourceToken must not be blank");
        }
        description = description == null ? "" : description;
    }
}
