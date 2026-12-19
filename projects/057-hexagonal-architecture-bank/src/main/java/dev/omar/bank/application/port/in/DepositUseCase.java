package dev.omar.bank.application.port.in;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.Money;

/** Driving port: pay money into an account. Returns the account after the deposit. */
public interface DepositUseCase {

    Account deposit(AccountId accountId, Money amount);
}
