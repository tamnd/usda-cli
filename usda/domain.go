package usda

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes the USDA FoodData Central API as a kit Domain.
//
// A multi-domain host (ant) enables it with a single blank import:
//
//	import _ "github.com/tamnd/usda-cli/usda"
//
// The same Domain also builds the standalone usda binary (see cli.NewApp).
func init() { kit.Register(Domain{}) }

// Domain is the usda driver.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "usda",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "usda",
			Short:  "Query the USDA FoodData Central.",
			Long: `usda queries api.nal.usda.gov/fdc for food nutrition data.

Uses DEMO_KEY by default (30 req/hour). Set USDA_API_KEY for higher limits.
Output is newline-delimited JSON so it pipes into jq and the rest of your toolchain.`,
			Site: "fdc.nal.usda.gov",
			Repo: "https://github.com/tamnd/usda-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	// search: search foods by keyword.
	kit.Handle(app, kit.OpMeta{Name: "search", Group: "read", List: true,
		Summary: "Search foods by keyword",
		Args:    []kit.Arg{{Name: "query", Help: "search term (e.g. apple)"}}}, searchFoods)

	// food: show a single food by FDC ID.
	kit.Handle(app, kit.OpMeta{Name: "food", Group: "read", Single: true,
		Summary: "Show a single food by FDC ID",
		Args:    []kit.Arg{{Name: "id", Help: "FDC ID (e.g. 454004)"}}}, getFood)

	// list: list foods by data type.
	kit.Handle(app, kit.OpMeta{Name: "list", Group: "read", List: true,
		Summary: "List foods by data type"}, listFoods)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	// Allow API key override via environment variable.
	if key, ok := cfg.Env("API_KEY"); ok && key != "" {
		c.apiKey = key
	}
	return c, nil
}

// ─── inputs ──────────────────────────────────────────────────────────────────

type searchInput struct {
	Query    string  `kit:"arg" help:"search term"`
	DataType string  `kit:"flag" help:"data type filter (Foundation, SR Legacy, Branded, Survey)"`
	Limit    int     `kit:"flag,inherit" help:"max results"`
	Client   *Client `kit:"inject"`
}

type foodInput struct {
	ID     string  `kit:"arg" help:"FDC ID"`
	Client *Client `kit:"inject"`
}

type listInput struct {
	DataType string  `kit:"flag" help:"data type filter (Foundation, SR Legacy, Branded, Survey)"`
	Limit    int     `kit:"flag,inherit" help:"max results"`
	Client   *Client `kit:"inject"`
}

// ─── handlers ────────────────────────────────────────────────────────────────

func searchFoods(ctx context.Context, in searchInput, emit func(*Food) error) error {
	foods, err := in.Client.Search(ctx, in.Query, in.DataType, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, f := range foods {
		if err := emit(f); err != nil {
			return err
		}
	}
	return nil
}

func getFood(ctx context.Context, in foodInput, emit func(*Food) error) error {
	id, err := strconv.Atoi(in.ID)
	if err != nil {
		return errs.Usage("invalid FDC ID %q: must be a number", in.ID)
	}
	food, err := in.Client.Food(ctx, id)
	if err != nil {
		return mapErr(err)
	}
	return emit(food)
}

func listFoods(ctx context.Context, in listInput, emit func(*Food) error) error {
	foods, err := in.Client.List(ctx, in.DataType, in.Limit)
	if err != nil {
		return mapErr(err)
	}
	for _, f := range foods {
		if err := emit(f); err != nil {
			return err
		}
	}
	return nil
}

// ─── Resolver: pure URI string functions ─────────────────────────────────────

// Classify turns an FDC ID or usda URL into a (type, id) pair.
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("empty food reference")
	}
	// Numeric = food ID.
	if _, err2 := strconv.Atoi(input); err2 == nil {
		return "food", input, nil
	}
	// URL form: https://fdc.nal.usda.gov/food-details/454004/...
	if strings.Contains(input, "fdc.nal.usda.gov") || strings.Contains(input, "food-details") {
		parts := strings.Split(input, "/")
		for i, p := range parts {
			if p == "food-details" && i+1 < len(parts) {
				return "food", parts[i+1], nil
			}
		}
	}
	return "food", input, nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	if uriType != "food" {
		return "", errs.Usage("usda has no resource type %q", uriType)
	}
	return fmt.Sprintf("https://fdc.nal.usda.gov/food-details/%s/nutrients", id), nil
}

// mapErr converts library errors into kit error kinds.
func mapErr(err error) error {
	if errors.Is(err, ErrNotFound) {
		return errs.NotFound("%s", err.Error())
	}
	return err
}
