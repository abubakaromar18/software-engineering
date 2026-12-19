package dev.omar.bank.adapter.out.id;

import dev.omar.bank.application.port.out.IdGenerator;
import java.util.UUID;

/** Production id source: random UUIDs, no coordination required. */
public final class UuidIdGenerator implements IdGenerator {

    @Override
    public String next() {
        return UUID.randomUUID().toString();
    }
}
