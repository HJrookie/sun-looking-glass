package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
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
	Month              string `json:"month"`
	MonthlyUsedBytes   int64  `json:"monthly_used_bytes"`
	MonthlyLimitBytes  int64  `json:"monthly_limit_bytes"`
	MonthlyExceeded    bool   `json:"monthly_exceeded"`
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

type SessionTicket struct {
	ID           string
	IP           string
	ExpiresAt    time.Time
	MaxRequests  int
	UsedRequests int
}

type ipHourRecord struct {
	WindowStart time.Time
	Bytes       int64
	MTRCount    int
}

type ipMinuteRecord struct {
	WindowStart time.Time
	Count       int
}

type persistedQuota struct {
	Date         string `json:"date"`
	DailyBytes   int64  `json:"daily_bytes"`
	Month        string `json:"month,omitempty"`
	MonthlyBytes int64  `json:"monthly_bytes,omitempty"`
}

type AccessOptions struct {
	Heavy          bool
	RequireSession bool
	RateLimit      bool
}

type Guard struct {
	cfg           *config.Config
	trustedNets   []*net.IPNet
	trustedSingle []net.IP
	httpClient    *http.Client

	quotaMu      sync.Mutex
	quotaDate    string
	quotaMonth   string
	dailyBytes   atomic.Int64
	monthlyBytes atomic.Int64

	ipMu             sync.Mutex
	globalConcurrent int
	concurrent       map[string]int
	ipHourly         map[string]*ipHourRecord
	ipMinute         map[string]*ipMinuteRecord

	sessionMu sync.Mutex
	sessions  map[string]*SessionTicket

	tokenMu sync.Mutex
	tokens  map[string]*ShareToken

	paceMu        sync.Mutex
	paceNextAvail time.Time
}

func NewGuard(cfg *config.Config) *Guard {
	now := time.Now()
	g := &Guard{
		cfg:        cfg,
		httpClient: &http.Client{Timeout: 8 * time.Second},
		quotaDate:  now.Format("2006-01-02"),
		quotaMonth: now.Format("2006-01"),
		concurrent: make(map[string]int),
		ipHourly:   make(map[string]*ipHourRecord),
		ipMinute:   make(map[string]*ipMinuteRecord),
		sessions:   make(map[string]*SessionTicket),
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

func (g *Guard) Config() *config.Config {
	return g.cfg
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
		if json.Unmarshal(data, &pq) == nil {
			if pq.Date == g.quotaDate {
				g.dailyBytes.Store(pq.DailyBytes)
			}
			if pq.Month == g.quotaMonth {
				g.monthlyBytes.Store(pq.MonthlyBytes)
			} else if pq.Month == "" && strings.HasPrefix(pq.Date, g.quotaMonth) {
				g.monthlyBytes.Store(pq.DailyBytes)
			}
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
	g.rotateWindowsIfNeeded()
	pq := persistedQuota{
		Date:         g.quotaDate,
		DailyBytes:   g.dailyBytes.Load(),
		Month:        g.quotaMonth,
		MonthlyBytes: g.monthlyBytes.Load(),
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

func (g *Guard) rotateWindowsIfNeeded() {
	now := time.Now()
	today := now.Format("2006-01-02")
	month := now.Format("2006-01")
	g.quotaMu.Lock()
	defer g.quotaMu.Unlock()
	if g.quotaDate != today {
		g.quotaDate = today
		g.dailyBytes.Store(0)
	}
	if g.quotaMonth != month {
		g.quotaMonth = month
		g.monthlyBytes.Store(0)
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
	g.rotateWindowsIfNeeded()
	g.dailyBytes.Add(n)
	g.monthlyBytes.Add(n)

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

func (g *Guard) allowIPMinuteLocked(ip string) bool {
	limit := g.cfg.Security.IPRequestsPerMinute
	if limit <= 0 {
		return true
	}
	now := time.Now()
	rec, ok := g.ipMinute[ip]
	if !ok || now.Sub(rec.WindowStart) >= time.Minute {
		rec = &ipMinuteRecord{WindowStart: now}
		g.ipMinute[ip] = rec
	}
	if rec.Count >= limit {
		return false
	}
	rec.Count++
	return true
}

func (g *Guard) IsDailyQuotaExceeded() bool {
	g.rotateWindowsIfNeeded()
	if g.cfg.Security.DailyTrafficGB > 0 {
		limit := g.cfg.Security.DailyTrafficGB * 1024 * 1024 * 1024
		if g.dailyBytes.Load() >= limit {
			return true
		}
	}
	if g.cfg.Security.MonthlyTrafficGB > 0 {
		mLimit := g.cfg.Security.MonthlyTrafficGB * 1024 * 1024 * 1024
		if g.monthlyBytes.Load() >= mLimit {
			return true
		}
	}
	return false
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
	g.rotateWindowsIfNeeded()
	var dailyLimit int64
	if g.cfg.Security.DailyTrafficGB > 0 {
		dailyLimit = g.cfg.Security.DailyTrafficGB * 1024 * 1024 * 1024
	}
	var monthlyLimit int64
	if g.cfg.Security.MonthlyTrafficGB > 0 {
		monthlyLimit = g.cfg.Security.MonthlyTrafficGB * 1024 * 1024 * 1024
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
	mUsed := g.monthlyBytes.Load()
	dailyExc := dailyLimit > 0 && used >= dailyLimit
	monthlyExc := monthlyLimit > 0 && mUsed >= monthlyLimit

	return QuotaSnapshot{
		Date:               g.quotaDate,
		DailyUsedBytes:     used,
		DailyLimitBytes:    dailyLimit,
		Exceeded:           dailyExc || monthlyExc,
		Month:              g.quotaMonth,
		MonthlyUsedBytes:   mUsed,
		MonthlyLimitBytes:  monthlyLimit,
		MonthlyExceeded:    monthlyExc,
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

func (g *Guard) IssueSessionTicket(ip string) (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	sid := "sgs_" + hex.EncodeToString(buf)
	now := time.Now()

	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()
	for k, v := range g.sessions {
		if now.After(v.ExpiresAt) {
			delete(g.sessions, k)
		}
	}
	g.sessions[sid] = &SessionTicket{
		ID:          sid,
		IP:          ip,
		ExpiresAt:   now.Add(120 * time.Second),
		MaxRequests: 120,
	}
	return sid, nil
}

func (g *Guard) ExtractSessionID(r *http.Request) string {
	if sid := strings.TrimSpace(r.Header.Get("X-Sun-Session")); sid != "" {
		return sid
	}
	return strings.TrimSpace(r.URL.Query().Get("sid"))
}

func (g *Guard) ValidateAndConsumeSession(sid, ip string) (bool, string, string) {
	if sid == "" {
		return false, "session_required", "测速请求缺少有效会话门票，请通过页面点击开始测速。"
	}
	now := time.Now()
	g.sessionMu.Lock()
	defer g.sessionMu.Unlock()

	ticket, ok := g.sessions[sid]
	if !ok {
		return false, "invalid_session", "测速会话门票无效或已失效，请重新开始测速。"
	}
	if now.After(ticket.ExpiresAt) {
		delete(g.sessions, sid)
		return false, "session_expired", "测速会话已超时，请重新开始测速。"
	}
	if ticket.IP != ip {
		return false, "session_ip_mismatch", "会话门票与当前访问 IP 不匹配。"
	}
	if ticket.UsedRequests >= ticket.MaxRequests {
		return false, "session_quota_exhausted", "单次测速会话请求次数已达上限。"
	}
	ticket.UsedRequests++
	return true, "", ""
}

// WaitEgress enforces optional application-level global egress Mbps ceiling across all active streams.
func (g *Guard) WaitEgress(ctx context.Context, bytesCount int64) {
	maxMbps := g.cfg.Security.MaxEgressMbps
	if maxMbps <= 0 || bytesCount <= 0 {
		return
	}
	dur := time.Duration(float64(bytesCount*8) / float64(maxMbps*1_000_000) * float64(time.Second))
	if dur <= 0 {
		return
	}

	g.paceMu.Lock()
	now := time.Now()
	if g.paceNextAvail.Before(now) {
		g.paceNextAvail = now
	}
	g.paceNextAvail = g.paceNextAvail.Add(dur)
	waitDur := g.paceNextAvail.Sub(now)
	g.paceMu.Unlock()

	if waitDur > 5*time.Millisecond {
		timer := time.NewTimer(waitDur)
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
	}
}

func (g *Guard) TurnstileEnabled() bool {
	return strings.TrimSpace(g.cfg.Security.TurnstileSiteKey) != "" &&
		strings.TrimSpace(g.cfg.Security.TurnstileSecretKey) != ""
}

// VerifyTurnstile performs canonical server-side Cloudflare Turnstile siteverify (fail-closed).
func (g *Guard) VerifyTurnstile(ctx context.Context, token, remoteIP string) (bool, string) {
	if !g.TurnstileEnabled() {
		return true, ""
	}
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 2048 {
		return false, "请先完成 Cloudflare Turnstile 人机验证后再开始测速。"
	}

	form := url.Values{}
	form.Set("secret", g.cfg.Security.TurnstileSecretKey)
	form.Set("response", token)
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}

	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, "https://challenges.cloudflare.com/turnstile/v0/siteverify", strings.NewReader(form.Encode()))
	if err != nil {
		return false, "人机验证请求构造失败。"
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := g.httpClient.Do(req)
	if err != nil {
		return false, "无法连接 Cloudflare Turnstile 验证服务，已拒绝本次测速请求。"
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return false, "Turnstile 人机验证服务返回异常状态。"
	}

	var result struct {
		Success    bool     `json:"success"`
		Action     string   `json:"action"`
		Hostname   string   `json:"hostname"`
		ErrorCodes []string `json:"error-codes"`
	}
	if json.NewDecoder(resp.Body).Decode(&result) != nil || !result.Success {
		return false, "Turnstile 人机验证未通过或已过期，请刷新验证后重试。"
	}
	if result.Action != "" && result.Action != "speedtest" {
		return false, "Turnstile 验证动作不匹配。"
	}
	if len(g.cfg.Security.TurnstileHostnames) > 0 {
		matched := false
		for _, allowed := range g.cfg.Security.TurnstileHostnames {
			if strings.EqualFold(strings.TrimSpace(allowed), result.Hostname) {
				matched = true
				break
			}
		}
		if !matched {
			return false, "Turnstile 验证域名不在允许列表中。"
		}
	}
	return true, ""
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
	return g.CheckAccessWithOpts(w, r, AccessOptions{
		Heavy:          heavy,
		RequireSession: heavy && g.cfg.Security.RequireSessionTicket,
		RateLimit:      heavy,
	})
}

func (g *Guard) CheckAccessWithOpts(w http.ResponseWriter, r *http.Request, opts AccessOptions) (string, func(), bool) {
	ip := g.ClientIP(r)
	token := g.ExtractToken(r)
	tokenValid := false
	if token != "" {
		tokenValid, _ = g.ValidateToken(token, false)
	}

	if g.cfg.Security.PrivateTokenOnly && !tokenValid {
		writeJSONError(w, http.StatusForbidden, "token_required", "当前节点处于私密分享模式，需要有效的临时访问 Token 才能使用。")
		return "", nil, false
	}

	if g.IsDailyQuotaExceeded() {
		writeJSONError(w, http.StatusTooManyRequests, "daily_quota_exceeded", "全站测速流量已达每日或月度安全上限，保护熔断已开启。")
		return "", nil, false
	}

	if opts.RateLimit {
		g.ipMu.Lock()
		allowedRPM := g.allowIPMinuteLocked(ip)
		g.ipMu.Unlock()
		if !allowedRPM {
			writeJSONError(w, http.StatusTooManyRequests, "ip_rate_limited", "请求过于频繁，请稍后再试。")
			return "", nil, false
		}
	}

	if opts.RequireSession {
		sid := g.ExtractSessionID(r)
		if ok, code, msg := g.ValidateAndConsumeSession(sid, ip); !ok {
			writeJSONError(w, http.StatusForbidden, code, msg)
			return "", nil, false
		}
	}

	if !opts.Heavy {
		return ip, func() {}, true
	}

	if !tokenValid && g.IsIPHourlyExceeded(ip) {
		writeJSONError(w, http.StatusTooManyRequests, "ip_hourly_exceeded", "您的 IP 本小时测速流量已达上限，请稍后再试。")
		return "", nil, false
	}

	g.ipMu.Lock()
	activeGlobal := g.globalConcurrent
	if g.cfg.Security.MaxGlobalConcurrent > 0 && activeGlobal >= g.cfg.Security.MaxGlobalConcurrent {
		g.ipMu.Unlock()
		writeJSONError(w, http.StatusTooManyRequests, "server_busy", "当前测速队列已满，请稍后再试。")
		return "", nil, false
	}
	active := g.concurrent[ip]
	if active >= g.cfg.Security.MaxConcurrentPerIP {
		g.ipMu.Unlock()
		writeJSONError(w, http.StatusTooManyRequests, "too_many_connections", "当前并发测速连接数过多，请稍候。")
		return "", nil, false
	}
	g.concurrent[ip] = active + 1
	g.globalConcurrent = activeGlobal + 1
	g.ipMu.Unlock()

	release := func() {
		g.ipMu.Lock()
		if g.concurrent[ip] <= 1 {
			delete(g.concurrent, ip)
		} else {
			g.concurrent[ip]--
		}
		if g.globalConcurrent > 0 {
			g.globalConcurrent--
		}
		g.ipMu.Unlock()
	}
	return ip, release, true
}

func (g *Guard) CORSMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Sun-Token, X-Sun-Session, X-Admin-Secret")
		w.Header().Set("Timing-Allow-Origin", "*")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func WriteJSONError(w http.ResponseWriter, status int, code, msg string) {
	writeJSONError(w, status, code, msg)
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
