// Package usda is the library behind the usda command line:
// the HTTP client, request shaping, and typed data models for the USDA
// FoodData Central API (api.nal.usda.gov/fdc).
//
// Use the DEMO_KEY (default) or supply your own API key via Config.APIKey.
// DEMO_KEY is rate-limited to 30 requests per hour per IP; the default Rate
// of 3 seconds keeps a typical interactive session well clear of that limit.
package usda

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// DefaultUserAgent identifies the client to the USDA FDC API.
const DefaultUserAgent = "usda/dev (+https://github.com/tamnd/usda-cli)"

// Host is the API hostname; the URI driver in domain.go claims it.
const Host = "api.nal.usda.gov"

// DefaultBaseURL is the root every request is built from.
const DefaultBaseURL = "https://api.nal.usda.gov/fdc"

// DefaultAPIKey is the USDA demo key, rate-limited to 30 req/hour per IP.
const DefaultAPIKey = "DEMO_KEY"

// ErrNotFound is returned when the API returns 404 for a food ID.
var ErrNotFound = errors.New("not found")

// Food is the record type emitted by all commands.
type Food struct {
	ID          int        `json:"id"`
	Description string     `json:"description"`
	DataType    string     `json:"data_type,omitempty"`
	BrandOwner  string     `json:"brand_owner,omitempty"`
	Nutrients   []Nutrient `json:"nutrients,omitempty"`
}

// Nutrient is a single nutrient entry within a Food.
type Nutrient struct {
	Name  string  `json:"name"`
	Unit  string  `json:"unit"`
	Value float64 `json:"value"`
}

// Config holds constructor parameters.
type Config struct {
	BaseURL   string
	APIKey    string
	UserAgent string
	Rate      time.Duration
	Retries   int
	Timeout   time.Duration
}

// DefaultConfig returns sensible defaults.
func DefaultConfig() Config {
	return Config{
		BaseURL:   DefaultBaseURL,
		APIKey:    DefaultAPIKey,
		UserAgent: DefaultUserAgent,
		Rate:      3 * time.Second, // DEMO_KEY: 30 req/hr ≈ 1 per 2 min; 3 s is polite for interactive
		Retries:   3,
		Timeout:   30 * time.Second,
	}
}

// Client talks to api.nal.usda.gov over HTTP.
type Client struct {
	baseURL   string
	apiKey    string
	HTTP      *http.Client
	UserAgent string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int
	last    time.Time
}

// NewClient returns a Client with sensible defaults.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		baseURL:   cfg.BaseURL,
		apiKey:    cfg.APIKey,
		HTTP:      &http.Client{Timeout: cfg.Timeout},
		UserAgent: cfg.UserAgent,
		Rate:      cfg.Rate,
		Retries:   cfg.Retries,
	}
}

// Search searches the FoodData Central for foods matching query.
// dataType filters by data type (e.g. "Foundation", "SR Legacy", ""); empty means all.
// limit 0 uses the API default of 25.
func (c *Client) Search(ctx context.Context, query, dataType string, limit int) ([]*Food, error) {
	params := url.Values{"query": {query}, "api_key": {c.apiKey}}
	if dataType != "" {
		params.Set("dataType", dataType)
	}
	if limit > 0 {
		params.Set("pageSize", strconv.Itoa(limit))
	} else {
		params.Set("pageSize", "25")
	}
	rawURL := c.baseURL + "/v1/foods/search?" + params.Encode()

	var resp wireSearchResp
	if err := c.getJSON(ctx, rawURL, &resp); err != nil {
		return nil, fmt.Errorf("search %q: %w", query, err)
	}
	out := make([]*Food, 0, len(resp.Foods))
	for i := range resp.Foods {
		out = append(out, wireToFood(&resp.Foods[i]))
	}
	return out, nil
}

// Food returns the full detail for a single food by its FDC ID.
func (c *Client) Food(ctx context.Context, fdcID int) (*Food, error) {
	params := url.Values{"api_key": {c.apiKey}}
	rawURL := c.baseURL + "/v1/food/" + strconv.Itoa(fdcID) + "?" + params.Encode()

	var wire wireFood
	if err := c.getJSON(ctx, rawURL, &wire); err != nil {
		return nil, fmt.Errorf("food %d: %w", fdcID, err)
	}
	return wireToFood(&wire), nil
}

// List lists foods of a given data type.
// dataType filters by data type (e.g. "Foundation"); empty means all.
// limit 0 uses the API default of 25.
func (c *Client) List(ctx context.Context, dataType string, limit int) ([]*Food, error) {
	params := url.Values{"api_key": {c.apiKey}}
	if dataType != "" {
		params.Set("dataType", dataType)
	}
	if limit > 0 {
		params.Set("pageSize", strconv.Itoa(limit))
	} else {
		params.Set("pageSize", "25")
	}
	rawURL := c.baseURL + "/v1/foods/list?" + params.Encode()

	var wires []wireFood
	if err := c.getJSON(ctx, rawURL, &wires); err != nil {
		return nil, fmt.Errorf("list: %w", err)
	}
	out := make([]*Food, 0, len(wires))
	for i := range wires {
		out = append(out, wireToFood(&wires[i]))
	}
	return out, nil
}

// ─── wire types ──────────────────────────────────────────────────────────────

type wireSearchResp struct {
	TotalHits   int        `json:"totalHits"`
	CurrentPage int        `json:"currentPage"`
	TotalPages  int        `json:"totalPages"`
	Foods       []wireFood `json:"foods"`
}

type wireFood struct {
	FdcID         int    `json:"fdcId"`
	Description   string `json:"description"`
	DataType      string `json:"dataType"`
	BrandOwner    string `json:"brandOwner"`
	FoodNutrients []struct {
		NutrientName string  `json:"nutrientName"`
		UnitName     string  `json:"unitName"`
		Value        float64 `json:"value"`
	} `json:"foodNutrients"`
}

func wireToFood(w *wireFood) *Food {
	f := &Food{
		ID:          w.FdcID,
		Description: w.Description,
		DataType:    w.DataType,
		BrandOwner:  w.BrandOwner,
	}
	for _, n := range w.FoodNutrients {
		f.Nutrients = append(f.Nutrients, Nutrient{
			Name:  n.NutrientName,
			Unit:  n.UnitName,
			Value: n.Value,
		})
	}
	return f
}

// ─── HTTP ────────────────────────────────────────────────────────────────────

// Get fetches rawURL and returns the body bytes. It paces and retries.
func (c *Client) Get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) ([]byte, bool, error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusNotFound {
		return nil, false, ErrNotFound
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func (c *Client) getJSON(ctx context.Context, rawURL string, v any) error {
	body, err := c.Get(ctx, rawURL)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return fmt.Errorf("decode %s: %w", rawURL, err)
	}
	return nil
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
