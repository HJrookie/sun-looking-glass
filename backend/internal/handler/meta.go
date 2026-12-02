package handler

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"sun-looking-glass/internal/config"
	"sun-looking-glass/internal/geoip"
	"sun-looking-glass/internal/middleware"
	"sun-looking-glass/internal/sysinfo"
)

type MetaHandler struct {
	cfg       *config.Config
	guard     *middleware.Guard
	collector *sysinfo.Collector
	nodeProbe *geoip.NodeProbe
}

func NewMetaHandler(cfg *config.Config, guard *middleware.Guard, collector *sysinfo.Collector, nodeProbe *geoip.NodeProbe) *MetaHandler {
	return &MetaHandler{
		cfg:       cfg,
		guard:     guard,
		collector: collector,
		nodeProbe: nodeProbe,
	}
}

func isPlaceholderNodeValue(val string) bool {
	v := strings.TrimSpace(val)
	return v == "" || v == "Global Edge" || v == "Local Dev / San Jose, US" || v == "Sun Cloud"
}

func (h *MetaHandler) HandleInfo(w http.ResponseWriter, r *http.Request) {
	clientIP := h.guard.ClientIP(r)
	ipVersion := "IPv4"
	if parsed := net.ParseIP(clientIP); parsed != nil && parsed.To4() == nil {
		ipVersion = "IPv6"
	}

	proto := r.Proto
	if forwardedProto := strings.TrimSpace(r.Header.Get("X-Server-Protocol")); forwardedProto != "" {
		proto = forwardedProto
	}

	token := h.guard.ExtractToken(r)
	tokenValid := false
	if token != "" {
		tokenValid, _ = h.guard.ValidateToken(token, false)
	}

	var detected geoip.SelfNodeInfo
	if h.nodeProbe != nil {
		detected = h.nodeProbe.LatestOrWait(900 * time.Millisecond)
	}

	locZh := strings.TrimSpace(h.cfg.Node.Location)
	locEn := locZh
	locInferred := false
	if isPlaceholderNodeValue(locZh) {
		locInferred = true
		if detected.LocationZh != "" {
			locZh = detected.LocationZh
			locEn = detected.LocationEn
			if locEn == "" {
				locEn = locZh
			}
		} else {
			locZh = "本地 / 未知公网位置"
			locEn = "Local / Unknown Location"
		}
	}

	provider := strings.TrimSpace(h.cfg.Node.Provider)
	provInferred := false
	if isPlaceholderNodeValue(provider) {
		provInferred = true
		provider = detected.Provider
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok": true,
		"node": map[string]any{
			"name":          h.cfg.Node.Name,
			"location":      locZh,
			"location_zh":   locZh,
			"location_en":   locEn,
			"provider":      provider,
			"asn":           detected.ASN,
			"public_ip":     detected.PublicIP,
			"country_code":  detected.CountryCode,
			"reverse_dns":   detected.ReverseDNS,
			"inferred":      locInferred || provInferred,
			"sources":       detected.Sources,
			"ipv4_endpoint": h.cfg.Node.IPv4Endpoint,
			"ipv6_endpoint": h.cfg.Node.IPv6Endpoint,
			"h3_endpoint":   h.cfg.Node.H3Endpoint,
		},
		"visitor": map[string]any{
			"ip":         clientIP,
			"ip_version": ipVersion,
			"protocol":   proto,
		},
		"security": map[string]any{
			"enable_speedtest":       h.cfg.Security.EnableSpeedtest,
			"enable_static_files":    h.cfg.Security.EnableStaticFiles,
			"endurance_seconds":      h.cfg.Security.EnduranceSeconds,
			"max_egress_mbps":        h.cfg.Security.MaxEgressMbps,
			"require_session_ticket": h.cfg.Security.RequireSessionTicket,
			"turnstile_enabled":      h.guard.TurnstileEnabled(),
			"turnstile_site_key": func() string {
				if h.guard.TurnstileEnabled() {
					return h.cfg.Security.TurnstileSiteKey
				}
				return ""
			}(),
			"private_token_only":  h.cfg.Security.PrivateTokenOnly,
			"token_valid":         tokenValid,
			"allow_custom_target": h.cfg.Security.AllowCustomTarget,
		},
		"quota":  h.guard.QuotaStatus(clientIP),
		"vitals": h.collector.Latest(),
	})
}

func (h *MetaHandler) HandleStartSession(w http.ResponseWriter, r *http.Request) {
	ip, _, ok := h.guard.CheckAccessWithOpts(w, r, middleware.AccessOptions{
		Heavy:          false,
		RequireSession: false,
		RateLimit:      true,
	})
	if !ok {
		return
	}

	if !h.cfg.Security.EnableSpeedtest {
		middleware.WriteJSONError(w, http.StatusForbidden, "speedtest_disabled", "当前节点处于安全 Looking Glass 模式，已禁用大流量带宽测速，仅开放延迟与路由诊断。")
		return
	}

	var reqBody struct {
		TurnstileToken string `json:"cf_turnstile_response"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&reqBody)
	}

	token := h.guard.ExtractToken(r)
	if token != "" {
		valid, reason := h.guard.ValidateToken(token, true)
		if !valid && h.cfg.Security.PrivateTokenOnly {
			middleware.WriteJSONError(w, http.StatusForbidden, reason, "分享 Token 无效、已过期或已达最大使用次数")
			return
		}
	}

	if h.guard.TurnstileEnabled() {
		if ok, errMsg := h.guard.VerifyTurnstile(r.Context(), reqBody.TurnstileToken, ip); !ok {
			middleware.WriteJSONError(w, http.StatusForbidden, "turnstile_failed", errMsg)
			return
		}
	}

	sid, err := h.guard.IssueSessionTicket(ip)
	if err != nil {
		middleware.WriteJSONError(w, http.StatusInternalServerError, "session_error", "无法创建测速会话")
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":         true,
		"session_id": sid,
		"quota":      h.guard.QuotaStatus(ip),
	})
}

func (h *MetaHandler) HandleVitalsSSE(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	send := func() bool {
		payload, _ := json.Marshal(h.collector.Latest())
		if _, err := fmt.Fprintf(w, "data: %s\n\n", payload); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !send() {
		return
	}

	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
			if !send() {
				return
			}
		}
	}
}

func (h *MetaHandler) HandleCreateToken(w http.ResponseWriter, r *http.Request) {
	secret := strings.TrimSpace(r.Header.Get("X-Admin-Secret"))
	if h.cfg.Security.AdminSecret == "" || secret != h.cfg.Security.AdminSecret {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "unauthorized",
			"message": "管理员密钥不正确",
		})
		return
	}

	var req struct {
		TTLMinutes int    `json:"ttl_minutes"`
		MaxUses    int    `json:"max_uses"`
		Note       string `json:"note"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	token, err := h.guard.CreateShareToken(req.TTLMinutes, req.MaxUses, req.Note)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    true,
		"token": token,
	})
}
