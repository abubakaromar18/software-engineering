package dev.omar.bank.adapter.in.rest;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.LedgerEntry;
import dev.omar.bank.domain.Money;
import java.math.BigDecimal;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Maps domain objects to the JSON shape of the public API, and request fields back to domain
 * values. Keeping this translation in the adapter means the domain never grows JSON annotations
 * and the wire format can evolve independently. Amounts are emitted as strings to stay exact.
 */
final class Representations {

    private Representations() {}

    static Map<String, Object> account(Account a) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("id", a.id().value());
        m.put("owner", a.owner());
        m.put("balance", a.balance().toString());
        m.put("overdraftLimit", a.overdraftLimit().toString());
        m.put("available", a.available().toString());
        return m;
    }

    static Map<String, Object> entry(LedgerEntry e) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("id", e.id());
        m.put("type", e.type().name());
        m.put("amount", e.amount().toString());
        m.put("balanceAfter", e.balanceAfter().toString());
        m.put("occurredAt", e.occurredAt().toString());
        m.put("reference", e.reference());
        return m;
    }

    static Map<String, Object> statement(Account a, List<LedgerEntry> entries) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("account", account(a));
        m.put("entries", entries.stream().map(Representations::entry).toList());
        return m;
    }

    static Map<String, Object> error(String code, String message) {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("error", code);
        m.put("message", message);
        return m;
    }

    static String requiredString(Map<String, Object> body, String field) {
        if (body.get(field) instanceof String s && !s.isBlank()) {
            return s;
        }
        throw new Json.JsonException("field '" + field + "' must be a non-empty string");
    }

    static Money requiredMoney(Map<String, Object> body, String field) {
        if (!body.containsKey(field)) {
            throw new Json.JsonException("field '" + field + "' is required");
        }
        return money(body, field, null);
    }

    /** Accepts {@code "12.50"} or {@code 12.50}; strings are preferred because they cannot lose precision. */
    static Money money(Map<String, Object> body, String field, Money defaultValue) {
        return switch (body.get(field)) {
            case null -> {
                if (defaultValue == null) {
                    throw new Json.JsonException("field '" + field + "' is required");
                }
                yield defaultValue;
            }
            case String s -> Money.parse(s);
            case BigDecimal n -> new Money(n);
            default -> throw new Json.JsonException("field '" + field + "' must be a decimal string or number");
        };
    }
}
