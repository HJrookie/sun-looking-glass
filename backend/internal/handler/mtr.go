package handler

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"sun-looking-glass/internal/middleware"
)

type MTRHandler struct {
	guard *middleware.Guard
	sem   chan struct{}
}

func NewMTRHandler(guard *middleware.Guard) *MTRHandler {
	return &MTRHandler{
		guard: guard,
		sem:   make(chan struct{}, 2), // 最多允许 2 个并发 MTR 进程
	}
}

func (h *MTRHandler) HandleMTR(w http.ResponseWriter, r *http.Request) {
	ip, _, ok := h.guard.CheckAccess(w, r, false)
	if !ok {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	parsed := net.ParseIP(ip)
	if parsed == nil || parsed.IsLoopback() || parsed.IsPrivate() || parsed.IsLinkLocalUnicast() || parsed.IsMulticast() {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        false,
			"available": false,
			"target_ip": ip,
			"message":   "检测到内网/回环 IP（" + ip + "），本地开发环境无法执行公网回程追踪；部署到公网 VPS 后会自动追踪访客真实公网 IP。",
		})
		return
	}

	if !h.guard.AllowMTR(ip) {
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        false,
			"available": true,
			"target_ip": ip,
			"message":   "您本小时的回程路由追踪次数已达上限，请稍后再试。",
		})
		return
	}

	mtrPath, err := exec.LookPath("mtr")
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        false,
			"available": false,
			"target_ip": ip,
			"message":   "服务器未安装 mtr 工具（Linux 请安装 mtr-tiny 或 mtr）。",
		})
		return
	}

	select {
	case h.sem <- struct{}{}:
		defer func() { <-h.sem }()
	case <-time.After(3 * time.Second):
		w.WriteHeader(http.StatusTooManyRequests)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        false,
			"available": true,
			"target_ip": ip,
			"message":   "当前回程诊断队列繁忙，请几秒后重试。",
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, mtrPath, "-n", "-r", "-c", "5", "-j", ip)
	out, err := cmd.CombinedOutput()
	if err != nil {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        false,
			"available": false,
			"target_ip": ip,
			"message":   "MTR 执行失败: " + strings.TrimSpace(string(out)),
		})
		return
	}

	var parsedJSON any
	if json.Unmarshal(out, &parsedJSON) == nil {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":        true,
			"available": true,
			"target_ip": ip,
			"format":    "json",
			"report":    parsedJSON,
		})
		return
	}

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"available": true,
		"target_ip": ip,
		"format":    "text",
		"raw":       string(out),
	})
}
