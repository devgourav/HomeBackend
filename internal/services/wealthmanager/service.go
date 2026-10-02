package wealthmanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"home-backend/internal/pocketbase"
	"home-backend/pkg/response"
)

// Service provides wealth management HTTP endpoints backed by PortfolioStore and QuoteProvider.
type Service struct {
	store  PortfolioStore
	quotes QuoteProvider
}

// New creates a new wealth manager service with explicit store and quote dependencies.
func New(store PortfolioStore, quotes QuoteProvider) *Service {
	if quotes == nil {
		quotes = NewHTTPQuoteProvider(nil)
	}
	return &Service{
		store:  store,
		quotes: quotes,
	}
}

// NewWithPocketBase creates a wealth manager service with the default PocketBase store adapter.
func NewWithPocketBase(pbClient pocketbase.Client) *Service {
	return New(NewPocketBaseStore(pbClient), NewHTTPQuoteProvider(nil))
}

func (s *Service) Name() string {
	return "wealth-manager"
}

func (s *Service) Version() string {
	return "v1"
}

// RegisterRoutes mounts all wealth manager REST endpoints onto the HTTP mux.
func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	// Portfolio aggregate bundle
	mux.HandleFunc("GET /api/v1/wealth-manager/portfolio", s.handleGetPortfolio)

	// Bank Accounts
	mux.HandleFunc("POST /api/v1/wealth-manager/bank-accounts", s.handleSaveBankAccount)
	mux.HandleFunc("DELETE /api/v1/wealth-manager/bank-accounts/{id}", s.handleDeleteBankAccount)

	// Salaries
	mux.HandleFunc("POST /api/v1/wealth-manager/salaries", s.handleSaveSalary)
	mux.HandleFunc("DELETE /api/v1/wealth-manager/salaries/{id}", s.handleDeleteSalary)

	// Credit Cards
	mux.HandleFunc("POST /api/v1/wealth-manager/credit-cards", s.handleSaveCreditCard)
	mux.HandleFunc("DELETE /api/v1/wealth-manager/credit-cards/{id}", s.handleDeleteCreditCard)

	// Investments & Ledger Transactions
	mux.HandleFunc("POST /api/v1/wealth-manager/investments", s.handleSaveInvestment)
	mux.HandleFunc("DELETE /api/v1/wealth-manager/investments/{id}", s.handleDeleteInvestment)
	mux.HandleFunc("POST /api/v1/wealth-manager/investments/{id}/transactions", s.handleSaveInvestmentTransaction)
	mux.HandleFunc("DELETE /api/v1/wealth-manager/investments/{id}/transactions/{txId}", s.handleDeleteInvestmentTransaction)

	// Loans & Repayments
	mux.HandleFunc("POST /api/v1/wealth-manager/loans", s.handleSaveLoan)
	mux.HandleFunc("DELETE /api/v1/wealth-manager/loans/{id}", s.handleDeleteLoan)
	mux.HandleFunc("POST /api/v1/wealth-manager/loans/{id}/transactions", s.handleSaveLoanTransaction)
	mux.HandleFunc("DELETE /api/v1/wealth-manager/loans/{id}/transactions/{txId}", s.handleDeleteLoanTransaction)

	// Market Quotes
	mux.HandleFunc("GET /api/v1/wealth-manager/quotes", s.handleGetQuote)

	// Data Migration
	mux.HandleFunc("POST /api/v1/wealth-manager/migrate", s.handleMigrate)
}

func (s *Service) handleDomainError(w http.ResponseWriter, err error, action string) {
	if errors.Is(err, ErrStorageUnavailable) {
		response.Error(w, http.StatusServiceUnavailable, "database is unreachable: "+err.Error())
		return
	}
	if errors.Is(err, ErrNotFound) {
		response.Error(w, http.StatusNotFound, "record not found: "+err.Error())
		return
	}
	if errors.Is(err, ErrInvalidInput) {
		response.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	response.Error(w, http.StatusInternalServerError, fmt.Sprintf("failed to %s: %s", action, err.Error()))
}

// ── Portfolio Bundle ────────────────────────────────────────────────────────

func (s *Service) handleGetPortfolio(w http.ResponseWriter, r *http.Request) {
	bundle, err := s.store.GetPortfolio(r.Context())
	if err != nil {
		s.handleDomainError(w, err, "retrieve portfolio bundle")
		return
	}
	response.Success(w, http.StatusOK, bundle)
}

// ── Bank Accounts ───────────────────────────────────────────────────────────

func (s *Service) handleSaveBankAccount(w http.ResponseWriter, r *http.Request) {
	var item BankAccount
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(item.Name) == "" {
		response.Error(w, http.StatusBadRequest, "account name is required")
		return
	}

	saved, err := s.store.SaveBankAccount(r.Context(), item)
	if err != nil {
		s.handleDomainError(w, err, "save bank account")
		return
	}
	response.Success(w, http.StatusOK, saved)
}

func (s *Service) handleDeleteBankAccount(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		response.Error(w, http.StatusBadRequest, "id parameter required")
		return
	}

	if err := s.store.DeleteBankAccount(r.Context(), id); err != nil {
		s.handleDomainError(w, err, "delete bank account")
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"deleted": id})
}

// ── Salaries ────────────────────────────────────────────────────────────────

func (s *Service) handleSaveSalary(w http.ResponseWriter, r *http.Request) {
	var item Salary
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	saved, err := s.store.SaveSalary(r.Context(), item)
	if err != nil {
		s.handleDomainError(w, err, "save salary")
		return
	}
	response.Success(w, http.StatusOK, saved)
}

func (s *Service) handleDeleteSalary(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		response.Error(w, http.StatusBadRequest, "id parameter required")
		return
	}

	if err := s.store.DeleteSalary(r.Context(), id); err != nil {
		s.handleDomainError(w, err, "delete salary")
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"deleted": id})
}

// ── Credit Cards ────────────────────────────────────────────────────────────

func (s *Service) handleSaveCreditCard(w http.ResponseWriter, r *http.Request) {
	var item CreditCard
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(item.Name) == "" {
		response.Error(w, http.StatusBadRequest, "card name is required")
		return
	}

	saved, err := s.store.SaveCreditCard(r.Context(), item)
	if err != nil {
		s.handleDomainError(w, err, "save credit card")
		return
	}
	response.Success(w, http.StatusOK, saved)
}

func (s *Service) handleDeleteCreditCard(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		response.Error(w, http.StatusBadRequest, "id parameter required")
		return
	}

	if err := s.store.DeleteCreditCard(r.Context(), id); err != nil {
		s.handleDomainError(w, err, "delete credit card")
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"deleted": id})
}

// ── Investments ─────────────────────────────────────────────────────────────

func (s *Service) handleSaveInvestment(w http.ResponseWriter, r *http.Request) {
	var item Investment
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(item.Name) == "" {
		response.Error(w, http.StatusBadRequest, "investment name is required")
		return
	}

	saved, err := s.store.SaveInvestment(r.Context(), item)
	if err != nil {
		s.handleDomainError(w, err, "save investment")
		return
	}
	response.Success(w, http.StatusOK, saved)
}

func (s *Service) handleDeleteInvestment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		response.Error(w, http.StatusBadRequest, "id parameter required")
		return
	}

	if err := s.store.DeleteInvestment(r.Context(), id); err != nil {
		s.handleDomainError(w, err, "delete investment")
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"deleted": id})
}

// ── Investment Transactions ─────────────────────────────────────────────────

func (s *Service) handleSaveInvestmentTransaction(w http.ResponseWriter, r *http.Request) {
	assetID := r.PathValue("id")
	if assetID == "" {
		response.Error(w, http.StatusBadRequest, "investment id parameter required")
		return
	}

	var tx InvestmentTransaction
	if err := json.NewDecoder(r.Body).Decode(&tx); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(tx.Type) == "" {
		response.Error(w, http.StatusBadRequest, "transaction type is required (e.g. BUY, SELL)")
		return
	}

	saved, err := s.store.SaveInvestmentTransaction(r.Context(), assetID, tx)
	if err != nil {
		s.handleDomainError(w, err, "save investment transaction")
		return
	}
	response.Success(w, http.StatusOK, saved)
}

func (s *Service) handleDeleteInvestmentTransaction(w http.ResponseWriter, r *http.Request) {
	assetID := r.PathValue("id")
	txID := r.PathValue("txId")
	if assetID == "" || txID == "" {
		response.Error(w, http.StatusBadRequest, "investment id and transaction txId required")
		return
	}

	if err := s.store.DeleteInvestmentTransaction(r.Context(), assetID, txID); err != nil {
		s.handleDomainError(w, err, "delete investment transaction")
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"deleted": txID})
}

// ── Loans ───────────────────────────────────────────────────────────────────

func (s *Service) handleSaveLoan(w http.ResponseWriter, r *http.Request) {
	var item Loan
	if err := json.NewDecoder(r.Body).Decode(&item); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(item.BankName) == "" {
		response.Error(w, http.StatusBadRequest, "bank name is required")
		return
	}

	saved, err := s.store.SaveLoan(r.Context(), item)
	if err != nil {
		s.handleDomainError(w, err, "save loan")
		return
	}
	response.Success(w, http.StatusOK, saved)
}

func (s *Service) handleDeleteLoan(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		response.Error(w, http.StatusBadRequest, "id parameter required")
		return
	}

	if err := s.store.DeleteLoan(r.Context(), id); err != nil {
		s.handleDomainError(w, err, "delete loan")
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"deleted": id})
}

// ── Loan Transactions ───────────────────────────────────────────────────────

func (s *Service) handleSaveLoanTransaction(w http.ResponseWriter, r *http.Request) {
	loanID := r.PathValue("id")
	if loanID == "" {
		response.Error(w, http.StatusBadRequest, "loan id parameter required")
		return
	}

	var tx LoanTransaction
	if err := json.NewDecoder(r.Body).Decode(&tx); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if strings.TrimSpace(tx.Type) == "" {
		response.Error(w, http.StatusBadRequest, "transaction type is required (e.g. EMI, PREPAYMENT)")
		return
	}

	saved, err := s.store.SaveLoanTransaction(r.Context(), loanID, tx)
	if err != nil {
		s.handleDomainError(w, err, "save loan transaction")
		return
	}
	response.Success(w, http.StatusOK, saved)
}

func (s *Service) handleDeleteLoanTransaction(w http.ResponseWriter, r *http.Request) {
	loanID := r.PathValue("id")
	txID := r.PathValue("txId")
	if loanID == "" || txID == "" {
		response.Error(w, http.StatusBadRequest, "loan id and transaction txId required")
		return
	}

	if err := s.store.DeleteLoanTransaction(r.Context(), loanID, txID); err != nil {
		s.handleDomainError(w, err, "delete loan transaction")
		return
	}
	response.Success(w, http.StatusOK, map[string]string{"deleted": txID})
}

// ── Market Quotes ───────────────────────────────────────────────────────────

func (s *Service) handleGetQuote(w http.ResponseWriter, r *http.Request) {
	ticker := strings.TrimSpace(r.URL.Query().Get("ticker"))
	if ticker == "" {
		response.Error(w, http.StatusBadRequest, "ticker query parameter is required")
		return
	}

	quote, err := s.quotes.GetQuote(r.Context(), ticker)
	if err != nil {
		response.Error(w, http.StatusNotFound, "quote not found: "+err.Error())
		return
	}

	response.Success(w, http.StatusOK, quote)
}

// ── One-Click Migration ─────────────────────────────────────────────────────

func (s *Service) handleMigrate(w http.ResponseWriter, r *http.Request) {
	var req MigrateRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		response.Error(w, http.StatusBadRequest, "invalid request body")
		return
	}

	counts, err := s.store.Migrate(r.Context(), req)
	if err != nil {
		s.handleDomainError(w, err, "migrate portfolio data")
		return
	}

	response.Success(w, http.StatusOK, map[string]any{
		"message":        "Migration completed successfully",
		"migratedCounts": counts,
	})
}
