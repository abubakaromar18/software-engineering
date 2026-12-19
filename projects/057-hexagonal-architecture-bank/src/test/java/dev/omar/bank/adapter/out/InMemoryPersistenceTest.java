package dev.omar.bank.adapter.out;

import dev.omar.bank.config.Wiring;
import dev.omar.bank.config.Wiring.PersistencePorts;

/** Runs the persistence contract against the HashMap + global-lock adapter. */
class InMemoryPersistenceTest extends PersistenceContract {

    @Override
    protected PersistencePorts createPorts() {
        return Wiring.inMemory();
    }
}
