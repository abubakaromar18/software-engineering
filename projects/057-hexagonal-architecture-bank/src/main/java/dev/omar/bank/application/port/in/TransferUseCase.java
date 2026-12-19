package dev.omar.bank.application.port.in;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.Money;
import java.util.Objects;

/** Driving port: move money between two accounts atomically. */
public interface TransferUseCase {

    TransferReceipt transfer(TransferCommand command);

    record TransferCommand(AccountId from, AccountId to, Money amount) {
        public TransferCommand {
            Objects.requireNonNull(from, "from");
            Objects.requireNonNull(to, "to");
            Objects.requireNonNull(amount, "amount");
        }
    }

    /** Both accounts as they stand after the transfer, plus the reference shared by both ledger legs. */
    record TransferReceipt(String reference, Account from, Account to) {}
}
