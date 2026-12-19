package dev.omar.bank.application.port.in;

/**
 * Convenience aggregate of every driving port, for adapters (REST, CLI) that expose the
 * whole API. Each use case stays its own interface, so a narrower adapter can depend on
 * just the one it needs.
 */
public interface BankingOperations
        extends OpenAccountUseCase, DepositUseCase, WithdrawUseCase, TransferUseCase, AccountQueryUseCase {}
