package wealthmanager

// Collection constants for PocketBase.
const (
	CollectionBankAccounts           = "wm_bank_accounts"
	CollectionSalaries               = "wm_salaries"
	CollectionCreditCards            = "wm_credit_cards"
	CollectionInvestments            = "wm_investments"
	CollectionInvestmentTransactions = "wm_investment_transactions"
	CollectionLoans                  = "wm_loans"
	CollectionLoanTransactions       = "wm_loan_transactions"
	CollectionSnapshots              = "wm_snapshots"
)

// BankAccount represents a cash bank account entity with a direct balance.
type BankAccount struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Balance   float64 `json:"balance"`
	CreatedAt string  `json:"createdAt,omitempty"`
	UpdatedAt string  `json:"updatedAt,omitempty"`
}

// Salary represents an income / bonus cashflow projection.
type Salary struct {
	ID         string  `json:"id"`
	BaseSalary float64 `json:"baseSalary"`
	Bonuses    float64 `json:"bonuses"`
	CreatedAt  string  `json:"createdAt,omitempty"`
	UpdatedAt  string  `json:"updatedAt,omitempty"`
}

// CreditCard represents a credit card liability limit.
type CreditCard struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	CreditLimit      float64 `json:"creditLimit"`
	StatementGenDate *int    `json:"statementGenDate,omitempty"`
	PaymentPeriod    *int    `json:"paymentPeriod,omitempty"`
	CreatedAt        string  `json:"createdAt,omitempty"`
	UpdatedAt        string  `json:"updatedAt,omitempty"`
}

// Investment represents a financial asset (Mutual Fund, Indian Stock, or US Stock).
type Investment struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Ticker       string                  `json:"ticker,omitempty"`
	Type         string                  `json:"type"`     // "MUTUAL_FUND" | "STOCK" | "US_STOCK"
	Currency     string                  `json:"currency"` // "INR" | "USD"
	CurrentPrice float64                 `json:"currentPrice"`
	Transactions []InvestmentTransaction `json:"transactions,omitempty"`
	CreatedAt    string                  `json:"createdAt,omitempty"`
	UpdatedAt    string                  `json:"updatedAt,omitempty"`
}

// InvestmentTransaction represents a Buy or Sell order for an investment holding.
type InvestmentTransaction struct {
	ID         string  `json:"id"`
	AssetID    string  `json:"assetId"`
	Type       string  `json:"type"` // "BUY" | "SELL"
	Date       string  `json:"date"` // YYYY-MM-DD
	Units      float64 `json:"units"`
	Price      float64 `json:"price"`
	Amount     float64 `json:"amount"`
	RealizedPL float64 `json:"realizedPL,omitempty"`
	Note       string  `json:"note,omitempty"`
	CreatedAt  string  `json:"createdAt,omitempty"`
	UpdatedAt  string  `json:"updatedAt,omitempty"`
}

// Loan represents a debt / loan liability.
type Loan struct {
	ID               string            `json:"id"`
	BankName         string            `json:"bankName"`
	TotalAmount      float64           `json:"totalAmount"`
	InterestRate     float64           `json:"interestRate"`
	EmiAmount        float64           `json:"emiAmount"`
	EmiTenure        int               `json:"emiTenure"`
	StartMonthYear   string            `json:"startMonthYear"`
	EstimatedBalance float64           `json:"estimatedBalance,omitempty"`
	ActualBalance    *float64          `json:"actualBalance,omitempty"`
	Transactions     []LoanTransaction `json:"transactions,omitempty"`
	CreatedAt        string            `json:"createdAt,omitempty"`
	UpdatedAt        string            `json:"updatedAt,omitempty"`
}

// LoanTransaction represents an EMI or prepayment repayment against a loan.
type LoanTransaction struct {
	ID              string  `json:"id"`
	LoanID          string  `json:"loanId"`
	Type            string  `json:"type"` // "EMI" | "PREPAYMENT"
	Date            string  `json:"date"` // YYYY-MM-DD
	TotalAmount     float64 `json:"totalAmount"`
	PrincipalAmount float64 `json:"principalAmount"`
	InterestAmount  float64 `json:"interestAmount"`
	Note            string  `json:"note,omitempty"`
	CreatedAt       string  `json:"createdAt,omitempty"`
	UpdatedAt       string  `json:"updatedAt,omitempty"`
}

// Snapshot represents a point-in-time net worth checkpoint.
type Snapshot struct {
	ID               string  `json:"id"`
	Date             string  `json:"date"`
	TotalAssets      float64 `json:"totalAssets"`
	TotalLiabilities float64 `json:"totalLiabilities"`
	NetWorth         float64 `json:"netWorth"`
	InvestmentPL     float64 `json:"investmentPL"`
	Note             string  `json:"note,omitempty"`
}

// PortfolioBundle bundles the full portfolio for fast 1-roundtrip app startup.
type PortfolioBundle struct {
	BankAccounts []BankAccount `json:"bankAccounts"`
	Salaries     []Salary      `json:"salaries"`
	CreditCards  []CreditCard  `json:"creditCards"`
	Investments  []Investment  `json:"investments"`
	Loans        []Loan        `json:"loans"`
	Snapshots    []Snapshot    `json:"snapshots"`
	LastModified string        `json:"lastModified"`
}

// QuoteResponse is returned by external ticker lookup.
type QuoteResponse struct {
	Ticker   string  `json:"ticker"`
	Price    float64 `json:"price"`
	Currency string  `json:"currency"`
	Name     string  `json:"name,omitempty"`
	Updated  string  `json:"updated"`
}

// MigrateRequest is payload for batch-seeding migrated portfolio data from localStorage.
type MigrateRequest struct {
	BankAccounts []BankAccount `json:"bankAccounts"`
	Salaries     []Salary      `json:"salaries"`
	CreditCards  []CreditCard  `json:"creditCards"`
	Investments  []Investment  `json:"investments"`
	Loans        []Loan        `json:"loans"`
	Snapshots    []Snapshot    `json:"snapshots"`
}
