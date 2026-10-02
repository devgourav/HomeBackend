package wealthmanager

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// QuoteProvider provides real-time market price or Net Asset Value (NAV) lookups.
type QuoteProvider interface {
	GetQuote(ctx context.Context, ticker string) (*QuoteResponse, error)
}

// HTTPQuoteProvider implements QuoteProvider via external financial market APIs.
type HTTPQuoteProvider struct {
	client *http.Client
}

// NewHTTPQuoteProvider creates a QuoteProvider backed by outbound HTTP queries.
func NewHTTPQuoteProvider(client *http.Client) *HTTPQuoteProvider {
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	return &HTTPQuoteProvider{client: client}
}

// GetQuote dispatches mutual fund scheme codes to AMFI mfapi and equity tickers to Yahoo Finance.
func (p *HTTPQuoteProvider) GetQuote(ctx context.Context, ticker string) (*QuoteResponse, error) {
	ticker = strings.TrimSpace(ticker)
	if ticker == "" {
		return nil, errors.New("ticker is required")
	}

	// Indian mutual funds are designated by 5-7 digit numeric scheme codes (e.g. 120503)
	isNumeric := true
	for _, r := range ticker {
		if r < '0' || r > '9' {
			isNumeric = false
			break
		}
	}

	if isNumeric && len(ticker) >= 4 {
		return p.fetchMutualFundNav(ctx, ticker)
	}
	return p.fetchYahooQuote(ctx, ticker)
}

func (p *HTTPQuoteProvider) fetchMutualFundNav(ctx context.Context, schemeCode string) (*QuoteResponse, error) {
	url := fmt.Sprintf("https://api.mfapi.in/mf/%s", schemeCode)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mfapi returned status %d", resp.StatusCode)
	}

	var res struct {
		Meta struct {
			SchemeName string `json:"scheme_name"`
		} `json:"meta"`
		Data []struct {
			Date string `json:"date"`
			Nav  string `json:"nav"`
		} `json:"data"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}

	if len(res.Data) == 0 {
		return nil, errors.New("no NAV data returned")
	}

	navVal, err := strconv.ParseFloat(res.Data[0].Nav, 64)
	if err != nil {
		return nil, err
	}

	return &QuoteResponse{
		Ticker:   schemeCode,
		Price:    navVal,
		Currency: "INR",
		Name:     res.Meta.SchemeName,
		Updated:  res.Data[0].Date,
	}, nil
}

func (p *HTTPQuoteProvider) fetchYahooQuote(ctx context.Context, ticker string) (*QuoteResponse, error) {
	url := fmt.Sprintf("https://query1.finance.yahoo.com/v8/finance/chart/%s?interval=1d&range=1d", ticker)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (WealthTracker/1.0)")

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("yahoo finance returned status %d", resp.StatusCode)
	}

	var res struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Currency           string  `json:"currency"`
					Symbol             string  `json:"symbol"`
					RegularMarketPrice float64 `json:"regularMarketPrice"`
					ChartPreviousClose float64 `json:"chartPreviousClose"`
					ShortName          string  `json:"shortName"`
				} `json:"meta"`
			} `json:"result"`
			Error any `json:"error"`
		} `json:"chart"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}

	if len(res.Chart.Result) == 0 {
		return nil, errors.New("no quote result found")
	}

	meta := res.Chart.Result[0].Meta
	price := meta.RegularMarketPrice
	if price <= 0 {
		price = meta.ChartPreviousClose
	}

	return &QuoteResponse{
		Ticker:   meta.Symbol,
		Price:    price,
		Currency: meta.Currency,
		Name:     meta.ShortName,
		Updated:  time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// FakeQuoteProvider provides an in-memory test double for QuoteProvider.
type FakeQuoteProvider struct {
	mu     sync.RWMutex
	quotes map[string]*QuoteResponse
	errs   map[string]error
}

// NewFakeQuoteProvider initializes a mock quote provider.
func NewFakeQuoteProvider() *FakeQuoteProvider {
	return &FakeQuoteProvider{
		quotes: make(map[string]*QuoteResponse),
		errs:   make(map[string]error),
	}
}

// SetQuote registers a canned quote for a ticker.
func (f *FakeQuoteProvider) SetQuote(ticker string, quote *QuoteResponse) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.quotes[strings.ToUpper(ticker)] = quote
}

// SetError registers a simulated error for a ticker.
func (f *FakeQuoteProvider) SetError(ticker string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs[strings.ToUpper(ticker)] = err
}

// GetQuote returns the stubbed quote or error.
func (f *FakeQuoteProvider) GetQuote(ctx context.Context, ticker string) (*QuoteResponse, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	key := strings.ToUpper(strings.TrimSpace(ticker))
	if err, ok := f.errs[key]; ok {
		return nil, err
	}
	if q, ok := f.quotes[key]; ok {
		return q, nil
	}
	// Default synthetic response if not specifically stubbed
	return &QuoteResponse{
		Ticker:   ticker,
		Price:    100.0,
		Currency: "INR",
		Name:     "Mock " + ticker,
		Updated:  time.Now().UTC().Format(time.RFC3339),
	}, nil
}
