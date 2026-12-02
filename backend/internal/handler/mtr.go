package handler

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"sun-looking-glass/internal/config"
	"sun-looking-glass/internal/geoip"
	"sun-looking-glass/internal/middleware"
)

type MTRHandler struct {
	cfg   *config.Config
	guard *middleware.Guard
	geo   *geoip.Resolver
	sem   chan struct{}
}

func NewMTRHandler(cfg *config.Config, guard *middleware.Guard, geo *geoip.Resolver) *MTRHandler {
	return &MTRHandler{
		cfg:   cfg,
		guard: guard,
		geo:   geo,
		sem:   make(chan struct{}, 2), // 最多允许 2 个并发路由诊断进程
	}
}

// HandleMTR keeps backward compatibility for GET /api/mtr.
func (h *MTRHandler) HandleMTR(w http.ResponseWriter, r *http.Request) {
	h.HandleTrace(w, r)
}

// HandleTrace serves GET /api/trace supporting mtr (ICMP/TCP/UDP) and traceroute (ICMP/TCP/UDP)
// for either the visitor's own public IP or a validated user-supplied public target.
func (h *MTRHandler) HandleTrace(w http.ResponseWriter, r *http.Request) {
	clientIP, _, ok := h.guard.CheckAccess(w, r, false)
	if !ok {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	q := r.URL.Query()
	tool := strings.ToLower(strings.TrimSpace(q.Get("tool")))
	if tool != "traceroute" {
		tool = "mtr"
	}

	proto := strings.ToLower(strings.TrimSpace(q.Get("proto")))
	if proto != "tcp" && proto != "udp" {
		proto = "icmp"
	}

	port := 443
	if rawPort := strings.TrimSpace(q.Get("port")); rawPort != "" {
		if p, err := strconv.Atoi(rawPort); err == nil && p >= 1 && p <= 65535 {
			port = p
		} else {
			w.WriteHeader(http.StatusBadRequest)
			writeTraceError(w, "invalid_port", "", "端口号必须在 1 ~ 65535 之间。")
			return
		}
	}

	cycles := 5
	if rawCycles := strings.TrimSpace(q.Get("cycles")); rawCycles != "" {
		if c, err := strconv.Atoi(rawCycles); err == nil && c >= 1 && c <= 10 {
			cycles = c
		}
	}

	lang := strings.ToLower(strings.TrimSpace(q.Get("lang")))
	if lang != "en" {
		lang = "zh"
	}

	rawTarget := q.Get("target")
	allowCustom := h.cfg == nil || h.cfg.Security.AllowCustomTarget
	targetIP, resolvedFrom, errCode, errMsg := ResolvePublicTarget(r.Context(), rawTarget, clientIP, allowCustom)
	if errCode != "" {
		if errCode == "invalid_target" || errCode == "private_target_forbidden" || errCode == "custom_target_disabled" {
			w.WriteHeader(http.StatusBadRequest)
		}
		writeTraceError(w, errCode, rawTarget, errMsg)
		return
	}

	if !h.guard.AllowMTR(clientIP) {
		w.WriteHeader(http.StatusTooManyRequests)
		writeTraceError(w, "rate_limited", targetIP, "您本小时的路由诊断次数已达上限，请稍后再试。")
		return
	}

	select {
	case h.sem <- struct{}{}:
		defer func() { <-h.sem }()
	case <-time.After(3 * time.Second):
		w.WriteHeader(http.StatusTooManyRequests)
		writeTraceError(w, "queue_busy", targetIP, "当前路由诊断队列繁忙，请几秒后重试。")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 22*time.Second)
	defer cancel()

	var (
		hops       []TraceHop
		engineUsed string
		rawOutput  string
		execErrMsg string
	)

	if tool == "traceroute" {
		hops, engineUsed, rawOutput, execErrMsg = h.runTracerouteWithFallback(ctx, targetIP, proto, port)
	} else {
		hops, engineUsed, rawOutput, execErrMsg = h.runMTR(ctx, targetIP, proto, port, cycles)
	}

	if execErrMsg != "" {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            false,
			"available":     false,
			"tool":          tool,
			"proto":         proto,
			"port":          port,
			"target_ip":     targetIP,
			"resolved_from": resolvedFrom,
			"message":       execErrMsg,
		})
		return
	}

	summary := EnrichHopsWithGeo(ctx, h.geo, hops, targetIP, lang)

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"available":     true,
		"tool":          tool,
		"engine_used":   engineUsed,
		"proto":         proto,
		"port":          port,
		"target_ip":     targetIP,
		"resolved_from": resolvedFrom,
		"hops":          hops,
		"summary":       summary,
		"raw":           rawOutput,
	})
}

func (h *MTRHandler) runMTR(ctx context.Context, targetIP, proto string, port, cycles int) ([]TraceHop, string, string, string) {
	mtrPath, err := exec.LookPath("mtr")
	if err != nil {
		return nil, "", "", "服务器未安装 mtr 工具（Linux 请安装 mtr-tiny 或 mtr，macOS 可用 brew install mtr）。"
	}

	args := []string{"-n", "-r", "-c", strconv.Itoa(cycles), "-j"}
	if parsed := net.ParseIP(targetIP); parsed != nil {
		if parsed.To4() != nil {
			args = append(args, "-4")
		} else {
			args = append(args, "-6")
		}
	}
	switch proto {
	case "tcp":
		args = append(args, "-T", "-P", strconv.Itoa(port))
	case "udp":
		args = append(args, "-u")
	}
	args = append(args, targetIP)

	cmd := exec.CommandContext(ctx, mtrPath, args...)
	out, err := cmd.CombinedOutput()
	outStr := strings.TrimSpace(string(out))
	if err != nil {
		if strings.Contains(strings.ToLower(outStr), "permission") || strings.Contains(strings.ToLower(outStr), "not permitted") {
			return nil, "", outStr, "MTR 权限不足（TCP 模式需要 CAP_NET_RAW / root 或 setuid mtr-packet）：" + outStr
		}
		return nil, "", outStr, "MTR 执行失败: " + outStr
	}

	hops, parseErr := ParseMTRJSON(out)
	if parseErr != nil {
		return nil, "", outStr, "MTR 输出解析失败: " + parseErr.Error()
	}
	return hops, "mtr", "", ""
}

func (h *MTRHandler) runTracerouteWithFallback(ctx context.Context, targetIP, proto string, port int) ([]TraceHop, string, string, string) {
	trPath, err := exec.LookPath("traceroute")
	if err == nil {
		args := []string{"-n", "-w", "2", "-q", "2", "-m", "28"}
		if parsed := net.ParseIP(targetIP); parsed != nil && parsed.To4() == nil {
			if tr6Path, err6 := exec.LookPath("traceroute6"); err6 == nil && runtime.GOOS == "darwin" {
				trPath = tr6Path
			} else {
				args = append(args, "-6")
			}
		}
		switch proto {
		case "icmp":
			args = append(args, "-I")
		case "tcp":
			if runtime.GOOS == "darwin" {
				args = append(args, "-P", "tcp", "-p", strconv.Itoa(port))
			} else {
				args = append(args, "-T", "-p", strconv.Itoa(port))
			}
		}
		args = append(args, targetIP)

		cmd := exec.CommandContext(ctx, trPath, args...)
		out, runErr := cmd.CombinedOutput()
		outStr := string(out)
		if runErr == nil {
			hops := ParseTracerouteText(outStr)
			if len(hops) > 0 {
				return hops, "traceroute", outStr, ""
			}
		}
	}

	// Fallback to mtr (-c 2 -j) when traceroute is absent or lacks TCP raw-socket capability
	hops, _, rawOut, mtrErr := h.runMTR(ctx, targetIP, proto, port, 2)
	if mtrErr == "" {
		return hops, "mtr_fallback", rawOut, ""
	}
	if err != nil {
		return nil, "", "", "服务器未安装 traceroute 工具，且 mtr 降级执行失败: " + mtrErr
	}
	return nil, "", "", "Traceroute 执行失败: " + mtrErr
}

func writeTraceError(w http.ResponseWriter, code, target, message string) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":        false,
		"available": false,
		"error":     code,
		"target_ip": target,
		"message":   message,
	})
}
