package usda

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestClient(srv *httptest.Server) *Client {
	c := NewClient()
	c.baseURL = srv.URL + "/fdc"
	c.Rate = 0
	return c
}

const sampleFoodJSON = `{
  "fdcId": 454004,
  "description": "APPLE, RAW",
  "dataType": "Foundation",
  "brandOwner": "",
  "foodNutrients": [
    {"nutrientName": "Protein", "unitName": "g", "value": 0.26},
    {"nutrientName": "Energy", "unitName": "kcal", "value": 52}
  ]
}`

func TestGetSendsUserAgent(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("request carried no User-Agent")
		}
		_, _ = w.Write([]byte(`{"totalHits":0,"foods":[]}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, err := c.Search(context.Background(), "test", "", 1)
	if err != nil {
		t.Fatal(err)
	}
}

func TestGetRetriesOn503(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if hits < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{"totalHits":0,"foods":[]}`))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	c.Retries = 5

	start := time.Now()
	_, err := c.Search(context.Background(), "test", "", 1)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 3 {
		t.Errorf("server saw %d hits, want 3", hits)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Error("retries did not back off")
	}
}

func TestSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/foods/search") {
			http.NotFound(w, r)
			return
		}
		q := r.URL.Query().Get("query")
		if q == "" {
			t.Error("missing query parameter")
		}
		apiKey := r.URL.Query().Get("api_key")
		if apiKey == "" {
			t.Error("missing api_key parameter")
		}
		resp := `{"totalHits":1,"currentPage":1,"totalPages":1,"foods":[` + sampleFoodJSON + `]}`
		_, _ = w.Write([]byte(resp))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	foods, err := c.Search(context.Background(), "apple", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(foods) != 1 {
		t.Fatalf("got %d foods, want 1", len(foods))
	}
	if foods[0].ID != 454004 {
		t.Errorf("ID = %d, want 454004", foods[0].ID)
	}
	if foods[0].Description != "APPLE, RAW" {
		t.Errorf("Description = %q, want APPLE, RAW", foods[0].Description)
	}
	if len(foods[0].Nutrients) != 2 {
		t.Errorf("Nutrients count = %d, want 2", len(foods[0].Nutrients))
	}
}

func TestFoodByID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/food/454004") {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(sampleFoodJSON))
	}))
	defer srv.Close()

	c := newTestClient(srv)
	food, err := c.Food(context.Background(), 454004)
	if err != nil {
		t.Fatal(err)
	}
	if food.ID != 454004 {
		t.Errorf("ID = %d, want 454004", food.ID)
	}
	if food.DataType != "Foundation" {
		t.Errorf("DataType = %q, want Foundation", food.DataType)
	}
}

func TestList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/foods/list") {
			http.NotFound(w, r)
			return
		}
		dt := r.URL.Query().Get("dataType")
		if dt != "Foundation" {
			t.Errorf("dataType = %q, want Foundation", dt)
		}
		foods := []json.RawMessage{json.RawMessage(sampleFoodJSON)}
		b, _ := json.Marshal(foods)
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	foods, err := c.List(context.Background(), "Foundation", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(foods) != 1 {
		t.Fatalf("got %d foods, want 1", len(foods))
	}
}

func TestFood404(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	c := newTestClient(srv)
	_, err := c.Food(context.Background(), 99999)
	if err == nil {
		t.Fatal("expected error for 404, got nil")
	}
}
