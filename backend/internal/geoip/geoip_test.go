package geoip

import (
	"context"
	"net"
	"strings"
	"testing"
)

func TestIsPublicIP(t *testing.T) {
	cases := []struct {
		ip   string
		want bool
	}{
		{"1.1.1.1", true},
		{"8.8.8.8", true},
		{"2400:3200::1", true},
		{"127.0.0.1", false},
		{"::1", false},
		{"10.0.0.1", false},
		{"172.16.5.4", false},
		{"192.168.1.1", false},
		{"100.64.1.1", false},
		{"169.254.1.1", false},
		{"fe80::1", false},
		{"0.0.0.0", false},
	}

	for _, tc := range cases {
		got := IsPublicIP(net.ParseIP(tc.ip))
		if got != tc.want {
			t.Fatalf("IsPublicIP(%s) = %v, want %v", tc.ip, got, tc.want)
		}
	}
}

func TestBuiltinPrefixAndCarrierDetection(t *testing.T) {
	r := NewResolver(false)
	res := r.BatchLookup(context.Background(), []string{"59.43.130.1", "219.158.19.1", "10.0.0.5"}, "zh")

	cn2, ok := res["59.43.130.1"]
	if !ok || cn2.CarrierTag != "电信 CN2" || cn2.CountryCode != "CN" {
		t.Fatalf("unexpected CN2 match: %+v", cn2)
	}

	unicom, ok := res["219.158.19.1"]
	if !ok || unicom.CarrierTag != "联通 4837" {
		t.Fatalf("unexpected 4837 match: %+v", unicom)
	}

	priv, ok := res["10.0.0.5"]
	if !ok || !priv.IsPrivate {
		t.Fatalf("expected private IP flag: %+v", priv)
	}
}

func TestCymruQueryName(t *testing.T) {
	v4 := buildCymruQueryName(net.ParseIP("59.43.130.1"))
	if v4 != "1.130.43.59.origin.asn.cymru.com" {
		t.Fatalf("unexpected v4 query: %s", v4)
	}
	v6 := buildCymruQueryName(net.ParseIP("2400:3200::1"))
	if !strings.HasSuffix(v6, ".origin6.asn.cymru.com") {
		t.Fatalf("unexpected v6 query: %s", v6)
	}
}

func TestClassifyRoute(t *testing.T) {
	// 1. Pure CN2 GIA
	primary, _ := ClassifyRoute([]RouteHopInput{
		{Hop: 1, IP: "10.0.0.1", IsPrivate: true},
		{Hop: 2, IP: "59.43.130.1", ASN: "AS4809", CarrierTag: "电信 CN2"},
		{Hop: 3, IP: "59.43.244.1", ASN: "AS4809", CarrierTag: "电信 CN2"},
	}, "zh")
	if primary == nil || primary.Code != "CN2_GIA" {
		t.Fatalf("expected CN2_GIA, got %+v", primary)
	}

	// 2. CN2 GT (202.97 before 59.43)
	primaryGT, _ := ClassifyRoute([]RouteHopInput{
		{Hop: 1, IP: "202.97.33.1", ASN: "AS4134", CarrierTag: "电信 163"},
		{Hop: 2, IP: "59.43.130.1", ASN: "AS4809", CarrierTag: "电信 CN2"},
	}, "zh")
	if primaryGT == nil || primaryGT.Code != "CN2_GT" {
		t.Fatalf("expected CN2_GT, got %+v", primaryGT)
	}

	// 3. CMIN2
	primaryCMIN2, _ := ClassifyRoute([]RouteHopInput{
		{Hop: 1, IP: "223.120.19.1", ASN: "AS58807", CarrierTag: "移动 CMIN2"},
	}, "zh")
	if primaryCMIN2 == nil || primaryCMIN2.Code != "CM_CMIN2" {
		t.Fatalf("expected CM_CMIN2, got %+v", primaryCMIN2)
	}

	// 4. Unicom 9929
	primary9929, _ := ClassifyRoute([]RouteHopInput{
		{Hop: 1, IP: "218.105.2.1", ASN: "AS9929", CarrierTag: "联通 9929"},
		{Hop: 2, IP: "219.158.3.1", ASN: "AS4837", CarrierTag: "联通 4837"},
	}, "zh")
	if primary9929 == nil || primary9929.Code != "CU_9929" {
		t.Fatalf("expected CU_9929, got %+v", primary9929)
	}
}

func TestMergeNodeProbeData(t *testing.T) {
	merged := MergeNodeProbeData(
		"45.76.10.20",
		&ipinfoPayload{
			IP:       "45.76.10.20",
			City:     "Tokyo",
			Country:  "JP",
			Org:      "AS20473 The Constant Company, LLC",
			Hostname: "45.76.10.20.vultrusercontent.com",
		},
		&ipapiSinglePayload{
			Status:      "success",
			Country:     "日本",
			CountryCode: "JP",
			City:        "东京",
			ISP:         "Vultr Holdings",
			AS:          "AS20473 The Constant Company, LLC",
		},
		&ipapiSinglePayload{
			Status:      "success",
			Country:     "Japan",
			CountryCode: "JP",
			City:        "Tokyo",
		},
		&Info{ASN: "AS20473", CountryCode: "JP"},
		"45.76.10.20.vultrusercontent.com",
	)

	if merged.ASN != "AS20473" {
		t.Fatalf("expected AS20473, got %s", merged.ASN)
	}
	if merged.LocationZh != "日本 · 东京" {
		t.Fatalf("expected 日本 · 东京, got %s", merged.LocationZh)
	}
	if merged.LocationEn != "Tokyo, JP" {
		t.Fatalf("expected Tokyo, JP, got %s", merged.LocationEn)
	}
	if merged.Provider != "The Constant Company, LLC" {
		t.Fatalf("expected stripped provider, got %s", merged.Provider)
	}
}
