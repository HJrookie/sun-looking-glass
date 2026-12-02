package geoip

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	cacheTTL     = 24 * time.Hour
	maxCacheSize = 10000
	batchTimeout = 2500 * time.Millisecond
)

// Info describes geolocation, ASN, and backbone carrier metadata for a hop IP.
type Info struct {
	IP          string `json:"ip"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Region      string `json:"region,omitempty"`
	City        string `json:"city,omitempty"`
	ISP         string `json:"isp,omitempty"`
	Org         string `json:"org,omitempty"`
	ASN         string `json:"asn,omitempty"`
	CarrierTag  string `json:"carrier_tag,omitempty"`
	IsPrivate   bool   `json:"is_private,omitempty"`
	Source      string `json:"source,omitempty"`
}

type cacheEntry struct {
	info      Info
	expiresAt time.Time
}

type prefixRule struct {
	cidr        *net.IPNet
	countryZh   string
	countryEn   string
	countryCode string
	isp         string
	asn         string
	carrierTag  string
}

type Resolver struct {
	enableRemote bool
	httpClient   *http.Client
	mu           sync.RWMutex
	cache        map[string]cacheEntry
	prefixRules  []prefixRule
}

func NewResolver(enableRemote bool) *Resolver {
	return &Resolver{
		enableRemote: enableRemote,
		httpClient: &http.Client{
			Timeout: batchTimeout,
		},
		cache:       make(map[string]cacheEntry),
		prefixRules: buildPrefixRules(),
	}
}

func buildPrefixRules() []prefixRule {
	specs := []struct {
		cidr        string
		countryZh   string
		countryEn   string
		countryCode string
		isp         string
		asn         string
		carrierTag  string
	}{
		{"59.43.0.0/16", "中国", "China", "CN", "China Telecom CN2", "AS4809", "电信 CN2"},
		{"202.97.0.0/16", "中国", "China", "CN", "China Telecom Backbone", "AS4134", "电信 163"},
		{"219.158.0.0/16", "中国", "China", "CN", "China Unicom Backbone", "AS4837", "联通 4837"},
		{"218.105.0.0/16", "中国", "China", "CN", "China Unicom A-Net", "AS9929", "联通 9929"},
		{"210.51.0.0/16", "中国", "China", "CN", "China Unicom A-Net", "AS9929", "联通 9929"},
		{"221.183.0.0/16", "中国", "China", "CN", "China Mobile International", "AS58453", "移动 CMI"},
		{"223.120.0.0/16", "中国", "China", "CN", "China Mobile International", "AS58453", "移动 CMI"},
		{"221.176.0.0/16", "中国", "China", "CN", "China Mobile", "AS9808", "移动 CMNET"},
		{"129.250.0.0/16", "日本 / 全球", "Global", "JP", "NTT Communications", "AS2914", "NTT"},
		{"154.54.0.0/16", "美国 / 全球", "Global", "US", "Cogent Communications", "AS174", "Cogent"},
		{"62.115.0.0/16", "欧洲 / 全球", "Global", "SE", "Arelion (Telia)", "AS1299", "Arelion"},
		{"1.1.1.0/24", "美国 / 任播", "Anycast", "US", "Cloudflare", "AS13335", "Cloudflare"},
		{"1.0.0.0/24", "美国 / 任播", "Anycast", "US", "Cloudflare", "AS13335", "Cloudflare"},
		{"8.8.8.0/24", "美国 / 任播", "Anycast", "US", "Google DNS", "AS15169", "Google"},
		{"8.8.4.0/24", "美国 / 任播", "Anycast", "US", "Google DNS", "AS15169", "Google"},
		{"223.5.5.0/24", "中国", "China", "CN", "Alibaba Cloud DNS", "AS37963", "阿里云"},
		{"2400:3200::/32", "中国", "China", "CN", "Alibaba Cloud", "AS37963", "阿里云"},
		{"2402:4e00::/32", "中国", "China", "CN", "Tencent Cloud", "AS45090", "腾讯云"},
	}

	rules := make([]prefixRule, 0, len(specs))
	for _, s := range specs {
		_, netCIDR, err := net.ParseCIDR(s.cidr)
		if err != nil {
			continue
		}
		rules = append(rules, prefixRule{
			cidr:        netCIDR,
			countryZh:   s.countryZh,
			countryEn:   s.countryEn,
			countryCode: s.countryCode,
			isp:         s.isp,
			asn:         s.asn,
			carrierTag:  s.carrierTag,
		})
	}
	return rules
}

// IsPublicIP returns true only when ip is a routable public unicast IP (excluding private, loopback, CGNAT, link-local, multicast).
func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		// RFC 6598 CGNAT 100.64.0.0/10
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return false
		}
		// 0.0.0.0/8
		if v4[0] == 0 {
			return false
		}
	}
	return true
}

func (r *Resolver) matchBuiltin(ip net.IP, lang string) (Info, bool) {
	if !IsPublicIP(ip) {
		label := "内网 / 保留地址"
		if lang == "en" {
			label = "Private / Reserved"
		}
		return Info{
			IP:        ip.String(),
			Country:   label,
			IsPrivate: true,
			Source:    "private",
		}, true
	}

	for _, rule := range r.prefixRules {
		if rule.cidr.Contains(ip) {
			country := rule.countryZh
			if lang == "en" {
				country = rule.countryEn
			}
			return Info{
				IP:          ip.String(),
				Country:     country,
				CountryCode: rule.countryCode,
				ISP:         rule.isp,
				ASN:         rule.asn,
				CarrierTag:  rule.carrierTag,
				Source:      "builtin",
			}, true
		}
	}
	return Info{IP: ip.String()}, false
}

// DetectCarrierTag infers well-known backbone carrier labels from ASN/ISP/Org strings and IP prefixes.
func DetectCarrierTag(ipStr, asn, isp, org string) string {
	combined := strings.ToUpper(asn + " " + isp + " " + org)
	switch {
	case strings.Contains(combined, "AS4809") || strings.Contains(combined, "CN2") || strings.HasPrefix(ipStr, "59.43."):
		return "电信 CN2"
	case strings.Contains(combined, "AS4134") || strings.Contains(combined, "CHINANET"):
		return "电信 163"
	case strings.Contains(combined, "AS9929"):
		return "联通 9929"
	case strings.Contains(combined, "AS4837") || strings.Contains(combined, "CHINA169"):
		return "联通 4837"
	case strings.Contains(combined, "AS58453") || strings.Contains(combined, "CMI"):
		return "移动 CMI"
	case strings.Contains(combined, "AS9808") || strings.Contains(combined, "CHINA MOBILE"):
		return "移动 CMNET"
	case strings.Contains(combined, "AS4538") || strings.Contains(combined, "CERNET"):
		return "教育网 CERNET"
	case strings.Contains(combined, "AS2914") || strings.Contains(combined, "NTT"):
		return "NTT"
	case strings.Contains(combined, "AS1299") || strings.Contains(combined, "ARELION") || strings.Contains(combined, "TELIA"):
		return "Arelion"
	case strings.Contains(combined, "AS174") || strings.Contains(combined, "COGENT"):
		return "Cogent"
	case strings.Contains(combined, "AS6939") || strings.Contains(combined, "HURRICANE"):
		return "HE.net"
	case strings.Contains(combined, "AS3257") || strings.Contains(combined, "GTT"):
		return "GTT"
	case strings.Contains(combined, "AS3356") || strings.Contains(combined, "LUMEN") || strings.Contains(combined, "LEVEL3"):
		return "Lumen"
	case strings.Contains(combined, "AS13335") || strings.Contains(combined, "CLOUDFLARE"):
		return "Cloudflare"
	case strings.Contains(combined, "AS15169") || strings.Contains(combined, "GOOGLE"):
		return "Google"
	default:
		return ""
	}
}

// BatchLookup resolves country, city, ISP, ASN and carrier tag for a slice of IP strings.
func (r *Resolver) BatchLookup(ctx context.Context, ips []string, lang string) map[string]Info {
	if lang != "en" {
		lang = "zh"
	}
	results := make(map[string]Info, len(ips))
	var toQuery []string
	seen := make(map[string]struct{}, len(ips))

	for _, raw := range ips {
		ipStr := strings.TrimSpace(raw)
		if ipStr == "" {
			continue
		}
		if _, dup := seen[ipStr]; dup {
			continue
		}
		seen[ipStr] = struct{}{}

		parsed := net.ParseIP(ipStr)
		if parsed == nil {
			continue
		}
		normIP := parsed.String()

		if cached, ok := r.getCached(normIP, lang); ok {
			results[ipStr] = cached
			continue
		}

		builtin, matched := r.matchBuiltin(parsed, lang)
		if builtin.IsPrivate {
			results[ipStr] = builtin
			continue
		}
		if matched {
			results[ipStr] = builtin
		}
		if r.enableRemote {
			toQuery = append(toQuery, normIP)
		}
	}

	if len(toQuery) > 0 && r.enableRemote {
		remoteInfos := r.fetchRemoteBatch(ctx, toQuery, lang)
		for ipStr, info := range remoteInfos {
			if info.CarrierTag == "" {
				info.CarrierTag = DetectCarrierTag(ipStr, info.ASN, info.ISP, info.Org)
			}
			// Preserve high-confidence builtin carrier tag for well-known prefixes if remote omits it
			if parsed := net.ParseIP(ipStr); parsed != nil {
				if builtin, ok := r.matchBuiltin(parsed, lang); ok && builtin.CarrierTag != "" {
					info.CarrierTag = builtin.CarrierTag
				}
			}
			r.setCached(ipStr, lang, info)
			results[ipStr] = info
		}
	}

	return results
}

func (r *Resolver) getCached(ip, lang string) (Info, bool) {
	key := lang + ":" + ip
	r.mu.RLock()
	entry, ok := r.cache[key]
	r.mu.RUnlock()
	if !ok || time.Now().After(entry.expiresAt) {
		return Info{}, false
	}
	return entry.info, true
}

func (r *Resolver) setCached(ip, lang string, info Info) {
	key := lang + ":" + ip
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.cache) >= maxCacheSize {
		now := time.Now()
		for k, v := range r.cache {
			if now.After(v.expiresAt) {
				delete(r.cache, k)
			}
		}
		if len(r.cache) >= maxCacheSize {
			r.cache = make(map[string]cacheEntry)
		}
	}
	r.cache[key] = cacheEntry{
		info:      info,
		expiresAt: time.Now().Add(cacheTTL),
	}
}

func (r *Resolver) fetchRemoteBatch(ctx context.Context, ips []string, lang string) map[string]Info {
	out := make(map[string]Info, len(ips))
	apiLang := "zh-CN"
	if lang == "en" {
		apiLang = "en"
	}

	for start := 0; start < len(ips); start += 100 {
		end := start + 100
		if end > len(ips) {
			end = len(ips)
		}
		chunk := ips[start:end]

		type queryItem struct {
			Query  string `json:"query"`
			Fields string `json:"fields"`
			Lang   string `json:"lang"`
		}
		reqBody := make([]queryItem, 0, len(chunk))
		for _, ip := range chunk {
			reqBody = append(reqBody, queryItem{
				Query:  ip,
				Fields: "status,country,countryCode,regionName,city,isp,org,as,query",
				Lang:   apiLang,
			})
		}

		rawPayload, err := json.Marshal(reqBody)
		if err != nil {
			continue
		}

		reqCtx, cancel := context.WithTimeout(ctx, batchTimeout)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, "http://ip-api.com/batch", bytes.NewReader(rawPayload))
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := r.httpClient.Do(req)
		cancel()
		if err != nil {
			continue
		}

		var items []struct {
			Status      string `json:"status"`
			Country     string `json:"country"`
			CountryCode string `json:"countryCode"`
			RegionName  string `json:"regionName"`
			City        string `json:"city"`
			ISP         string `json:"isp"`
			Org         string `json:"org"`
			AS          string `json:"as"`
			Query       string `json:"query"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&items); err == nil {
			for _, item := range items {
				if item.Status != "success" || item.Query == "" {
					continue
				}
				asn := ""
				if parts := strings.Fields(item.AS); len(parts) > 0 && strings.HasPrefix(strings.ToUpper(parts[0]), "AS") {
					asn = strings.ToUpper(parts[0])
				}
				out[item.Query] = Info{
					IP:          item.Query,
					Country:     item.Country,
					CountryCode: item.CountryCode,
					Region:      item.RegionName,
					City:        item.City,
					ISP:         item.ISP,
					Org:         item.Org,
					ASN:         asn,
					CarrierTag:  DetectCarrierTag(item.Query, asn, item.ISP, item.Org),
					Source:      "ip-api",
				}
			}
		}
		_ = resp.Body.Close()
	}

	return out
}
