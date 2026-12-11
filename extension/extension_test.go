package extension

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCommunityAddsNothing(t *testing.T) {
	b := Community()
	if b.Edition() != "community" {
		t.Fatalf("Edition() = %q; want %q", b.Edition(), "community")
	}
	for _, feature := range []string{"saml", "scim", "pbac", "audit-streaming", "unknown", ""} {
		if b.Enabled(feature) {
			t.Errorf("Enabled(%q) = true; the Community edition enables no paid feature", feature)
		}
	}
	mux := http.NewServeMux()
	b.RegisterRoutes(mux)
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/enterprise", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d; the Community bridge must register no routes", rr.Code)
	}
}
