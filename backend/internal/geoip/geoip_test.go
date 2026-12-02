package geoip

import (
	"context"
	"net"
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
