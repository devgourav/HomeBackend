package wealthmanager

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"time"

	"home-backend/internal/pocketbase"
)

// PocketBaseStore implements PortfolioStore backed by an upstream PocketBase database instance.
type PocketBaseStore struct {
	pbClient pocketbase.Client
}

// NewPocketBaseStore constructs a PocketBaseStore adapter.
func NewPocketBaseStore(pbClient pocketbase.Client) *PocketBaseStore {
	return &PocketBaseStore{
		pbClient: pbClient,
	}
}

// ── Generic Record Mapping Helpers ──────────────────────────────────────────

func recordToStruct[T any](rec pocketbase.Record, target *T) error {
	data := make(map[string]any)
	for k, v := range rec.Raw {
		data[k] = v
	}
	data["id"] = rec.ID
	if rec.Created != "" {
		data["createdAt"] = rec.Created
	}
	if rec.Updated != "" {
		data["updatedAt"] = rec.Updated
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, target)
}

func listRecordsToSlice[T any](records []pocketbase.Record) ([]T, error) {
	out := make([]T, 0, len(records))
	for _, rec := range records {
		var item T
		if err := recordToStruct(rec, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *PocketBaseStore) mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pocketbase.ErrNotFound) {
		return ErrNotFound
	}
	if errors.Is(err, pocketbase.ErrUnavailable) {
		return ErrStorageUnavailable
	}
	return err
}

// isPocketBaseID validates whether an ID adheres to PocketBase's 15-character alphanumeric format.
func isPocketBaseID(id string) bool {
	if len(id) != 15 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func (s *PocketBaseStore) saveEntity(ctx context.Context, collection, id string, payload map[string]any) (*pocketbase.Record, error) {
	if id != "" && isPocketBaseID(id) {
		rec, err := s.pbClient.UpdateRecord(ctx, collection, id, payload)
		if err == nil {
			return rec, nil
		}
		if !errors.Is(err, pocketbase.ErrNotFound) {
			return nil, s.mapError(err)
		}
		// If record with id wasn't found in PocketBase, fall through to CreateRecord
	}
	rec, err := s.pbClient.CreateRecord(ctx, collection, payload)
	return rec, s.mapError(err)
}

// ── Portfolio Aggregate (Concurrent Retrieval) ──────────────────────────────

func (s *PocketBaseStore) GetPortfolio(ctx context.Context) (*PortfolioBundle, error) {
	var (
		wg sync.WaitGroup

		bankRecs   []pocketbase.Record
		bankErr    error
		salRecs    []pocketbase.Record
		salErr     error
		ccRecs     []pocketbase.Record
		ccErr      error
		invRecs    []pocketbase.Record
		invErr     error
		invTxRecs  []pocketbase.Record
		invTxErr   error
		loanRecs   []pocketbase.Record
		loanErr    error
		loanTxRecs []pocketbase.Record
		loanTxErr  error
		snapRecs   []pocketbase.Record
		snapErr    error
	)

	wg.Add(8)

	// 1. Bank Accounts
	go func() {
		defer wg.Done()
		bankRecs, bankErr = s.pbClient.ListRecords(ctx, CollectionBankAccounts)
	}()

	// 2. Salaries
	go func() {
		defer wg.Done()
		salRecs, salErr = s.pbClient.ListRecords(ctx, CollectionSalaries)
	}()

	// 3. Credit Cards
	go func() {
		defer wg.Done()
		ccRecs, ccErr = s.pbClient.ListRecords(ctx, CollectionCreditCards)
	}()

	// 4. Investments
	go func() {
		defer wg.Done()
		invRecs, invErr = s.pbClient.ListRecords(ctx, CollectionInvestments)
	}()

	// 5. Investment Transactions
	go func() {
		defer wg.Done()
		invTxRecs, invTxErr = s.pbClient.ListRecords(ctx, CollectionInvestmentTransactions)
	}()

	// 6. Loans
	go func() {
		defer wg.Done()
		loanRecs, loanErr = s.pbClient.ListRecords(ctx, CollectionLoans)
	}()

	// 7. Loan Transactions
	go func() {
		defer wg.Done()
		loanTxRecs, loanTxErr = s.pbClient.ListRecords(ctx, CollectionLoanTransactions)
	}()

	// 8. Snapshots
	go func() {
		defer wg.Done()
		snapRecs, snapErr = s.pbClient.ListRecords(ctx, CollectionSnapshots)
	}()

	wg.Wait()

	// Check critical errors (excluding not found)
	for _, err := range []error{bankErr, salErr, ccErr, invErr, invTxErr, loanErr, loanTxErr, snapErr} {
		if err != nil && !errors.Is(err, pocketbase.ErrNotFound) {
			return nil, s.mapError(err)
		}
	}

	bankAccounts, _ := listRecordsToSlice[BankAccount](bankRecs)
	salaries, _ := listRecordsToSlice[Salary](salRecs)
	creditCards, _ := listRecordsToSlice[CreditCard](ccRecs)
	investments, _ := listRecordsToSlice[Investment](invRecs)
	invTransactions, _ := listRecordsToSlice[InvestmentTransaction](invTxRecs)
	loans, _ := listRecordsToSlice[Loan](loanRecs)
	loanTransactions, _ := listRecordsToSlice[LoanTransaction](loanTxRecs)
	snapshots, _ := listRecordsToSlice[Snapshot](snapRecs)

	// Stitch investment transactions to parent investments
	invMap := make(map[string][]InvestmentTransaction)
	for _, tx := range invTransactions {
		invMap[tx.AssetID] = append(invMap[tx.AssetID], tx)
	}
	for i := range investments {
		investments[i].Transactions = invMap[investments[i].ID]
		if investments[i].Transactions == nil {
			investments[i].Transactions = make([]InvestmentTransaction, 0)
		}
	}

	// Stitch loan transactions to parent loans
	loanMap := make(map[string][]LoanTransaction)
	for _, tx := range loanTransactions {
		loanMap[tx.LoanID] = append(loanMap[tx.LoanID], tx)
	}
	for i := range loans {
		loans[i].Transactions = loanMap[loans[i].ID]
		if loans[i].Transactions == nil {
			loans[i].Transactions = make([]LoanTransaction, 0)
		}
	}

	return &PortfolioBundle{
		BankAccounts: bankAccounts,
		Salaries:     salaries,
		CreditCards:  creditCards,
		Investments:  investments,
		Loans:        loans,
		Snapshots:    snapshots,
		LastModified: time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// ── Bank Accounts ───────────────────────────────────────────────────────────

func (s *PocketBaseStore) SaveBankAccount(ctx context.Context, item BankAccount) (*BankAccount, error) {
	payload := map[string]any{
		"name":    item.Name,
		"balance": item.Balance,
	}
	rec, err := s.saveEntity(ctx, CollectionBankAccounts, item.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved BankAccount
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteBankAccount(ctx context.Context, id string) error {
	err := s.pbClient.DeleteRecord(ctx, CollectionBankAccounts, id)
	return s.mapError(err)
}

// ── Salaries ────────────────────────────────────────────────────────────────

func (s *PocketBaseStore) SaveSalary(ctx context.Context, item Salary) (*Salary, error) {
	payload := map[string]any{
		"baseSalary": item.BaseSalary,
		"bonuses":    item.Bonuses,
	}
	rec, err := s.saveEntity(ctx, CollectionSalaries, item.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved Salary
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteSalary(ctx context.Context, id string) error {
	err := s.pbClient.DeleteRecord(ctx, CollectionSalaries, id)
	return s.mapError(err)
}

// ── Credit Cards ────────────────────────────────────────────────────────────

func (s *PocketBaseStore) SaveCreditCard(ctx context.Context, item CreditCard) (*CreditCard, error) {
	payload := map[string]any{
		"name":        item.Name,
		"creditLimit": item.CreditLimit,
	}
	if item.StatementGenDate != nil {
		payload["statementGenDate"] = *item.StatementGenDate
	}
	if item.PaymentPeriod != nil {
		payload["paymentPeriod"] = *item.PaymentPeriod
	}
	rec, err := s.saveEntity(ctx, CollectionCreditCards, item.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved CreditCard
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteCreditCard(ctx context.Context, id string) error {
	err := s.pbClient.DeleteRecord(ctx, CollectionCreditCards, id)
	return s.mapError(err)
}

// ── Investments & Transactions ──────────────────────────────────────────────

func (s *PocketBaseStore) SaveInvestment(ctx context.Context, item Investment) (*Investment, error) {
	if item.Type == "" {
		item.Type = "STOCK"
	}
	if item.Currency == "" {
		item.Currency = "INR"
	}
	payload := map[string]any{
		"name":         item.Name,
		"ticker":       item.Ticker,
		"type":         item.Type,
		"currency":     item.Currency,
		"currentPrice": item.CurrentPrice,
	}
	rec, err := s.saveEntity(ctx, CollectionInvestments, item.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved Investment
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteInvestment(ctx context.Context, id string) error {
	// 1. Delete parent investment record
	if err := s.pbClient.DeleteRecord(ctx, CollectionInvestments, id); err != nil {
		return s.mapError(err)
	}

	// 2. Cascade delete child transactions
	records, err := s.pbClient.ListRecords(ctx, CollectionInvestmentTransactions)
	if err == nil {
		for _, rec := range records {
			if rec.GetString("assetId") == id {
				_ = s.pbClient.DeleteRecord(ctx, CollectionInvestmentTransactions, rec.ID)
			}
		}
	}
	return nil
}

func (s *PocketBaseStore) SaveInvestmentTransaction(ctx context.Context, assetID string, tx InvestmentTransaction) (*InvestmentTransaction, error) {
	payload := map[string]any{
		"assetId":    assetID,
		"type":       tx.Type,
		"date":       tx.Date,
		"units":      tx.Units,
		"price":      tx.Price,
		"amount":     tx.Amount,
		"realizedPL": tx.RealizedPL,
		"note":       tx.Note,
	}
	rec, err := s.saveEntity(ctx, CollectionInvestmentTransactions, tx.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved InvestmentTransaction
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteInvestmentTransaction(ctx context.Context, assetID, txID string) error {
	err := s.pbClient.DeleteRecord(ctx, CollectionInvestmentTransactions, txID)
	return s.mapError(err)
}

// ── Loans & Transactions ────────────────────────────────────────────────────

func (s *PocketBaseStore) SaveLoan(ctx context.Context, item Loan) (*Loan, error) {
	payload := map[string]any{
		"bankName":         item.BankName,
		"totalAmount":      item.TotalAmount,
		"interestRate":     item.InterestRate,
		"emiAmount":        item.EmiAmount,
		"emiTenure":        item.EmiTenure,
		"startMonthYear":   item.StartMonthYear,
		"estimatedBalance": item.EstimatedBalance,
	}
	if item.ActualBalance != nil {
		payload["actualBalance"] = *item.ActualBalance
	}
	rec, err := s.saveEntity(ctx, CollectionLoans, item.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved Loan
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteLoan(ctx context.Context, id string) error {
	// 1. Delete parent loan record
	if err := s.pbClient.DeleteRecord(ctx, CollectionLoans, id); err != nil {
		return s.mapError(err)
	}

	// 2. Cascade delete child repayments
	records, err := s.pbClient.ListRecords(ctx, CollectionLoanTransactions)
	if err == nil {
		for _, rec := range records {
			if rec.GetString("loanId") == id {
				_ = s.pbClient.DeleteRecord(ctx, CollectionLoanTransactions, rec.ID)
			}
		}
	}
	return nil
}

func (s *PocketBaseStore) SaveLoanTransaction(ctx context.Context, loanID string, tx LoanTransaction) (*LoanTransaction, error) {
	payload := map[string]any{
		"loanId":          loanID,
		"type":            tx.Type,
		"date":            tx.Date,
		"totalAmount":     tx.TotalAmount,
		"principalAmount": tx.PrincipalAmount,
		"interestAmount":  tx.InterestAmount,
		"note":            tx.Note,
	}
	rec, err := s.saveEntity(ctx, CollectionLoanTransactions, tx.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved LoanTransaction
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteLoanTransaction(ctx context.Context, loanID, txID string) error {
	err := s.pbClient.DeleteRecord(ctx, CollectionLoanTransactions, txID)
	return s.mapError(err)
}

// ── Snapshots ───────────────────────────────────────────────────────────────

func (s *PocketBaseStore) SaveSnapshot(ctx context.Context, item Snapshot) (*Snapshot, error) {
	payload := map[string]any{
		"date":             item.Date,
		"totalAssets":      item.TotalAssets,
		"totalLiabilities": item.TotalLiabilities,
		"netWorth":         item.NetWorth,
		"investmentPL":     item.InvestmentPL,
		"note":             item.Note,
	}
	rec, err := s.saveEntity(ctx, CollectionSnapshots, item.ID, payload)
	if err != nil {
		return nil, err
	}
	var saved Snapshot
	_ = recordToStruct(*rec, &saved)
	return &saved, nil
}

func (s *PocketBaseStore) DeleteSnapshot(ctx context.Context, id string) error {
	err := s.pbClient.DeleteRecord(ctx, CollectionSnapshots, id)
	return s.mapError(err)
}

// ── Batch Migration ─────────────────────────────────────────────────────────

func (s *PocketBaseStore) Migrate(ctx context.Context, req MigrateRequest) (map[string]int, error) {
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

	for _, a := range req.BankAccounts {
		if _, err := s.SaveBankAccount(ctx, a); err != nil {
			if errors.Is(err, ErrStorageUnavailable) {
				return counts, err
			}
			slog.Error("failed to migrate bank account", slog.String("name", a.Name), slog.Any("error", err))
		} else {
			counts["bankAccounts"]++
		}
	}
	for _, sal := range req.Salaries {
		if _, err := s.SaveSalary(ctx, sal); err != nil {
			if errors.Is(err, ErrStorageUnavailable) {
				return counts, err
			}
			slog.Error("failed to migrate salary", slog.Float64("baseSalary", sal.BaseSalary), slog.Any("error", err))
		} else {
			counts["salaries"]++
		}
	}
	for _, cc := range req.CreditCards {
		if _, err := s.SaveCreditCard(ctx, cc); err != nil {
			if errors.Is(err, ErrStorageUnavailable) {
				return counts, err
			}
			slog.Error("failed to migrate credit card", slog.String("name", cc.Name), slog.Any("error", err))
		} else {
			counts["creditCards"]++
		}
	}
	for _, inv := range req.Investments {
		saved, err := s.SaveInvestment(ctx, inv)
		if err != nil {
			if errors.Is(err, ErrStorageUnavailable) {
				return counts, err
			}
			slog.Error("failed to migrate investment", slog.String("name", inv.Name), slog.Any("error", err))
			continue
		}
		counts["investments"]++
		for _, tx := range inv.Transactions {
			if _, err := s.SaveInvestmentTransaction(ctx, saved.ID, tx); err != nil {
				if errors.Is(err, ErrStorageUnavailable) {
					return counts, err
				}
				slog.Error("failed to migrate investment transaction", slog.String("assetId", saved.ID), slog.Any("error", err))
			} else {
				counts["investmentTransactions"]++
			}
		}
	}
	for _, l := range req.Loans {
		saved, err := s.SaveLoan(ctx, l)
		if err != nil {
			if errors.Is(err, ErrStorageUnavailable) {
				return counts, err
			}
			slog.Error("failed to migrate loan", slog.String("bankName", l.BankName), slog.Any("error", err))
			continue
		}
		counts["loans"]++
		for _, tx := range l.Transactions {
			if _, err := s.SaveLoanTransaction(ctx, saved.ID, tx); err != nil {
				if errors.Is(err, ErrStorageUnavailable) {
					return counts, err
				}
				slog.Error("failed to migrate loan transaction", slog.String("loanId", saved.ID), slog.Any("error", err))
			} else {
				counts["loanTransactions"]++
			}
		}
	}
	for _, snap := range req.Snapshots {
		if _, err := s.SaveSnapshot(ctx, snap); err != nil {
			if errors.Is(err, ErrStorageUnavailable) {
				return counts, err
			}
			slog.Error("failed to migrate snapshot", slog.String("date", snap.Date), slog.Any("error", err))
		} else {
			counts["snapshots"]++
		}
	}

	return counts, nil
}
