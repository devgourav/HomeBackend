package wealthmanager_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"home-backend/internal/services/wealthmanager"
)

func setupTestService() (*wealthmanager.Service, *wealthmanager.MemoryStore, *wealthmanager.FakeQuoteProvider, *http.ServeMux) {
	store := wealthmanager.NewMemoryStore()
	quotes := wealthmanager.NewFakeQuoteProvider()
	svc := wealthmanager.New(store, quotes)
	mux := http.NewServeMux()
	svc.RegisterRoutes(mux)
	return svc, store, quotes, mux
}

func TestWealthManagerService(t *testing.T) {
	_, _, quotes, mux := setupTestService()

	t.Run("POST /api/v1/wealth-manager/bank-accounts", func(t *testing.T) {
		body := `{"name": "HDFC Savings", "balance": 250000}`
		req := httptest.NewRequest(http.MethodPost, "/api/v1/wealth-manager/bank-accounts", bytes.NewBufferString(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var res struct {
			Success bool                      `json:"success"`
			Data    wealthmanager.BankAccount `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if res.Data.Name != "HDFC Savings" || res.Data.Balance != 250000 {
			t.Errorf("unexpected bank account data: %+v", res.Data)
		}
	})

	t.Run("POST /api/v1/wealth-manager/investments and transactions", func(t *testing.T) {
		// 1. Create Investment
		invBody := `{"name": "Nifty 50 Index Fund", "ticker": "120503", "type": "MUTUAL_FUND", "currency": "INR", "currentPrice": 150.5}`
		reqInv := httptest.NewRequest(http.MethodPost, "/api/v1/wealth-manager/investments", bytes.NewBufferString(invBody))
		recInv := httptest.NewRecorder()
		mux.ServeHTTP(recInv, reqInv)

		if recInv.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", recInv.Code, recInv.Body.String())
		}
		var invRes struct {
			Success bool                     `json:"success"`
			Data    wealthmanager.Investment `json:"data"`
		}
		_ = json.Unmarshal(recInv.Body.Bytes(), &invRes)
		assetID := invRes.Data.ID

		// 2. Add Buy Transaction
		txBody := `{"type": "BUY", "date": "2026-01-15", "units": 100, "price": 140, "amount": 14000, "note": "SIP"}`
		reqTx := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/wealth-manager/investments/%s/transactions", assetID), bytes.NewBufferString(txBody))
		recTx := httptest.NewRecorder()
		mux.ServeHTTP(recTx, reqTx)

		if recTx.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for transaction, got %d: %s", recTx.Code, recTx.Body.String())
		}
	})

	t.Run("POST /api/v1/wealth-manager/loans and repayments", func(t *testing.T) {
		// 1. Create Loan
		loanBody := `{"bankName": "SBI Home Loan", "totalAmount": 5000000, "interestRate": 8.5, "emiAmount": 43391, "emiTenure": 240, "startMonthYear": "03/24"}`
		reqLoan := httptest.NewRequest(http.MethodPost, "/api/v1/wealth-manager/loans", bytes.NewBufferString(loanBody))
		recLoan := httptest.NewRecorder()
		mux.ServeHTTP(recLoan, reqLoan)

		if recLoan.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", recLoan.Code, recLoan.Body.String())
		}
		var loanRes struct {
			Success bool               `json:"success"`
			Data    wealthmanager.Loan `json:"data"`
		}
		_ = json.Unmarshal(recLoan.Body.Bytes(), &loanRes)
		loanID := loanRes.Data.ID

		// 2. Add EMI Repayment Transaction
		txBody := `{"type": "EMI", "date": "2026-04-05", "totalAmount": 43391, "principalAmount": 7974, "interestAmount": 35417, "note": "April EMI"}`
		reqTx := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/api/v1/wealth-manager/loans/%s/transactions", loanID), bytes.NewBufferString(txBody))
		recTx := httptest.NewRecorder()
		mux.ServeHTTP(recTx, reqTx)

		if recTx.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for loan repayment, got %d: %s", recTx.Code, recTx.Body.String())
		}
	})

	t.Run("GET /api/v1/wealth-manager/portfolio Bundle", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/wealth-manager/portfolio", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var bundleRes struct {
			Success bool                          `json:"success"`
			Data    wealthmanager.PortfolioBundle `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &bundleRes); err != nil {
			t.Fatalf("failed to decode portfolio bundle: %v", err)
		}

		if len(bundleRes.Data.BankAccounts) != 1 {
			t.Errorf("expected 1 bank account, got %d", len(bundleRes.Data.BankAccounts))
		}
		if len(bundleRes.Data.Investments) != 1 {
			t.Errorf("expected 1 investment, got %d", len(bundleRes.Data.Investments))
		} else if len(bundleRes.Data.Investments[0].Transactions) != 1 {
			t.Errorf("expected 1 investment transaction attached, got %d", len(bundleRes.Data.Investments[0].Transactions))
		}
		if len(bundleRes.Data.Loans) != 1 {
			t.Errorf("expected 1 loan, got %d", len(bundleRes.Data.Loans))
		} else if len(bundleRes.Data.Loans[0].Transactions) != 1 {
			t.Errorf("expected 1 loan transaction attached, got %d", len(bundleRes.Data.Loans[0].Transactions))
		}
	})

	t.Run("GET /api/v1/wealth-manager/quotes", func(t *testing.T) {
		quotes.SetQuote("RELIANCE.NS", &wealthmanager.QuoteResponse{
			Ticker:   "RELIANCE.NS",
			Price:    2950.50,
			Currency: "INR",
			Name:     "Reliance Industries Limited",
			Updated:  "2026-10-02T10:00:00Z",
		})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/wealth-manager/quotes?ticker=RELIANCE.NS", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}

		var quoteRes struct {
			Success bool                        `json:"success"`
			Data    wealthmanager.QuoteResponse `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &quoteRes); err != nil {
			t.Fatalf("failed to decode quote response: %v", err)
		}
		if quoteRes.Data.Price != 2950.50 || quoteRes.Data.Ticker != "RELIANCE.NS" {
			t.Errorf("unexpected quote response: %+v", quoteRes.Data)
		}
	})

	t.Run("POST /api/v1/wealth-manager/migrate Batch Seeding", func(t *testing.T) {
		migratePayload := `{
			"bankAccounts": [{"name": "Axis Bank", "balance": 100000}],
			"salaries": [{"baseSalary": 200000, "bonuses": 50000}],
			"creditCards": [{"name": "Infinia", "creditLimit": 800000}],
			"investments": [{
				"name": "Tata Motors",
				"ticker": "TATAMOTORS.NS",
				"type": "STOCK",
				"currency": "INR",
				"currentPrice": 950,
				"transactions": [{"type": "BUY", "date": "2025-06-01", "units": 50, "price": 800, "amount": 40000}]
			}],
			"loans": [],
			"snapshots": []
		}`

		req := httptest.NewRequest(http.MethodPost, "/api/v1/wealth-manager/migrate", bytes.NewBufferString(migratePayload))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d: %s", rec.Code, rec.Body.String())
		}
	})
}
