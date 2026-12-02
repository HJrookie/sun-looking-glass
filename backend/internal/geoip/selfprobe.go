package geoip

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// SelfNodeInfo holds automatically inferred public IP, location, and hosting provider for the VPS node.
type SelfNodeInfo struct {
	PublicIP    string   `json:"public_ip,omitempty"`
	CountryCode string   `json:"country_code,omitempty"`
	LocationZh  string   `json:"location_zh,omitempty"`
	LocationEn  string   `json:"location_en,omitempty"`
	Provider    string   `json:"provider,omitempty"`
	ASN         string   `json:"asn,omitempty"`
	ReverseDNS  string   `json:"reverse_dns,omitempty"`
	Sources     []string `json:"sources,omitempty"`
	Ready       bool     `json:"ready"`
	UpdatedAt   int64    `json:"updated_at,omitempty"`
}

type ipinfoPayload struct {
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
	City     string `json:"city"`
	Region   string `json:"region"`
	Country  string `json:"country"`
	Org      string `json:"org"`
}

type ipapiSinglePayload struct {
	Status      string `json:"status"`
	Country     string `json:"country"`
	CountryCode string `json:"countryCode"`
	RegionName  string `json:"regionName"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	Org         string `json:"org"`
	AS          string `json:"as"`
	Reverse     string `json:"reverse"`
	Query       string `json:"query"`
}

// NodeProbe discovers the VPS's own public IP, ASN, provider, and geolocation using multiple independent sources.
type NodeProbe struct {
	enabled    bool
	resolver   *Resolver
	httpClient *http.Client
	v4Client   *http.Client

	mu       sync.RWMutex
	latest   SelfNodeInfo
	firstRun chan struct{}
	onceDone sync.Once
}

func NewNodeProbe(enabled bool, resolver *Resolver) *NodeProbe {
	v4Dialer := &net.Dialer{Timeout: 2500 * time.Millisecond}
	v4Transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return v4Dialer.DialContext(ctx, "tcp4", addr)
		},
	}
	return &NodeProbe{
		enabled:    enabled,
		resolver:   resolver,
		httpClient: &http.Client{Timeout: 3 * time.Second},
		v4Client:   &http.Client{Timeout: 3 * time.Second, Transport: v4Transport},
		firstRun:   make(chan struct{}),
	}
}

func (p *NodeProbe) Start(ctx context.Context) {
	if !p.enabled {
		p.markFirstDone()
		return
	}
	go func() {
		p.probeOnce(ctx)
		p.markFirstDone()

		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				p.probeOnce(ctx)
			}
		}
	}()
}

func (p *NodeProbe) markFirstDone() {
	p.onceDone.Do(func() {
		close(p.firstRun)
	})
}

// LatestOrWait returns the cached SelfNodeInfo, waiting briefly on cold start if initial probe is still in flight.
func (p *NodeProbe) LatestOrWait(maxWait time.Duration) SelfNodeInfo {
	if p.enabled && maxWait > 0 {
		select {
		case <-p.firstRun:
		case <-time.After(maxWait):
		}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.latest
}

func (p *NodeProbe) probeOnce(ctx context.Context) {
	probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		ipinfo   *ipinfoPayload
		ipifyIP  string
		ipapiZh  *ipapiSinglePayload
		ipapiEn  *ipapiSinglePayload
	)

	// 1. Discover public IPv4 + ipinfo simultaneously
	wg.Add(2)
	go func() {
		defer wg.Done()
		if res := p.fetchIPInfo(probeCtx); res != nil {
			mu.Lock()
			ipinfo = res
			mu.Unlock()
		}
	}()
	go func() {
		defer wg.Done()
		if ip := p.fetchPublicIPText(probeCtx, "https://api.ipify.org"); ip != "" {
			mu.Lock()
			ipifyIP = ip
			mu.Unlock()
		} else if ip := p.fetchPublicIPText(probeCtx, "https://ipv4.icanhazip.com"); ip != "" {
			mu.Lock()
			ipifyIP = ip
			mu.Unlock()
		}
	}()
	wg.Wait()

	publicIP := ipifyIP
	if publicIP == "" && ipinfo != nil {
		if parsed := net.ParseIP(strings.TrimSpace(ipinfo.IP)); parsed != nil && IsPublicIP(parsed) {
			publicIP = parsed.String()
		}
	}
	if publicIP == "" {
		return
	}

	// 2. Cross-validate with ip-api (zh-CN + en), Team Cymru BGP DNS, and PTR reverse DNS
	var (
		cymruInfo Info
		hasCymru  bool
		ptrHost   string
		wg2       sync.WaitGroup
	)
	wg2.Add(4)
	go func() {
		defer wg2.Done()
		if res := p.fetchIPAPI(probeCtx, publicIP, "zh-CN"); res != nil {
			mu.Lock()
			ipapiZh = res
			mu.Unlock()
		}
	}()
	go func() {
		defer wg2.Done()
		if res := p.fetchIPAPI(probeCtx, publicIP, "en"); res != nil {
			mu.Lock()
			ipapiEn = res
			mu.Unlock()
		}
	}()
	go func() {
		defer wg2.Done()
		if p.resolver != nil {
			res := p.resolver.fetchCymruBatch(probeCtx, []string{publicIP}, "zh")
			if info, ok := res[publicIP]; ok {
				mu.Lock()
				cymruInfo = info
				hasCymru = true
				mu.Unlock()
			}
		}
	}()
	go func() {
		defer wg2.Done()
		rCtx, rCancel := context.WithTimeout(probeCtx, 1500*time.Millisecond)
		defer rCancel()
		if names, err := net.DefaultResolver.LookupAddr(rCtx, publicIP); err == nil && len(names) > 0 {
			ptrHost = strings.TrimSuffix(names[0], ".")
		}
	}()
	wg2.Wait()

	var cymruPtr *Info
	if hasCymru {
		cymruPtr = &cymruInfo
	}
	merged := MergeNodeProbeData(publicIP, ipinfo, ipapiZh, ipapiEn, cymruPtr, ptrHost)
	merged.Ready = true
	merged.UpdatedAt = time.Now().UnixMilli()

	p.mu.Lock()
	p.latest = merged
	p.mu.Unlock()
}

// MergeNodeProbeData combines multiple GeoIP/ASN/BGP/PTR sources with deterministic precedence.
func MergeNodeProbeData(
	publicIP string,
	ipinfo *ipinfoPayload,
	ipapiZh *ipapiSinglePayload,
	ipapiEn *ipapiSinglePayload,
	cymru *Info,
	ptrHost string,
) SelfNodeInfo {
	out := SelfNodeInfo{PublicIP: publicIP}
	var sources []string

	// 1. ASN (BGP Cymru > ip-api > ipinfo)
	if cymru != nil && cymru.ASN != "" {
		out.ASN = cymru.ASN
		sources = append(sources, "cymru-bgp")
	}
	if ipapiZh != nil && ipapiZh.AS != "" {
		if out.ASN == "" {
			if fields := strings.Fields(ipapiZh.AS); len(fields) > 0 && strings.HasPrefix(strings.ToUpper(fields[0]), "AS") {
				out.ASN = strings.ToUpper(fields[0])
			}
		}
		sources = append(sources, "ip-api")
	}
	if ipinfo != nil && ipinfo.IP != "" {
		if out.ASN == "" && strings.HasPrefix(strings.ToUpper(ipinfo.Org), "AS") {
			if fields := strings.Fields(ipinfo.Org); len(fields) > 0 {
				out.ASN = strings.ToUpper(fields[0])
			}
		}
		sources = append(sources, "ipinfo")
	}

	// 2. Country code
	if ipinfo != nil && ipinfo.Country != "" {
		out.CountryCode = strings.ToUpper(ipinfo.Country)
	}
	if out.CountryCode == "" && ipapiZh != nil && ipapiZh.CountryCode != "" {
		out.CountryCode = strings.ToUpper(ipapiZh.CountryCode)
	}
	if out.CountryCode == "" && cymru != nil && cymru.CountryCode != "" {
		out.CountryCode = strings.ToUpper(cymru.CountryCode)
	}

	// 3. Provider (strip leading ASxxxx from org/as strings for clean display)
	stripASN := func(s string) string {
		s = strings.TrimSpace(s)
		fields := strings.Fields(s)
		if len(fields) > 1 && strings.HasPrefix(strings.ToUpper(fields[0]), "AS") {
			return strings.TrimSpace(strings.Join(fields[1:], " "))
		}
		return s
	}

	if ipinfo != nil && ipinfo.Org != "" {
		out.Provider = stripASN(ipinfo.Org)
	}
	if out.Provider == "" && ipapiZh != nil {
		if ipapiZh.Org != "" {
			out.Provider = ipapiZh.Org
		} else if ipapiZh.ISP != "" {
			out.Provider = ipapiZh.ISP
		} else if ipapiZh.AS != "" {
			out.Provider = stripASN(ipapiZh.AS)
		}
	}

	// 4. Reverse DNS
	if ptrHost != "" {
		out.ReverseDNS = ptrHost
		sources = append(sources, "ptr")
	} else if ipinfo != nil && ipinfo.Hostname != "" {
		out.ReverseDNS = ipinfo.Hostname
	} else if ipapiZh != nil && ipapiZh.Reverse != "" {
		out.ReverseDNS = ipapiZh.Reverse
	}

	// 5. Localized Locations (zh & en)
	if ipapiZh != nil && ipapiZh.Country != "" {
		if ipapiZh.City != "" && ipapiZh.City != ipapiZh.Country {
			out.LocationZh = ipapiZh.Country + " · " + ipapiZh.City
		} else if ipapiZh.RegionName != "" && ipapiZh.RegionName != ipapiZh.Country {
			out.LocationZh = ipapiZh.Country + " · " + ipapiZh.RegionName
		} else {
			out.LocationZh = ipapiZh.Country
		}
	} else if out.CountryCode != "" {
		cZh := countryNameFromCode(out.CountryCode, "zh")
		if ipinfo != nil && ipinfo.City != "" {
			out.LocationZh = cZh + " · " + ipinfo.City
		} else {
			out.LocationZh = cZh
		}
	}

	if ipapiEn != nil && ipapiEn.Country != "" {
		if ipapiEn.City != "" {
			out.LocationEn = ipapiEn.City + ", " + out.CountryCode
		} else {
			out.LocationEn = ipapiEn.Country
		}
	} else if ipinfo != nil && (ipinfo.City != "" || ipinfo.Country != "") {
		if ipinfo.City != "" && ipinfo.Country != "" {
			out.LocationEn = ipinfo.City + ", " + ipinfo.Country
		} else {
			out.LocationEn = ipinfo.Country
		}
	}

	out.Sources = sources
	return out
}

func (p *NodeProbe) fetchPublicIPText(ctx context.Context, url string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "sun-looking-glass/1.0")
	resp, err := p.v4Client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 128))
	if err != nil {
		return ""
	}
	parsed := net.ParseIP(strings.TrimSpace(string(body)))
	if !IsPublicIP(parsed) {
		return ""
	}
	return parsed.String()
}

func (p *NodeProbe) fetchIPInfo(ctx context.Context) *ipinfoPayload {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ipinfo.io/json", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "curl/8.0")
	resp, err := p.v4Client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload ipinfoPayload
	if json.NewDecoder(resp.Body).Decode(&payload) != nil || payload.IP == "" {
		return nil
	}
	return &payload
}

func (p *NodeProbe) fetchIPAPI(ctx context.Context, ip, lang string) *ipapiSinglePayload {
	url := "http://ip-api.com/json/" + ip + "?fields=status,country,countryCode,regionName,city,isp,org,as,reverse,query&lang=" + lang
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var payload ipapiSinglePayload
	if json.NewDecoder(resp.Body).Decode(&payload) != nil || payload.Status != "success" {
		return nil
	}
	return &payload
}
