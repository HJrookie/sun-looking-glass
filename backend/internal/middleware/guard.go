package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"sun-looking-glass/internal/config"
)

type QuotaSnapshot struct {
	Date               string `json:"date"`
	DailyUsedBytes     int64  `json:"daily_used_bytes"`
	DailyLimitBytes    int64  `json:"daily_limit_bytes"`
	Exceeded           bool   `json:"exceeded"`
	IPHourlyUsedBytes  int64  `json:"ip_hourly_used_bytes"`
	IPHourlyLimitBytes int64  `json:"ip_hourly_limit_bytes"`
	IPExceeded         bool   `json:"ip_exceeded"`
}

type ShareToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	MaxUses   int       `json:"max_uses"`
	UsedCount int       `json:"used_count"`
	Note      string    `json:"note,omitempty"`
}

type ipHourRecord struct {
	WindowStart time.Time
	Bytes       int64
	MTRCount    int
}

type persistedQuota struct {
	Date       string `json:"date"`
	DailyBytes int64  `json:"daily_bytes"`
}

type Guard struct {
	cfg           *config.Config
	trustedNets   []*net.IPNet
	trustedSingle []net.IP

	quotaMu    sync.Mutex
	quotaDate  string
	dailyBytes atomic.Int64

	ipMu       sync.Mutex
	concurrent map[string]int
	ipHourly   map[string]*ipHourRecord

	tokenMu sync.Mutex
	tokens  map[string]*ShareToken
}

func NewGuard(cfg *config.Config) *Guard {
	g := &Guard{
		cfg:        cfg,
		quotaDate:  time.Now().Format("2006-01-02"),
		concurrent: make(map[string]int),
		ipHourly:   make(map[string]*ipHourRecord),
		tokens:     make(map[string]*ShareToken),
	}
	for _, raw := range cfg.Server.TrustedProxies {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if strings.Contains(raw, "/") {
			if _, ipNet, err := net.ParseCIDR(raw); err == nil {
				g.trustedNets = append(g.trustedNets, ipNet)
			}
		} else if ip := net.ParseIP(raw); ip != nil {
			g.trustedSingle = append(g.trustedSingle, ip)
		}
	}
	_ = os.MkdirAll(cfg.Server.DataDir, 0o755)
	g.loadState()
	return g
}

func (g *Guard) StartPersistence(stopCh <-chan struct{}) {
	ticker := time.NewTicker(10 * time.Second)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				g.SaveState()
				return
			case <-ticker.C:
				g.SaveState()
			}
		}
	}()
}

func (g *Guard) quotaFile() string {
	return filepath.Join(g.cfg.Server.DataDir, "quota.json")
}

func (g *Guard) tokensFile() string {
	return filepath.Join(g.cfg.Server.DataDir, "tokens.json")
}

func (g *Guard) loadState() {
	if data, err := os.ReadFile(g.quotaFile()); err == nil {
		var pq persistedQuota
		if json.Unmarshal(data, &pq) == nil && pq.Date == g.quotaDate {
			g.dailyBytes.Store(pq.DailyBytes)
		}
	}
	if data, err := os.ReadFile(g.tokensFile()); err == nil {
		var list []*ShareToken
		if json.Unmarshal(data, &list) == nil {
			now := time.Now()
			for _, t := range list {
				if t.ExpiresAt.After(now) {
					g.tokens[t.Token] = t
				}
			}
		}
	}
}

func (g *Guard) SaveState() {
	g.rotateDateIfNeeded()
	pq := persistedQuota{
		Date:       g.quotaDate,
		DailyBytes: g.dailyBytes.Load(),
	}
	if b, err := json.MarshalIndent(pq, "", "  "); err == nil {
		_ = os.WriteFile(g.quotaFile(), b, 0o644)
	}

	g.tokenMu.Lock()
	var active []*ShareToken
	now := time.Now()
	for k, t := range g.tokens {
		if t.ExpiresAt.Before(now) {
			delete(g.tokens, k)
			continue
		}
		active = append(active, t)
	}
	g.tokenMu.Unlock()

	if b, err := json.MarshalIndent(active, "", "  "); err == nil {
		_ = os.WriteFile(g.tokensFile(), b, 0o644)
	}
}

func (g *Guard) rotateDateIfNeeded() {
	today := time.Now().Format("2006-01-02")
	g.quotaMu.Lock()
	defer g.quotaMu.Unlock()
	if g.quotaDate != today {
		g.quotaDate = today
		g.dailyBytes.Store(0)
	}
}

func (g *Guard) isTrustedProxy(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, s := range g.trustedSingle {
		if s.Equal(ip) {
			return true
		}
	}
	for _, n := range g.trustedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (g *Guard) ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host = strings.TrimSpace(host)

	if g.isTrustedProxy(host) {
		if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
			if parsed := net.ParseIP(xri); parsed != nil {
				return parsed.String()
			}
		}
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			parts := strings.Split(xff, ",")
			if len(parts) > 0 {
				candidate := strings.TrimSpace(parts[0])
				if parsed := net.ParseIP(candidate); parsed != nil {
					return parsed.String()
				}
			}
		}
	}
	return host
}

func (g *Guard) AddTraffic(ip string, n int64) {
	if n <= 0 {
		return
	}
	g.rotateDateIfNeeded()
	g.dailyBytes.Add(n)

	g.ipMu.Lock()
	rec := g.getOrResetIPHourlyLocked(ip)
	rec.Bytes += n
	g.ipMu.Unlock()
}

func (g *Guard) getOrResetIPHourlyLocked(ip string) *ipHourRecord {
	now := time.Now()
	rec, ok := g.ipHourly[ip]
	if !ok || now.Sub(rec.WindowStart) >= time.Hour {
		rec = &ipHourRecord{WindowStart: now}
		g.ipHourly[ip] = rec
	}
	return rec
}

func (g *Guard) IsDailyQuotaExceeded() bool {
	g.rotateDateIfNeeded()
	if g.cfg.Security.DailyTrafficGB <= 0 {
		return false
	}
	limit := g.cfg.Security.DailyTrafficGB * 1024 * 1024 * 1024
	return g.dailyBytes.Load() >= limit
}

func (g *Guard) IsIPHourlyExceeded(ip string) bool {
	if g.cfg.Security.PerIPHourlyGB <= 0 {
		return false
	}
	limit := g.cfg.Security.PerIPHourlyGB * 1024 * 1024 * 1024
	g.ipMu.Lock()
	defer g.ipMu.Unlock()
	rec := g.getOrResetIPHourlyLocked(ip)
	return rec.Bytes >= limit
}

func (g *Guard) QuotaStatus(ip string) QuotaSnapshot {
	g.rotateDateIfNeeded()
	var dailyLimit int64
	if g.cfg.Security.DailyTrafficGB > 0 {
		dailyLimit = g.cfg.Security.DailyTrafficGB * 1024 * 1024 * 1024
	}
	var ipLimit int64
	if g.cfg.Security.PerIPHourlyGB > 0 {
		ipLimit = g.cfg.Security.PerIPHourlyGB * 1024 * 1024 * 1024
	}

	g.ipMu.Lock()
	rec := g.getOrResetIPHourlyLocked(ip)
	ipUsed := rec.Bytes
	g.ipMu.Unlock()

	used := g.dailyBytes.Load()
	return QuotaSnapshot{
		Date:               g.quotaDate,
		DailyUsedBytes:     used,
		DailyLimitBytes:    dailyLimit,
		Exceeded:           dailyLimit > 0 && used >= dailyLimit,
		IPHourlyUsedBytes:  ipUsed,
		IPHourlyLimitBytes: ipLimit,
		IPExceeded:         ipLimit > 0 && ipUsed >= ipLimit,
	}
}

func (g *Guard) AllowMTR(ip string) bool {
	limit := g.cfg.Security.MTRPerHour
	if limit <= 0 {
		return true
	}
	g.ipMu.Lock()
	defer g.ipMu.Unlock()
	rec := g.getOrResetIPHourlyLocked(ip)
	if rec.MTRCount >= limit {
		return false
	}
	rec.MTRCount++
	return true
}

func (g *Guard) ExtractToken(r *http.Request) string {
	if t := strings.TrimSpace(r.URL.Query().Get("token")); t != "" {
		return t
	}
	return strings.TrimSpace(r.Header.Get("X-Sun-Token"))
}

func (g *Guard) ValidateToken(token string, consume bool) (bool, string) {
	if token == "" {
		return false, "missing_token"
	}
	g.tokenMu.Lock()
	defer g.tokenMu.Unlock()

	t, ok := g.tokens[token]
	if !ok {
		return false, "invalid_token"
	}
	if time.Now().After(t.ExpiresAt) {
		delete(g.tokens, token)
		return false, "expired_token"
	}
	if t.MaxUses > 0 && t.UsedCount >= t.MaxUses {
		return false, "token_uses_exhausted"
	}
	if consume {
		t.UsedCount++
	}
	return true, ""
}

func (g *Guard) CreateShareToken(ttlMinutes int, maxUses int, note string) (*ShareToken, error) {
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	if ttlMinutes <= 0 {
		ttlMinutes = 120
	}
	t := &ShareToken{
		Token:     "sun_" + hex.EncodeToString(buf),
		ExpiresAt: time.Now().Add(time.Duration(ttlMinutes) * time.Minute),
		MaxUses:   maxUses,
		Note:      note,
	}
	g.tokenMu.Lock()
	g.tokens[t.Token] = t
	g.tokenMu.Unlock()
	g.SaveState()
	return t, nil
}

func (g *Guard) CheckAccess(w http.ResponseWriter, r *http.Request, heavy bool) (string, func(), bool) {
	ip := g.ClientIP(r)
	token := g.ExtractToken(r)
	tokenValid := false
	if token != "" {
		tokenValid, _ = g.ValidateToken(token, false)
	}

	if g.cfg.Security.PrivateTokenOnly && !tokenValid {
		writeJSONError(w, http.StatusForbidden, "token_required", "当前节点处于私密分享模式，需要有效的临时访问 Token 才能测速。")
		return "", nil, false
	}

	if g.IsDailyQuotaExceeded() {
		writeJSONError(w, http.StatusTooManyRequests, "daily_quota_exceeded", "今日全站测速流量已达上限，保护熔断已开启。")
		return "", nil, false
	}

	if !heavy {
		return ip, func() {}, true
	}

	if !tokenValid && g.IsIPHourlyExceeded(ip) {
		writeJSONError(w, http.StatusTooManyRequests, "ip_hourly_exceeded", "您的 IP 本小时测速流量已达上限，请稍后再试。")
		return "", nil, false
	}

	g.ipMu.Lock()
	active := g.concurrent[ip]
	if active >= g.cfg.Security.MaxConcurrentPerIP {
		g.ipMu.Unlock()
		writeJSONError(w, http.StatusTooManyRequests, "too_many_connections", "当前并发测速连接数过多，请稍候。")
		return "", nil, false
	}
	g.concurrent[ip] = active + 1
	g.ipMu.Unlock()

	release := func() {
		g.ipMu.Lock()
		if g.concurrent[ip] <= 1 {
			delete(g.concurrent, ip)
		} else {
			g.concurrent[ip]--
		}
		g.ipMu.Unlock()
	}
	return ip, release, true
}

func (g *Guard) CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Sun-Token, X-Admin-Secret")
		w.Header().Set("Timing-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSONError(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      false,
		"error":   code,
		"message": msg,
	})
}
