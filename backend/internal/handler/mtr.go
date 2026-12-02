package handler

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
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

type traceParams struct {
	clientIP     string
	tool         string
	proto        string
	port         int
	cycles       int
	lang         string
	targetIP     string
	resolvedFrom string
}

func NewMTRHandler(cfg *config.Config, guard *middleware.Guard, geo *geoip.Resolver) *MTRHandler {
	return &MTRHandler{
		cfg:   cfg,
		guard: guard,
		geo:   geo,
		sem:   make(chan struct{}, 2), // 最多允许 2 个并发路由诊断进程
	}
}

func (h *MTRHandler) parseAndAdmit(w http.ResponseWriter, r *http.Request) (traceParams, bool) {
	clientIP, _, ok := h.guard.CheckAccess(w, r, false)
	if !ok {
		return traceParams{}, false
	}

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
		p, err := strconv.Atoi(rawPort)
		if err != nil || p < 1 || p > 65535 {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			writeTraceError(w, "invalid_port", "", "端口号必须在 1 ~ 65535 之间。")
			return traceParams{}, false
		}
		port = p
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
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if errCode == "invalid_target" || errCode == "private_target_forbidden" || errCode == "custom_target_disabled" {
			w.WriteHeader(http.StatusBadRequest)
		} else if errCode != "private_client_ip" {
			w.WriteHeader(http.StatusBadRequest)
		}
		writeTraceError(w, errCode, rawTarget, errMsg)
		return traceParams{}, false
	}

	if !h.guard.AllowMTR(clientIP) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		writeTraceError(w, "rate_limited", targetIP, "您本小时的路由诊断次数已达上限，请稍后再试。")
		return traceParams{}, false
	}

	return traceParams{
		clientIP:     clientIP,
		tool:         tool,
		proto:        proto,
		port:         port,
		cycles:       cycles,
		lang:         lang,
		targetIP:     targetIP,
		resolvedFrom: resolvedFrom,
	}, true
}

// HandleMTR keeps backward compatibility for GET /api/mtr.
func (h *MTRHandler) HandleMTR(w http.ResponseWriter, r *http.Request) {
	h.HandleTrace(w, r)
}

// HandleTrace serves synchronous JSON GET /api/trace.
func (h *MTRHandler) HandleTrace(w http.ResponseWriter, r *http.Request) {
	params, ok := h.parseAndAdmit(w, r)
	if !ok {
		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")

	select {
	case h.sem <- struct{}{}:
		defer func() { <-h.sem }()
	case <-time.After(3 * time.Second):
		w.WriteHeader(http.StatusTooManyRequests)
		writeTraceError(w, "queue_busy", params.targetIP, "当前路由诊断队列繁忙，请几秒后重试。")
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

	if params.tool == "traceroute" {
		hops, engineUsed, rawOutput, execErrMsg = h.runTracerouteWithFallback(ctx, params.targetIP, params.proto, params.port)
	} else {
		hops, engineUsed, rawOutput, execErrMsg = h.runMTR(ctx, params.targetIP, params.proto, params.port, params.cycles)
	}

	if execErrMsg != "" {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":            false,
			"available":     false,
			"tool":          params.tool,
			"proto":         params.proto,
			"port":          params.port,
			"target_ip":     params.targetIP,
			"resolved_from": params.resolvedFrom,
			"message":       execErrMsg,
		})
		return
	}

	summary := EnrichHopsWithGeo(ctx, h.geo, hops, params.targetIP, params.lang)

	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":            true,
		"available":     true,
		"tool":          params.tool,
		"engine_used":   engineUsed,
		"proto":         params.proto,
		"port":          params.port,
		"target_ip":     params.targetIP,
		"resolved_from": params.resolvedFrom,
		"hops":          hops,
		"summary":       summary,
		"raw":           rawOutput,
	})
}

// HandleTraceStream serves real-time hop-by-hop SSE telemetry via GET /api/trace/stream.
func (h *MTRHandler) HandleTraceStream(w http.ResponseWriter, r *http.Request) {
	params, ok := h.parseAndAdmit(w, r)
	if !ok {
		return
	}

	flusher, canFlush := w.(http.Flusher)
	if !canFlush {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	select {
	case h.sem <- struct{}{}:
		defer func() { <-h.sem }()
	case <-time.After(3 * time.Second):
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		writeTraceError(w, "queue_busy", params.targetIP, "当前路由诊断队列繁忙，请几秒后重试。")
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	sendSSE := func(event string, payload any) bool {
		b, err := json.Marshal(payload)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, b); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	if !sendSSE("start", map[string]any{
		"ok":            true,
		"tool":          params.tool,
		"proto":         params.proto,
		"port":          params.port,
		"cycles":        params.cycles,
		"target_ip":     params.targetIP,
		"resolved_from": params.resolvedFrom,
	}) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()

	// Session-local GeoIP cache + async background resolver so packet streaming never stalls
	var (
		geoMu     sync.RWMutex
		localGeo  = make(map[string]geoip.Info)
		seenGeoIP = make(map[string]struct{})
		geoWG     sync.WaitGroup
		geoNotify = make(chan struct{}, 32)
	)

	requestAsyncGeo := func(ipStr string) {
		if h.geo == nil || ipStr == "" || ipStr == "*" {
			return
		}
		geoMu.Lock()
		if _, seen := seenGeoIP[ipStr]; seen {
			geoMu.Unlock()
			return
		}
		seenGeoIP[ipStr] = struct{}{}
		geoMu.Unlock()

		// Instant local lookup first (24h cache / private / builtin backbone)
		if info, ok := h.geo.QuickLookup(ipStr, params.lang); ok {
			geoMu.Lock()
			localGeo[ipStr] = info
			geoMu.Unlock()
			if info.IsPrivate || info.Source == "cache" {
				return
			}
		}

		geoWG.Add(1)
		go func(ip string) {
			defer geoWG.Done()
			resMap := h.geo.BatchLookup(ctx, []string{ip}, params.lang)
			if info, ok := resMap[ip]; ok {
				geoMu.Lock()
				localGeo[ip] = info
				geoMu.Unlock()
				select {
				case geoNotify <- struct{}{}:
				default:
				}
			}
		}(ipStr)
	}

	attachLocalGeoAndSummarize := func(hops []TraceHop) RouteSummary {
		geoMu.RLock()
		defer geoMu.RUnlock()

		summary := RouteSummary{TotalHops: len(hops)}
		seenCarrier := make(map[string]struct{})
		lastCountry := ""
		classifyInputs := make([]geoip.RouteHopInput, 0, len(hops))

		for i := range hops {
			if hops[i].Timeout || len(hops[i].IPs) == 0 {
				continue
			}
			primaryIP := hops[i].IPs[0]
			if info, ok := localGeo[primaryIP]; ok {
				cp := info
				hops[i].Geo = &cp
				if !info.IsPrivate && info.Country != "" {
					key := info.CountryCode + ":" + info.Country
					if key != lastCountry {
						summary.CountryPath = append(summary.CountryPath, CountryStep{
							CountryCode: info.CountryCode,
							Country:     info.Country,
						})
						lastCountry = key
					}
				}
				if info.CarrierTag != "" {
					if _, ex := seenCarrier[info.CarrierTag]; !ex {
						seenCarrier[info.CarrierTag] = struct{}{}
						summary.Carriers = append(summary.Carriers, info.CarrierTag)
					}
				}
				classifyInputs = append(classifyInputs, geoip.RouteHopInput{
					Hop:        hops[i].Hop,
					IP:         primaryIP,
					ASN:        info.ASN,
					CarrierTag: info.CarrierTag,
					IsPrivate:  info.IsPrivate,
				})
			} else {
				classifyInputs = append(classifyInputs, geoip.RouteHopInput{
					Hop: hops[i].Hop,
					IP:  primaryIP,
				})
			}

			if len(hops[i].IPs) > 1 {
				hops[i].ExtraGeo = make(map[string]geoip.Info)
				for _, extra := range hops[i].IPs[1:] {
					if info, ok := localGeo[extra]; ok {
						hops[i].ExtraGeo[extra] = info
					}
				}
			}
			if containsString(hops[i].IPs, params.targetIP) {
				summary.Reached = true
				summary.EndAvgMs = hops[i].Avg
			}
		}

		if !summary.Reached {
			for i := len(hops) - 1; i >= 0; i-- {
				if !hops[i].Timeout && hops[i].Avg > 0 {
					summary.EndAvgMs = hops[i].Avg
					break
				}
			}
		}
		summary.RouteLine, summary.DetectedLines = geoip.ClassifyRoute(classifyInputs, params.lang)
		return summary
	}

	var (
		finalHops  []TraceHop
		engineUsed string
		streamErr  string
	)

	if params.tool == "traceroute" {
		finalHops, engineUsed, streamErr = h.streamTraceroute(ctx, params, requestAsyncGeo, attachLocalGeoAndSummarize, sendSSE, geoNotify)
		if streamErr != "" {
			// Seamless fallback to streaming MTR (-c 2) when traceroute is missing or unprivileged
			finalHops, engineUsed, streamErr = h.streamMTRRaw(ctx, traceParams{
				clientIP: params.clientIP,
				tool:     "mtr",
				proto:    params.proto,
				port:     params.port,
				cycles:   2,
				lang:     params.lang,
				targetIP: params.targetIP,
			}, "mtr_fallback", requestAsyncGeo, attachLocalGeoAndSummarize, sendSSE, geoNotify)
		}
	} else {
		finalHops, engineUsed, streamErr = h.streamMTRRaw(ctx, params, "mtr", requestAsyncGeo, attachLocalGeoAndSummarize, sendSSE, geoNotify)
		if streamErr != "" && len(finalHops) == 0 {
			// Final fallback to buffered mtr -j if raw mode unsupported
			hops, used, _, jErr := h.runMTR(ctx, params.targetIP, params.proto, params.port, params.cycles)
			if jErr == "" {
				finalHops = hops
				engineUsed = used
				streamErr = ""
			}
		}
	}

	if streamErr != "" && len(finalHops) == 0 {
		_ = sendSSE("trace_error", map[string]any{
			"ok":      false,
			"message": streamErr,
		})
		return
	}

	// Wait briefly for remaining GeoIP lookups before sending final authoritative snapshot
	waitDone := make(chan struct{})
	go func() {
		geoWG.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(1800 * time.Millisecond):
	}

	summary := EnrichHopsWithGeo(ctx, h.geo, finalHops, params.targetIP, params.lang)
	_ = sendSSE("done", map[string]any{
		"ok":            true,
		"available":     true,
		"tool":          params.tool,
		"engine_used":   engineUsed,
		"proto":         params.proto,
		"port":          params.port,
		"target_ip":     params.targetIP,
		"resolved_from": params.resolvedFrom,
		"hops":          finalHops,
		"summary":       summary,
	})
}

func wrapWithStdbuf(bin string, args []string) *exec.Cmd {
	if stdbufPath, err := exec.LookPath("stdbuf"); err == nil {
		full := append([]string{"-oL", bin}, args...)
		return exec.Command(stdbufPath, full...)
	}
	return exec.Command(bin, args...)
}

func (h *MTRHandler) streamMTRRaw(
	ctx context.Context,
	params traceParams,
	engineTag string,
	requestGeo func(string),
	summarize func([]TraceHop) RouteSummary,
	sendSSE func(string, any) bool,
	geoNotify <-chan struct{},
) ([]TraceHop, string, string) {
	mtrPath, err := exec.LookPath("mtr")
	if err != nil {
		return nil, "", "服务器未安装 mtr 工具（Linux 请安装 mtr-tiny 或 mtr，macOS 可用 brew install mtr）。"
	}

	args := buildMTRArgs(params.targetIP, params.proto, params.port, params.cycles, false)
	cmd := wrapWithStdbuf(mtrPath, args)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err.Error()
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, "", err.Error()
	}

	lineCh := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lineCh <- scanner.Text()
		}
		close(lineCh)
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	agg := NewMTRRawAggregator(params.targetIP)
	dirty := false
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()

	emitUpdate := func() bool {
		hops := agg.Snapshot()
		if len(hops) == 0 {
			return true
		}
		summary := summarize(hops)
		dirty = false
		return sendSSE("hop_update", map[string]any{
			"engine_used": engineTag,
			"hops":        hops,
			"summary":     summary,
		})
	}

loop:
	for {
		select {
		case <-ctx.Done():
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			return nil, engineTag, "追踪已取消或超时"

		case line, open := <-lineCh:
			if !open {
				break loop
			}
			newIP, changed := agg.IngestLine(line)
			if newIP != "" {
				requestGeo(newIP)
				// Immediately surface newly discovered hops
				if !emitUpdate() {
					return nil, engineTag, ""
				}
			} else if changed {
				dirty = true
			}

		case <-geoNotify:
			if len(agg.Snapshot()) > 0 {
				if !emitUpdate() {
					return nil, engineTag, ""
				}
			}

		case <-ticker.C:
			if dirty {
				if !emitUpdate() {
					return nil, engineTag, ""
				}
			}
		}
	}

	runErr := <-waitCh
	hops := agg.Snapshot()
	if runErr != nil && len(hops) == 0 {
		errText := strings.TrimSpace(stderrBuf.String())
		if strings.Contains(strings.ToLower(errText), "permission") || strings.Contains(strings.ToLower(errText), "not permitted") {
			return nil, engineTag, "MTR 权限不足（TCP 模式需要 CAP_NET_RAW / root 或 setuid mtr-packet）：" + errText
		}
		if errText == "" {
			errText = runErr.Error()
		}
		return nil, engineTag, "MTR 执行失败: " + errText
	}
	return hops, engineTag, ""
}

func (h *MTRHandler) streamTraceroute(
	ctx context.Context,
	params traceParams,
	requestGeo func(string),
	summarize func([]TraceHop) RouteSummary,
	sendSSE func(string, any) bool,
	geoNotify <-chan struct{},
) ([]TraceHop, string, string) {
	trPath, args, err := buildTracerouteCmd(params.targetIP, params.proto, params.port)
	if err != nil {
		return nil, "", err.Error()
	}

	cmd := wrapWithStdbuf(trPath, args)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, "", err.Error()
	}
	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return nil, "", err.Error()
	}

	lineCh := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			lineCh <- scanner.Text()
		}
		close(lineCh)
	}()

	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	var rawAcc strings.Builder
	var lastHops []TraceHop

	emitCurrent := func() bool {
		if len(lastHops) == 0 {
			return true
		}
		cp := make([]TraceHop, len(lastHops))
		copy(cp, lastHops)
		summary := summarize(cp)
		return sendSSE("hop_update", map[string]any{
			"engine_used": "traceroute",
			"hops":        cp,
			"summary":     summary,
		})
	}

loop:
	for {
		select {
		case <-ctx.Done():
			if cmd.Process != nil {
				_ = cmd.Process.Kill()
			}
			return nil, "traceroute", "追踪已取消或超时"

		case line, open := <-lineCh:
			if !open {
				break loop
			}
			rawAcc.WriteString(line)
			rawAcc.WriteByte('\n')
			parsed := ParseTracerouteText(rawAcc.String())
			if len(parsed) > 0 {
				for _, hop := range parsed {
					for _, ip := range hop.IPs {
						requestGeo(ip)
					}
				}
				lastHops = parsed
				if !emitCurrent() {
					return nil, "traceroute", ""
				}
			}

		case <-geoNotify:
			if !emitCurrent() {
				return nil, "traceroute", ""
			}
		}
	}

	runErr := <-waitCh
	if runErr != nil && len(lastHops) == 0 {
		return nil, "traceroute", strings.TrimSpace(stderrBuf.String())
	}
	if len(lastHops) == 0 {
		return nil, "traceroute", "traceroute returned empty output"
	}
	return lastHops, "traceroute", ""
}

func buildMTRArgs(targetIP, proto string, port, cycles int, jsonReport bool) []string {
	var args []string
	if jsonReport {
		args = []string{"-n", "-r", "-c", strconv.Itoa(cycles), "-j"}
	} else {
		args = []string{"-n", "-l", "-c", strconv.Itoa(cycles)}
	}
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
	return append(args, targetIP)
}

func buildTracerouteCmd(targetIP, proto string, port int) (string, []string, error) {
	trPath, err := exec.LookPath("traceroute")
	if err != nil {
		return "", nil, err
	}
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
	return trPath, args, nil
}

func (h *MTRHandler) runMTR(ctx context.Context, targetIP, proto string, port, cycles int) ([]TraceHop, string, string, string) {
	mtrPath, err := exec.LookPath("mtr")
	if err != nil {
		return nil, "", "", "服务器未安装 mtr 工具（Linux 请安装 mtr-tiny 或 mtr，macOS 可用 brew install mtr）。"
	}

	args := buildMTRArgs(targetIP, proto, port, cycles, true)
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
	trPath, args, err := buildTracerouteCmd(targetIP, proto, port)
	if err == nil {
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
