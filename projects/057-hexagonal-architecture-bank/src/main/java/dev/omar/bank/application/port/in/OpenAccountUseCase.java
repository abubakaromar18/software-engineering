package dev.omar.bank.application.port.in;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.Money;
import java.util.Objects;

/** Driving port: open a new account, optionally funding it straight away. */
public interface OpenAccountUseCase {

    Account open(OpenAccountCommand command);

    record OpenAccountCommand(String owner, Money initialDeposit, Money overdraftLimit) {
        public OpenAccountCommand {
            Objects.requireNonNull(owner, "owner");
            Objects.requireNonNull(initialDeposit, "initialDeposit");
            Objects.requireNonNull(overdraftLimit, "overdraftLimit");
        }

        public static OpenAccountCommand of(String owner) {
            return new OpenAccountCommand(owner, Money.ZERO, Money.ZERO);
        }
    }
}
