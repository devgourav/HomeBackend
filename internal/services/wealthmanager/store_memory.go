package wealthmanager

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// MemoryStore provides a thread-safe in-memory adapter for PortfolioStore, ideal for testing and ephemeral runs.
type MemoryStore struct {
	mu               sync.RWMutex
	idSeq            uint64
	bankAccounts     map[string]BankAccount
	salaries         map[string]Salary
	creditCards      map[string]CreditCard
	investments      map[string]Investment
	invTransactions  map[string]map[string]InvestmentTransaction // assetID -> txID -> tx
	loans            map[string]Loan
	loanTransactions map[string]map[string]LoanTransaction // loanID -> txID -> tx
	snapshots        map[string]Snapshot
}

// NewMemoryStore constructs a fresh in-memory portfolio store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		bankAccounts:     make(map[string]BankAccount),
		salaries:         make(map[string]Salary),
		creditCards:      make(map[string]CreditCard),
		investments:      make(map[string]Investment),
		invTransactions:  make(map[string]map[string]InvestmentTransaction),
		loans:            make(map[string]Loan),
		loanTransactions: make(map[string]map[string]LoanTransaction),
		snapshots:        make(map[string]Snapshot),
	}
}

func (m *MemoryStore) nextID(prefix string) string {
	n := atomic.AddUint64(&m.idSeq, 1)
	return fmt.Sprintf("%s_%d", prefix, n)
}

func (m *MemoryStore) nowTimestamp() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func (m *MemoryStore) GetPortfolio(ctx context.Context) (*PortfolioBundle, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	banks := make([]BankAccount, 0, len(m.bankAccounts))
	for _, b := range m.bankAccounts {
		banks = append(banks, b)
	}

	salaries := make([]Salary, 0, len(m.salaries))
	for _, s := range m.salaries {
		salaries = append(salaries, s)
	}

	cards := make([]CreditCard, 0, len(m.creditCards))
	for _, c := range m.creditCards {
		cards = append(cards, c)
	}

	investments := make([]Investment, 0, len(m.investments))
	for _, inv := range m.investments {
		txMap := m.invTransactions[inv.ID]
		txList := make([]InvestmentTransaction, 0, len(txMap))
		for _, tx := range txMap {
			txList = append(txList, tx)
		}
		inv.Transactions = txList
		investments = append(investments, inv)
	}

	loans := make([]Loan, 0, len(m.loans))
	for _, l := range m.loans {
		txMap := m.loanTransactions[l.ID]
		txList := make([]LoanTransaction, 0, len(txMap))
		for _, tx := range txMap {
			txList = append(txList, tx)
		}
		l.Transactions = txList
		loans = append(loans, l)
	}

	snapshots := make([]Snapshot, 0, len(m.snapshots))
	for _, snap := range m.snapshots {
		snapshots = append(snapshots, snap)
	}

	return &PortfolioBundle{
		BankAccounts: banks,
		Salaries:     salaries,
		CreditCards:  cards,
		Investments:  investments,
		Loans:        loans,
		Snapshots:    snapshots,
		LastModified: m.nowTimestamp(),
	}, nil
}

func (m *MemoryStore) SaveBankAccount(ctx context.Context, item BankAccount) (*BankAccount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if item.ID == "" {
		item.ID = m.nextID("bank")
		item.CreatedAt = m.nowTimestamp()
	}
	item.UpdatedAt = m.nowTimestamp()
	m.bankAccounts[item.ID] = item
	return &item, nil
}

func (m *MemoryStore) DeleteBankAccount(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.bankAccounts[id]; !ok {
		return ErrNotFound
	}
	delete(m.bankAccounts, id)
	return nil
}

func (m *MemoryStore) SaveSalary(ctx context.Context, item Salary) (*Salary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if item.ID == "" {
		item.ID = m.nextID("sal")
		item.CreatedAt = m.nowTimestamp()
	}
	item.UpdatedAt = m.nowTimestamp()
	m.salaries[item.ID] = item
	return &item, nil
}

func (m *MemoryStore) DeleteSalary(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.salaries[id]; !ok {
		return ErrNotFound
	}
	delete(m.salaries, id)
	return nil
}

func (m *MemoryStore) SaveCreditCard(ctx context.Context, item CreditCard) (*CreditCard, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if item.ID == "" {
		item.ID = m.nextID("card")
		item.CreatedAt = m.nowTimestamp()
	}
	item.UpdatedAt = m.nowTimestamp()
	m.creditCards[item.ID] = item
	return &item, nil
}

func (m *MemoryStore) DeleteCreditCard(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.creditCards[id]; !ok {
		return ErrNotFound
	}
	delete(m.creditCards, id)
	return nil
}

func (m *MemoryStore) SaveInvestment(ctx context.Context, item Investment) (*Investment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if item.ID == "" {
		item.ID = m.nextID("inv")
		item.CreatedAt = m.nowTimestamp()
	}
	item.UpdatedAt = m.nowTimestamp()
	m.investments[item.ID] = item
	return &item, nil
}

func (m *MemoryStore) DeleteInvestment(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.investments[id]; !ok {
		return ErrNotFound
	}
	delete(m.investments, id)
	delete(m.invTransactions, id) // Cascade delete associated child transactions
	return nil
}

func (m *MemoryStore) SaveInvestmentTransaction(ctx context.Context, assetID string, tx InvestmentTransaction) (*InvestmentTransaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.investments[assetID]; !ok {
		return nil, ErrNotFound
	}

	if tx.ID == "" {
		tx.ID = m.nextID("itx")
		tx.CreatedAt = m.nowTimestamp()
	}
	tx.AssetID = assetID
	tx.UpdatedAt = m.nowTimestamp()

	if m.invTransactions[assetID] == nil {
		m.invTransactions[assetID] = make(map[string]InvestmentTransaction)
	}
	m.invTransactions[assetID][tx.ID] = tx
	return &tx, nil
}

func (m *MemoryStore) DeleteInvestmentTransaction(ctx context.Context, assetID, txID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	txMap, ok := m.invTransactions[assetID]
	if !ok {
		return ErrNotFound
	}
	if _, ok := txMap[txID]; !ok {
		return ErrNotFound
	}
	delete(txMap, txID)
	return nil
}

func (m *MemoryStore) SaveLoan(ctx context.Context, item Loan) (*Loan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if item.ID == "" {
		item.ID = m.nextID("loan")
		item.CreatedAt = m.nowTimestamp()
	}
	item.UpdatedAt = m.nowTimestamp()
	m.loans[item.ID] = item
	return &item, nil
}

func (m *MemoryStore) DeleteLoan(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.loans[id]; !ok {
		return ErrNotFound
	}
	delete(m.loans, id)
	delete(m.loanTransactions, id) // Cascade delete associated child repayments
	return nil
}

func (m *MemoryStore) SaveLoanTransaction(ctx context.Context, loanID string, tx LoanTransaction) (*LoanTransaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.loans[loanID]; !ok {
		return nil, ErrNotFound
	}

	if tx.ID == "" {
		tx.ID = m.nextID("ltx")
		tx.CreatedAt = m.nowTimestamp()
	}
	tx.LoanID = loanID
	tx.UpdatedAt = m.nowTimestamp()

	if m.loanTransactions[loanID] == nil {
		m.loanTransactions[loanID] = make(map[string]LoanTransaction)
	}
	m.loanTransactions[loanID][tx.ID] = tx
	return &tx, nil
}

func (m *MemoryStore) DeleteLoanTransaction(ctx context.Context, loanID, txID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	txMap, ok := m.loanTransactions[loanID]
	if !ok {
		return ErrNotFound
	}
	if _, ok := txMap[txID]; !ok {
		return ErrNotFound
	}
	delete(txMap, txID)
	return nil
}

func (m *MemoryStore) SaveSnapshot(ctx context.Context, item Snapshot) (*Snapshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if item.ID == "" {
		item.ID = m.nextID("snap")
	}
	m.snapshots[item.ID] = item
	return &item, nil
}

func (m *MemoryStore) DeleteSnapshot(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if _, ok := m.snapshots[id]; !ok {
		return ErrNotFound
	}
	delete(m.snapshots, id)
	return nil
}

func (m *MemoryStore) Migrate(ctx context.Context, req MigrateRequest) (map[string]int, error) {
	counts := map[string]int{
		"bankAccounts":           0,
		"salaries":               0,
		"creditCards":            0,
		"investments":            0,
		"investmentTransactions": 0,
		"loans":                  0,
		"loanTransactions":       0,
		"snapshots":              0,
	}

	for _, b := range req.BankAccounts {
		if _, err := m.SaveBankAccount(ctx, b); err == nil {
			counts["bankAccounts"]++
		}
	}
	for _, s := range req.Salaries {
		if _, err := m.SaveSalary(ctx, s); err == nil {
			counts["salaries"]++
		}
	}
	for _, c := range req.CreditCards {
		if _, err := m.SaveCreditCard(ctx, c); err == nil {
			counts["creditCards"]++
		}
	}
	for _, inv := range req.Investments {
		saved, err := m.SaveInvestment(ctx, inv)
		if err == nil {
			counts["investments"]++
			for _, tx := range inv.Transactions {
				if _, err := m.SaveInvestmentTransaction(ctx, saved.ID, tx); err == nil {
					counts["investmentTransactions"]++
				}
			}
		}
	}
	for _, l := range req.Loans {
		saved, err := m.SaveLoan(ctx, l)
		if err == nil {
			counts["loans"]++
			for _, tx := range l.Transactions {
				if _, err := m.SaveLoanTransaction(ctx, saved.ID, tx); err == nil {
					counts["loanTransactions"]++
				}
			}
		}
	}
	for _, s := range req.Snapshots {
		if _, err := m.SaveSnapshot(ctx, s); err == nil {
			counts["snapshots"]++
		}
	}

	return counts, nil
}
