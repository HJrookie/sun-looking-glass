package handler

import (
	"context"
	"testing"

	"sun-looking-glass/internal/geoip"
)

func TestParseMTRJSON(t *testing.T) {
	sample := []byte(`{
		"report": {
			"mtr": {"src": "10.0.0.2", "dst": "1.1.1.1", "tos": 0, "tests": 5},
			"hubs": [
				{"count": 1, "host": "10.0.0.1", "Loss%": 0.0, "Snt": 5, "Last": 0.5, "Avg": 0.6, "Best": 0.4, "Wrst": 0.9, "StDev": 0.1},
				{"count": 2, "host": "???", "Loss%": 100.0, "Snt": 5, "Last": 0.0, "Avg": 0.0, "Best": 0.0, "Wrst": 0.0, "StDev": 0.0},
				{"count": 3, "host": "59.43.130.1", "Loss%": 0.0, "Snt": 5, "Last": 12.4, "Avg": 12.1, "Best": 11.8, "Wrst": 12.9, "StDev": 0.4},
				{"count": 4, "host": "1.1.1.1", "Loss%": 0.0, "Snt": 5, "Last": 18.2, "Avg": 18.0, "Best": 17.7, "Wrst": 18.5, "StDev": 0.3}
			]
		}
	}`)

	hops, err := ParseMTRJSON(sample)
	if err != nil {
		t.Fatalf("ParseMTRJSON failed: %v", err)
	}
	if len(hops) != 4 {
		t.Fatalf("got %d hops, want 4", len(hops))
	}
	if !hops[1].Timeout || hops[1].Host != "*" {
		t.Fatalf("expected hop 2 timeout, got %+v", hops[1])
	}

	resolver := geoip.NewResolver(false)
	summary := EnrichHopsWithGeo(context.Background(), resolver, hops, "1.1.1.1", "zh")
	if !summary.Reached || summary.TotalHops != 4 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if hops[2].Geo == nil || hops[2].Geo.CarrierTag != "电信 CN2" {
		t.Fatalf("expected CN2 geo enrichment on hop 3, got %+v", hops[2].Geo)
	}
	if len(summary.CountryPath) != 2 {
		t.Fatalf("expected deduplicated 2 countries (CN -> US), got %+v", summary.CountryPath)
	}
}

func TestParseTracerouteText(t *testing.T) {
	sample := `traceroute to 1.1.1.1 (1.1.1.1), 28 hops max, 60 byte packets
 1  192.168.1.1  1.120 ms  1.230 ms
 2  * *
 3  59.43.130.1  15.400 ms *
 4  1.1.1.1  22.100 ms  22.500 ms`

	hops := ParseTracerouteText(sample)
	if len(hops) != 4 {
		t.Fatalf("got %d hops, want 4", len(hops))
	}
	if !hops[1].Timeout || hops[1].Loss != 100 {
		t.Fatalf("expected hop 2 timeout, got %+v", hops[1])
	}
	if hops[2].Loss != 50 || hops[2].Avg != 15.4 {
		t.Fatalf("expected hop 3 50%% loss and 15.4ms avg, got %+v", hops[2])
	}
	if hops[3].Host != "1.1.1.1" || hops[3].Best != 22.1 || hops[3].Worst != 22.5 {
		t.Fatalf("unexpected hop 4: %+v", hops[3])
	}
}

func TestResolvePublicTargetSecurity(t *testing.T) {
	if _, _, code, _ := ResolvePublicTarget(context.Background(), "127.0.0.1", "8.8.8.8", true); code != "private_target_forbidden" {
		t.Fatalf("expected private_target_forbidden for loopback, got %s", code)
	}
	if _, _, code, _ := ResolvePublicTarget(context.Background(), "-T 1.1.1.1", "8.8.8.8", true); code != "invalid_target" {
		t.Fatalf("expected invalid_target for flag injection, got %s", code)
	}
	ip, _, code, _ := ResolvePublicTarget(context.Background(), "1.1.1.1", "127.0.0.1", true)
	if code != "" || ip != "1.1.1.1" {
		t.Fatalf("expected 1.1.1.1 allowed, got ip=%s code=%s", ip, code)
	}
}

func TestMTRRawAggregator(t *testing.T) {
	agg := NewMTRRawAggregator("1.1.1.1")
	lines := []string{
		"h 0 10.0.0.1",
		"x 0 0",
		"p 0 550 0",
		"x 1 0",
		"h 2 59.43.130.1",
		"x 2 0",
		"p 2 12400 0",
		"h 3 1.1.1.1",
		"x 3 0",
		"p 3 18200 0",
		"x 2 1",
		"p 2 12800 1",
	}
	for _, l := range lines {
		agg.IngestLine(l)
	}
	hops := agg.Snapshot()
	if len(hops) != 4 {
		t.Fatalf("expected 4 hops, got %d", len(hops))
	}
	if !hops[1].Timeout || hops[1].Loss != 100 {
		t.Fatalf("expected hop 2 timeout, got %+v", hops[1])
	}
	if hops[2].Host != "59.43.130.1" || hops[2].Sent != 2 || hops[2].Avg != 12.6 {
		t.Fatalf("unexpected hop 3 metrics: %+v", hops[2])
	}
	if hops[3].Host != "1.1.1.1" || hops[3].Last != 18.2 {
		t.Fatalf("unexpected hop 4 metrics: %+v", hops[3])
	}
}
