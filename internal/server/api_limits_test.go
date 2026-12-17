package server

import (
	"context"
	"net/http"
	"testing"
)

func TestAccountLimitsAreEditedAndValidated(t *testing.T) {
	srv, store, _ := newTestServer(t)
	h := srv.Handler()
	brand := map[string]any{"slug": "limits", "name": "Limits", "niche": "tech", "language": "en-US", "market_country": "US"}
	if rec := do(t, h, "POST", "/api/brands", brand, nil); rec.Code != http.StatusCreated {
		t.Fatalf("brand: %d %s", rec.Code, rec.Body)
	}
	brands, err := store.ListBrands(context.Background())
	if err != nil || len(brands) != 1 {
		t.Fatalf("brands: %v %v", brands, err)
	}
	acc := map[string]any{"brand_id": brands[0].ID, "platform": "youtube", "handle": "@limits"}
	if rec := do(t, h, "POST", "/api/accounts", acc, nil); rec.Code != http.StatusCreated {
		t.Fatalf("account: %d %s", rec.Code, rec.Body)
	}
	list, err := store.PublisherAccounts(context.Background(), "")
	if err != nil || len(list) != 1 {
		t.Fatalf("accounts: %v %v", list, err)
	}
	path := "/api/accounts/" + list[0].ID + "/limits"
	good := map[string]any{"max_posts_per_day": 5, "posting_window_start": "10:30", "posting_window_end": "19:00", "cta_mode": "pinned_comment"}
	if rec := do(t, h, "PUT", path, good, nil); rec.Code != http.StatusOK {
		t.Fatalf("valid limits rejected: %d %s", rec.Code, rec.Body)
	}
	for field, value := range map[string]any{"max_posts_per_day": 0, "posting_window_start": "25:00", "cta_mode": "spam", "handle": "@other"} {
		bad := map[string]any{"max_posts_per_day": 3, "posting_window_start": "09:00", "posting_window_end": "21:00", "cta_mode": "none"}
		bad[field] = value
		if rec := do(t, h, "PUT", path, bad, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("%s=%v must be rejected, got %d", field, value, rec.Code)
		}
	}
	if rec := do(t, h, "PUT", "/api/accounts/acc_missing/limits", good, nil); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown account must be rejected, got %d", rec.Code)
	}
	list, err = store.PublisherAccounts(context.Background(), "")
	if err != nil || list[0].MaxPostsPerDay != 5 || list[0].PostingWindowStart != "10:30" ||
		list[0].PostingWindowEnd != "19:00" || list[0].CTAMode != "pinned_comment" {
		t.Fatalf("limits not stored: %+v %v", list, err)
	}
}
