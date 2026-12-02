package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"sun-looking-glass/internal/config"
)

func TestSessionTicketBindingAndIsolation(t *testing.T) {
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	g := NewGuard(cfg)

	sid, err := g.IssueSessionTicket("1.2.3.4")
	if err != nil || sid == "" {
		t.Fatalf("IssueSessionTicket failed: %v", err)
	}

	// Valid IP succeeds
	if ok, code, _ := g.ValidateAndConsumeSession(sid, "1.2.3.4"); !ok {
		t.Fatalf("expected valid ticket for matching IP, got %s", code)
	}

	// Different IP rejected
	if ok, code, _ := g.ValidateAndConsumeSession(sid, "5.6.7.8"); ok || code != "session_ip_mismatch" {
		t.Fatalf("expected session_ip_mismatch, got ok=%v code=%s", ok, code)
	}

	// Missing ticket rejected by CheckAccess(heavy=true)
	req := httptest.NewRequest(http.MethodGet, "/api/download", nil)
	req.RemoteAddr = "1.2.3.4:12345"
	rr := httptest.NewRecorder()
	if _, _, ok := g.CheckAccess(rr, req, true); ok || rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when missing session ticket, got ok=%v status=%d", ok, rr.Code)
	}
}

func TestMonthlyAndDailyQuotaBreaker(t *testing.T) {
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	cfg.Security.DailyTrafficGB = 100
	cfg.Security.MonthlyTrafficGB = 1
	g := NewGuard(cfg)

	g.AddTraffic("1.2.3.4", 1024*1024*1024)
	if !g.IsDailyQuotaExceeded() {
		t.Fatalf("expected monthly quota exceeded to trip circuit breaker")
	}
}

func TestPerIPMinuteRateLimit(t *testing.T) {
	cfg := config.Default()
	cfg.Server.DataDir = t.TempDir()
	cfg.Security.IPRequestsPerMinute = 2
	cfg.Security.RequireSessionTicket = false
	g := NewGuard(cfg)

	for i := 0; i < 2; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/chunk", nil)
		req.RemoteAddr = "9.9.9.9:1111"
		rr := httptest.NewRecorder()
		if _, _, ok := g.CheckAccessWithOpts(rr, req, AccessOptions{RateLimit: true}); !ok {
			t.Fatalf("request %d should pass rate limit", i+1)
		}
	}

	req3 := httptest.NewRequest(http.MethodGet, "/api/chunk", nil)
	req3.RemoteAddr = "9.9.9.9:1111"
	rr3 := httptest.NewRecorder()
	if _, _, ok := g.CheckAccessWithOpts(rr3, req3, AccessOptions{RateLimit: true}); ok || rr3.Code != http.StatusTooManyRequests {
		t.Fatalf("3rd request should hit 429 rate limit, got ok=%v status=%d", ok, rr3.Code)
	}
}
