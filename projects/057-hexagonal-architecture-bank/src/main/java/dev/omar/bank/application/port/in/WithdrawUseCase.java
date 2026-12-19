package dev.omar.bank.application.port.in;

import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.Money;

/** Driving port: take money out of an account, within its overdraft limit. */
public interface WithdrawUseCase {

    Account withdraw(AccountId accountId, Money amount);
}
