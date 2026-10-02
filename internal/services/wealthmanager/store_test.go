package wealthmanager_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"home-backend/internal/pocketbase"
	"home-backend/internal/services/wealthmanager"
)

func TestMemoryStoreCascadingDeletes(t *testing.T) {
	ctx := context.Background()
	store := wealthmanager.NewMemoryStore()

	// 1. Test Investment Cascading Delete
	inv, err := store.SaveInvestment(ctx, wealthmanager.Investment{
		Name:         "Nifty 50",
		Ticker:       "120503",
		Type:         "MUTUAL_FUND",
		Currency:     "INR",
		CurrentPrice: 200,
	})
	if err != nil {
		t.Fatalf("failed to save investment: %v", err)
	}

	tx1, err := store.SaveInvestmentTransaction(ctx, inv.ID, wealthmanager.InvestmentTransaction{
		Type:   "BUY",
		Date:   "2026-01-01",
		Units:  10,
		Price:  190,
		Amount: 1900,
	})
	if err != nil {
		t.Fatalf("failed to save transaction: %v", err)
	}

	portfolio, err := store.GetPortfolio(ctx)
	if err != nil {
		t.Fatalf("failed to get portfolio: %v", err)
	}
	if len(portfolio.Investments) != 1 || len(portfolio.Investments[0].Transactions) != 1 {
		t.Fatalf("expected 1 investment with 1 transaction, got %+v", portfolio.Investments)
	}

	// Delete investment -> must cascade delete child transaction
	if err := store.DeleteInvestment(ctx, inv.ID); err != nil {
		t.Fatalf("failed to delete investment: %v", err)
	}

	// Verify child transaction is deleted
	err = store.DeleteInvestmentTransaction(ctx, inv.ID, tx1.ID)
	if !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound for cascaded transaction, got: %v", err)
	}

	portfolioAfter, _ := store.GetPortfolio(ctx)
	if len(portfolioAfter.Investments) != 0 {
		t.Errorf("expected 0 investments after deletion, got: %d", len(portfolioAfter.Investments))
	}

	// 2. Test Loan Cascading Delete
	loan, err := store.SaveLoan(ctx, wealthmanager.Loan{
		BankName:       "HDFC Home Loan",
		TotalAmount:    1000000,
		InterestRate:   8.5,
		EmiAmount:      10000,
		EmiTenure:      120,
		StartMonthYear: "01/25",
	})
	if err != nil {
		t.Fatalf("failed to save loan: %v", err)
	}

	ltx, err := store.SaveLoanTransaction(ctx, loan.ID, wealthmanager.LoanTransaction{
		Type:            "EMI",
		Date:            "2026-02-05",
		TotalAmount:     10000,
		PrincipalAmount: 3000,
		InterestAmount:  7000,
	})
	if err != nil {
		t.Fatalf("failed to save loan transaction: %v", err)
	}

	if err := store.DeleteLoan(ctx, loan.ID); err != nil {
		t.Fatalf("failed to delete loan: %v", err)
	}

	// Verify loan transaction is deleted
	err = store.DeleteLoanTransaction(ctx, loan.ID, ltx.ID)
	if !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound for cascaded loan transaction, got: %v", err)
	}
}

func TestStoreNotFoundErrors(t *testing.T) {
	ctx := context.Background()
	store := wealthmanager.NewMemoryStore()

	if err := store.DeleteBankAccount(ctx, "nonexistent"); !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
	if err := store.DeleteSalary(ctx, "nonexistent"); !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
	if err := store.DeleteCreditCard(ctx, "nonexistent"); !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
	if err := store.DeleteInvestment(ctx, "nonexistent"); !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
	if err := store.DeleteLoan(ctx, "nonexistent"); !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
	if err := store.DeleteSnapshot(ctx, "nonexistent"); !errors.Is(err, wealthmanager.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got: %v", err)
	}
}

type mockPBStoreClient struct {
	pocketbase.Client
	mu          sync.Mutex
	created     map[string][]pocketbase.Record
	createCalls int
	updateCalls int
}

func (m *mockPBStoreClient) CreateRecord(ctx context.Context, collection string, data any) (*pocketbase.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.createCalls++
	id := fmt.Sprintf("rec%012d", m.createCalls)
	rec := pocketbase.Record{
		ID:             id,
		CollectionName: collection,
		Raw:            make(map[string]any),
	}
	b, _ := json.Marshal(data)
	_ = json.Unmarshal(b, &rec.Raw)
	if m.created == nil {
		m.created = make(map[string][]pocketbase.Record)
	}
	m.created[collection] = append(m.created[collection], rec)
	return &rec, nil
}

func (m *mockPBStoreClient) UpdateRecord(ctx context.Context, collection, id string, data any) (*pocketbase.Record, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.updateCalls++
	found := false
	for _, rec := range m.created[collection] {
		if rec.ID == id {
			found = true
			break
		}
	}
	if !found {
		return nil, pocketbase.ErrNotFound
	}
	rec := pocketbase.Record{
		ID:             id,
		CollectionName: collection,
		Raw:            make(map[string]any),
	}
	b, _ := json.Marshal(data)
	_ = json.Unmarshal(b, &rec.Raw)
	return &rec, nil
}

func TestPocketBaseStoreMigrateWithLegacyClientIDs(t *testing.T) {
	ctx := context.Background()
	mockPB := &mockPBStoreClient{}
	pbStore := wealthmanager.NewPocketBaseStore(mockPB)

	req := wealthmanager.MigrateRequest{
		BankAccounts: []wealthmanager.BankAccount{
			{ID: "1778429505362-2uzc2i9", Name: "ICICI Bank", Balance: 105423},
		},
		Salaries: []wealthmanager.Salary{
			{ID: "1789376607549-zizlumu", BaseSalary: 172905},
		},
		CreditCards: []wealthmanager.CreditCard{
			{ID: "1789376864333-39dxhw6", Name: "HDFC Millenia", CreditLimit: 120000},
		},
		Investments: []wealthmanager.Investment{
			{
				ID:           "1778434888217-0bzu6x0",
				Name:         "GOLDBEES",
				Type:         "STOCK",
				Currency:     "INR",
				CurrentPrice: 125.12,
				Transactions: []wealthmanager.InvestmentTransaction{
					{
						ID:      "tx-1790938468656",
						AssetID: "1778434888217-0bzu6x0",
						Type:    "BUY",
						Date:    "2026-10-02",
						Units:   208,
						Price:   120.36,
						Amount:  25036,
					},
				},
			},
		},
		Loans: []wealthmanager.Loan{
			{
				ID:          "1778435489745-bb093wx",
				BankName:    "SBI Car Loan",
				TotalAmount: 950000,
				Transactions: []wealthmanager.LoanTransaction{
					{
						ID:          "ltx-12345",
						LoanID:      "1778435489745-bb093wx",
						Type:        "EMI",
						Date:        "2026-03-01",
						TotalAmount: 19883,
					},
				},
			},
		},
		Snapshots: []wealthmanager.Snapshot{
			{ID: "1778438615050-ngferg", Date: "2026-05-10", NetWorth: 100000},
		},
	}

	counts, err := pbStore.Migrate(ctx, req)
	if err != nil {
		t.Fatalf("Migrate returned unexpected error: %v", err)
	}

	if counts["bankAccounts"] != 1 {
		t.Errorf("expected 1 bank account, got %d", counts["bankAccounts"])
	}
	if counts["salaries"] != 1 {
		t.Errorf("expected 1 salary, got %d", counts["salaries"])
	}
	if counts["creditCards"] != 1 {
		t.Errorf("expected 1 credit card, got %d", counts["creditCards"])
	}
	if counts["investments"] != 1 {
		t.Errorf("expected 1 investment, got %d", counts["investments"])
	}
	if counts["investmentTransactions"] != 1 {
		t.Errorf("expected 1 investment transaction, got %d", counts["investmentTransactions"])
	}
	if counts["loans"] != 1 {
		t.Errorf("expected 1 loan, got %d", counts["loans"])
	}
	if counts["loanTransactions"] != 1 {
		t.Errorf("expected 1 loan transaction, got %d", counts["loanTransactions"])
	}
	if counts["snapshots"] != 1 {
		t.Errorf("expected 1 snapshot, got %d", counts["snapshots"])
	}

	// Verify that parent investment ID was properly propagated to transaction assetId
	invTxs := mockPB.created[wealthmanager.CollectionInvestmentTransactions]
	if len(invTxs) != 1 {
		t.Fatalf("expected 1 investment transaction in mock PB, got %d", len(invTxs))
	}
	invs := mockPB.created[wealthmanager.CollectionInvestments]
	if len(invs) != 1 {
		t.Fatalf("expected 1 investment in mock PB, got %d", len(invs))
	}
	if invTxs[0].Raw["assetId"] != invs[0].ID {
		t.Errorf("expected assetId %s, got %v", invs[0].ID, invTxs[0].Raw["assetId"])
	}
}

