package handler

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"sun-looking-glass/internal/geoip"
)

var hostnamePattern = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)

type TraceHop struct {
	Hop      int                   `json:"hop"`
	Host     string                `json:"host"`
	IPs      []string              `json:"ips,omitempty"`
	Timeout  bool                  `json:"timeout"`
	Loss     float64               `json:"loss"`
	Sent     int                   `json:"sent"`
	Last     float64               `json:"last"`
	Avg      float64               `json:"avg"`
	Best     float64               `json:"best"`
	Worst    float64               `json:"worst"`
	StDev    float64               `json:"stdev"`
	Probes   []float64             `json:"probes,omitempty"`
	Geo      *geoip.Info           `json:"geo,omitempty"`
	ExtraGeo map[string]geoip.Info `json:"extra_geo,omitempty"`
}

type CountryStep struct {
	CountryCode string `json:"country_code"`
	Country     string `json:"country"`
}

type RouteSummary struct {
	TotalHops     int                   `json:"total_hops"`
	Reached       bool                  `json:"reached"`
	EndAvgMs      float64               `json:"end_avg_ms"`
	CountryPath   []CountryStep         `json:"country_path,omitempty"`
	Carriers      []string              `json:"carriers,omitempty"`
	RouteLine     *geoip.RouteLineInfo  `json:"route_line,omitempty"`
	DetectedLines []geoip.RouteLineInfo `json:"detected_lines,omitempty"`
}

// ResolvePublicTarget validates an explicit IP or hostname and ensures it resolves strictly to a public unicast IP.
func ResolvePublicTarget(ctx context.Context, rawTarget, clientIP string, allowCustom bool) (targetIP string, resolvedFrom string, errCode string, errMsg string) {
	trimmed := strings.TrimSpace(rawTarget)
	if trimmed == "" || strings.EqualFold(trimmed, "self") || strings.EqualFold(trimmed, "me") {
		parsed := net.ParseIP(clientIP)
		if !geoip.IsPublicIP(parsed) {
			return "", "", "private_client_ip", "检测到内网/回环 IP（" + clientIP + "），本地环境无法回程追踪您的本机 IP；您可以直接输入任意公网 IP（如 1.1.1.1）测试 MTR / Traceroute。"
		}
		return parsed.String(), "", "", ""
	}

	if !allowCustom {
		return "", "", "custom_target_disabled", "管理员已关闭自定义目标追踪，仅允许回程追踪访客自身 IP。"
	}

	if len(trimmed) > 253 || strings.HasPrefix(trimmed, "-") || strings.ContainsAny(trimmed, " \t\r\n/\\;|&$`'\"") {
		return "", "", "invalid_target", "目标 IP 或域名格式不合法。"
	}

	if parsed := net.ParseIP(trimmed); parsed != nil {
		if !geoip.IsPublicIP(parsed) {
			return "", "", "private_target_forbidden", "安全策略禁止追踪内网、回环或保留地址（" + parsed.String() + "）。"
		}
		return parsed.String(), "", "", ""
	}

	if !hostnamePattern.MatchString(trimmed) {
		return "", "", "invalid_target", "请输入合法的公网 IPv4 / IPv6 地址或域名。"
	}

	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupIPAddr(lookupCtx, trimmed)
	if err != nil || len(addrs) == 0 {
		return "", "", "dns_resolve_failed", "域名解析失败: " + trimmed
	}

	for _, addr := range addrs {
		if geoip.IsPublicIP(addr.IP) {
			return addr.IP.String(), trimmed, "", ""
		}
	}
	return "", "", "private_target_forbidden", "域名解析结果均为内网或保留地址，已被安全策略拦截。"
}

type mtrJSONReport struct {
	Report struct {
		Hubs []struct {
			Count int     `json:"count"`
			Host  string  `json:"host"`
			Loss  float64 `json:"Loss%"`
			Snt   int     `json:"Snt"`
			Last  float64 `json:"Last"`
			Avg   float64 `json:"Avg"`
			Best  float64 `json:"Best"`
			Wrst  float64 `json:"Wrst"`
			StDev float64 `json:"StDev"`
		} `json:"hubs"`
	} `json:"report"`
}

// ParseMTRJSON converts `mtr -j` output into normalized TraceHop entries.
func ParseMTRJSON(raw []byte) ([]TraceHop, error) {
	var parsed mtrJSONReport
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Report.Hubs) == 0 {
		return nil, fmt.Errorf("empty mtr hubs")
	}

	hops := make([]TraceHop, 0, len(parsed.Report.Hubs))
	byHop := make(map[int]int)

	for _, hub := range parsed.Report.Hubs {
		host := strings.TrimSpace(hub.Host)
		isTimeout := host == "" || host == "???"
		if idx, exists := byHop[hub.Count]; exists && !isTimeout {
			// ECMP multiple paths reported on same hop number
			if !containsString(hops[idx].IPs, host) {
				hops[idx].IPs = append(hops[idx].IPs, host)
			}
			continue
		}

		hop := TraceHop{
			Hop:     hub.Count,
			Host:    host,
			Timeout: isTimeout,
			Loss:    round1(hub.Loss),
			Sent:    hub.Snt,
			Last:    round2(hub.Last),
			Avg:     round2(hub.Avg),
			Best:    round2(hub.Best),
			Worst:   round2(hub.Wrst),
			StDev:   round2(hub.StDev),
		}
		if !isTimeout {
			hop.IPs = []string{host}
		} else {
			hop.Host = "*"
			hop.Loss = 100
		}
		byHop[hub.Count] = len(hops)
		hops = append(hops, hop)
	}
	return hops, nil
}

// ParseTracerouteText parses standard Linux/macOS `traceroute -n` output into normalized TraceHops.
func ParseTracerouteText(raw string) []TraceHop {
	lines := strings.Split(raw, "\n")
	var hops []TraceHop
	var current *TraceHop
	probeCounts := make(map[int]int)

	flush := func() {
		if current == nil {
			return
		}
		totalProbes := probeCounts[current.Hop]
		if totalProbes == 0 {
			totalProbes = len(current.Probes)
		}
		current.Sent = totalProbes
		if len(current.Probes) == 0 {
			current.Timeout = true
			current.Host = "*"
			current.Loss = 100
		} else {
			current.Timeout = false
			if len(current.IPs) > 0 {
				current.Host = current.IPs[0]
			}
			lost := max(0, totalProbes-len(current.Probes))
			if totalProbes > 0 {
				current.Loss = round1(float64(lost) / float64(totalProbes) * 100)
			}
			current.Last = round2(current.Probes[len(current.Probes)-1])
			sum, best, worst := 0.0, current.Probes[0], current.Probes[0]
			for _, v := range current.Probes {
				sum += v
				if v < best {
					best = v
				}
				if v > worst {
					worst = v
				}
			}
			avg := sum / float64(len(current.Probes))
			var sq float64
			for _, v := range current.Probes {
				d := v - avg
				sq += d * d
			}
			current.Avg = round2(avg)
			current.Best = round2(best)
			current.Worst = round2(worst)
			current.StDev = round2(math.Sqrt(sq / float64(len(current.Probes))))
		}
		hops = append(hops, *current)
		current = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(strings.ToLower(trimmed), "traceroute to") {
			continue
		}

		fields := strings.Fields(trimmed)
		if len(fields) == 0 {
			continue
		}

		if hopNum, err := strconv.Atoi(fields[0]); err == nil && hopNum > 0 && hopNum <= 64 {
			flush()
			current = &TraceHop{Hop: hopNum}
			fields = fields[1:]
		} else if current == nil {
			continue
		}

		for i := 0; i < len(fields); i++ {
			tok := fields[i]
			if tok == "*" {
				probeCounts[current.Hop]++
				continue
			}
			// Strip optional trailing punctuation/ICMP flags on IP tokens
			cleanTok := strings.Trim(tok, "(),")
			if ip := net.ParseIP(cleanTok); ip != nil {
				ipStr := ip.String()
				if !containsString(current.IPs, ipStr) {
					current.IPs = append(current.IPs, ipStr)
				}
				continue
			}
			if val, err := strconv.ParseFloat(tok, 64); err == nil {
				// Look ahead for "ms"
				if i+1 < len(fields) && strings.HasPrefix(strings.ToLower(fields[i+1]), "ms") {
					current.Probes = append(current.Probes, val)
					probeCounts[current.Hop]++
					i++
				}
			}
		}
	}
	flush()
	return hops
}

// EnrichHopsWithGeo populates GeoIP/ASN/Carrier metadata on all hops and computes a RouteSummary.
func EnrichHopsWithGeo(ctx context.Context, resolver *geoip.Resolver, hops []TraceHop, targetIP, lang string) RouteSummary {
	var ips []string
	for _, h := range hops {
		for _, ip := range h.IPs {
			ips = append(ips, ip)
		}
	}

	var geoMap map[string]geoip.Info
	if resolver != nil && len(ips) > 0 {
		geoMap = resolver.BatchLookup(ctx, ips, lang)
	}

	summary := RouteSummary{
		TotalHops: len(hops),
	}
	seenCarrier := make(map[string]struct{})
	lastCountry := ""

	for i := range hops {
		if hops[i].Timeout || len(hops[i].IPs) == 0 {
			continue
		}
		primaryIP := hops[i].IPs[0]
		if info, ok := geoMap[primaryIP]; ok {
			copyInfo := info
			hops[i].Geo = &copyInfo

			if !info.IsPrivate && info.Country != "" {
				stepKey := info.CountryCode + ":" + info.Country
				if stepKey != lastCountry {
					summary.CountryPath = append(summary.CountryPath, CountryStep{
						CountryCode: info.CountryCode,
						Country:     info.Country,
					})
					lastCountry = stepKey
				}
			}
			if info.CarrierTag != "" {
				if _, exists := seenCarrier[info.CarrierTag]; !exists {
					seenCarrier[info.CarrierTag] = struct{}{}
					summary.Carriers = append(summary.Carriers, info.CarrierTag)
				}
			}
		}

		if len(hops[i].IPs) > 1 {
			hops[i].ExtraGeo = make(map[string]geoip.Info)
			for _, extraIP := range hops[i].IPs[1:] {
				if info, ok := geoMap[extraIP]; ok {
					hops[i].ExtraGeo[extraIP] = info
				}
			}
		}

		if containsString(hops[i].IPs, targetIP) {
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

	classifyInputs := make([]geoip.RouteHopInput, 0, len(hops))
	for _, h := range hops {
		if h.Timeout || len(h.IPs) == 0 {
			continue
		}
		input := geoip.RouteHopInput{
			Hop: h.Hop,
			IP:  h.IPs[0],
		}
		if h.Geo != nil {
			input.ASN = h.Geo.ASN
			input.CarrierTag = h.Geo.CarrierTag
			input.IsPrivate = h.Geo.IsPrivate
		}
		classifyInputs = append(classifyInputs, input)
	}
	summary.RouteLine, summary.DetectedLines = geoip.ClassifyRoute(classifyInputs, lang)

	return summary
}

// MTRRawAggregator incrementally ingests `mtr -n -l` raw output lines into live TraceHops.
type MTRRawAggregator struct {
	hopsByIdx map[int]*TraceHop
	maxHopIdx int
	targetIP  string
}

func NewMTRRawAggregator(targetIP string) *MTRRawAggregator {
	return &MTRRawAggregator{
		hopsByIdx: make(map[int]*TraceHop),
		maxHopIdx: -1,
		targetIP:  targetIP,
	}
}

// IngestLine parses one `mtr -l` line (`h`, `p`, `x`, `d`).
// Returns (newlyDiscoveredIP, changed).
func (a *MTRRawAggregator) IngestLine(line string) (string, bool) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 3 {
		return "", false
	}
	kind := fields[0]
	idx, err := strconv.Atoi(fields[1])
	if err != nil || idx < 0 || idx > 64 {
		return "", false
	}

	hop := a.hopsByIdx[idx]
	if hop == nil {
		hop = &TraceHop{
			Hop:     idx + 1,
			Host:    "*",
			Timeout: true,
		}
		a.hopsByIdx[idx] = hop
	}
	if idx > a.maxHopIdx {
		a.maxHopIdx = idx
	}

	switch kind {
	case "h":
		ipStr := strings.TrimSpace(fields[2])
		if ip := net.ParseIP(ipStr); ip != nil {
			ipStr = ip.String()
		} else if ipStr == "" || ipStr == "???" {
			return "", false
		}
		newIP := ""
		if !containsString(hop.IPs, ipStr) {
			hop.IPs = append(hop.IPs, ipStr)
			newIP = ipStr
		}
		if hop.Timeout || hop.Host == "*" {
			hop.Host = ipStr
			hop.Timeout = false
		}
		return newIP, true

	case "x":
		hop.Sent++
		recomputeHopMetrics(hop)
		return "", true

	case "p":
		us, err := strconv.ParseFloat(fields[2], 64)
		if err != nil || us < 0 {
			return "", false
		}
		rttMs := round2(us / 1000.0)
		hop.Probes = append(hop.Probes, rttMs)
		if hop.Sent < len(hop.Probes) {
			hop.Sent = len(hop.Probes)
		}
		recomputeHopMetrics(hop)
		return "", true
	}
	return "", false
}

// Snapshot returns an ordered slice of hops up to the highest active hop (or targetIP if reached).
func (a *MTRRawAggregator) Snapshot() []TraceHop {
	if a.maxHopIdx < 0 {
		return nil
	}
	limitIdx := a.maxHopIdx
	// Trim trailing silent hops past a reached target if any
	for idx := 0; idx <= a.maxHopIdx; idx++ {
		if h := a.hopsByIdx[idx]; h != nil && containsString(h.IPs, a.targetIP) {
			limitIdx = idx
			break
		}
	}

	out := make([]TraceHop, 0, limitIdx+1)
	for idx := 0; idx <= limitIdx; idx++ {
		if h := a.hopsByIdx[idx]; h != nil {
			cp := *h
			cp.IPs = append([]string(nil), h.IPs...)
			cp.Probes = append([]float64(nil), h.Probes...)
			out = append(out, cp)
		} else {
			out = append(out, TraceHop{
				Hop:     idx + 1,
				Host:    "*",
				Timeout: true,
				Loss:    100,
			})
		}
	}
	return out
}

func recomputeHopMetrics(h *TraceHop) {
	if len(h.Probes) == 0 {
		if h.Sent > 0 {
			h.Loss = 100
		}
		return
	}
	h.Timeout = false
	if h.Sent < len(h.Probes) {
		h.Sent = len(h.Probes)
	}
	lost := max(0, h.Sent-len(h.Probes))
	h.Loss = round1(float64(lost) / float64(h.Sent) * 100)
	h.Last = round2(h.Probes[len(h.Probes)-1])

	sum, best, worst := 0.0, h.Probes[0], h.Probes[0]
	for _, v := range h.Probes {
		sum += v
		if v < best {
			best = v
		}
		if v > worst {
			worst = v
		}
	}
	avg := sum / float64(len(h.Probes))
	var sq float64
	for _, v := range h.Probes {
		d := v - avg
		sq += d * d
	}
	h.Avg = round2(avg)
	h.Best = round2(best)
	h.Worst = round2(worst)
	h.StDev = round2(math.Sqrt(sq / float64(len(h.Probes))))
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
