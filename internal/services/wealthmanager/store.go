package wealthmanager

import (
	"context"
	"errors"
)

var (
	// ErrNotFound is returned when an entity or record does not exist.
	ErrNotFound = errors.New("record not found")
	// ErrStorageUnavailable is returned when the underlying database is unreachable or times out.
	ErrStorageUnavailable = errors.New("storage unavailable")
	// ErrInvalidInput is returned when supplied data violates domain validation rules.
	ErrInvalidInput = errors.New("invalid input")
)

// PortfolioStore defines the persistence contract for all wealth portfolio aggregates and records.
type PortfolioStore interface {
	// GetPortfolio aggregates all accounts, liabilities, assets with transactions, and snapshots.
	GetPortfolio(ctx context.Context) (*PortfolioBundle, error)

	// Bank Accounts
	SaveBankAccount(ctx context.Context, item BankAccount) (*BankAccount, error)
	DeleteBankAccount(ctx context.Context, id string) error

	// Salaries
	SaveSalary(ctx context.Context, item Salary) (*Salary, error)
	DeleteSalary(ctx context.Context, id string) error

	// Credit Cards
	SaveCreditCard(ctx context.Context, item CreditCard) (*CreditCard, error)
	DeleteCreditCard(ctx context.Context, id string) error

	// Investments & Ledger Transactions
	SaveInvestment(ctx context.Context, item Investment) (*Investment, error)
	DeleteInvestment(ctx context.Context, id string) error
	SaveInvestmentTransaction(ctx context.Context, assetID string, tx InvestmentTransaction) (*InvestmentTransaction, error)
	DeleteInvestmentTransaction(ctx context.Context, assetID, txID string) error

	// Loans & Repayments
	SaveLoan(ctx context.Context, item Loan) (*Loan, error)
	DeleteLoan(ctx context.Context, id string) error
	SaveLoanTransaction(ctx context.Context, loanID string, tx LoanTransaction) (*LoanTransaction, error)
	DeleteLoanTransaction(ctx context.Context, loanID, txID string) error

	// Snapshots
	SaveSnapshot(ctx context.Context, item Snapshot) (*Snapshot, error)
	DeleteSnapshot(ctx context.Context, id string) error

	// Batch Migration
	Migrate(ctx context.Context, req MigrateRequest) (map[string]int, error)
}
