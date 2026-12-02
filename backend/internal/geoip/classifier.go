package geoip

import "strings"

// RouteHopInput captures the resolved metadata of a single hop for whole-path route classification.
type RouteHopInput struct {
	Hop        int
	IP         string
	ASN        string
	CarrierTag string
	IsPrivate  bool
}

// RouteLineInfo describes the detected network line grade (e.g., CN2 GIA, CN2 GT, 9929, 4837, CMIN2, CMI, 163).
type RouteLineInfo struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Tier        string `json:"tier"` // premium | standard | intl
	Description string `json:"description"`
}

// ClassifyRoute analyzes the ordered hop sequence using industry-standard backbone heuristics
// (similar to NextTrace / BestTrace) to distinguish CN2 GIA vs CN2 GT vs 163, 9929 vs 4837, and CMIN2 vs CMI.
func ClassifyRoute(hops []RouteHopInput, lang string) (*RouteLineInfo, []RouteLineInfo) {
	var (
		cn2Indices   []int
		ct163Indices []int
		has9929      bool
		has4837      bool
		hasCMIN2     bool
		hasCMI       bool
		hasCMNET     bool
		hasCERNET    bool
		intlCarriers []string
		seenIntl     = make(map[string]struct{})
	)

	validIdx := 0
	for _, h := range hops {
		if h.IP == "" || h.IsPrivate {
			continue
		}
		asn := strings.ToUpper(h.ASN)
		tag := strings.ToUpper(h.CarrierTag)

		isCN2 := asn == "AS4809" || strings.HasPrefix(h.IP, "59.43.") || strings.Contains(tag, "CN2")
		is163 := asn == "AS4134" || strings.HasPrefix(h.IP, "202.97.") || strings.Contains(tag, "163")

		if isCN2 {
			cn2Indices = append(cn2Indices, validIdx)
		}
		if is163 {
			ct163Indices = append(ct163Indices, validIdx)
		}
		if asn == "AS9929" || strings.HasPrefix(h.IP, "218.105.") || strings.HasPrefix(h.IP, "210.51.") || strings.Contains(tag, "9929") {
			has9929 = true
		}
		if asn == "AS4837" || strings.HasPrefix(h.IP, "219.158.") || strings.Contains(tag, "4837") {
			has4837 = true
		}
		if asn == "AS58807" || strings.Contains(tag, "CMIN2") {
			hasCMIN2 = true
		}
		if asn == "AS58453" || (strings.HasPrefix(h.IP, "223.120.") && asn != "AS58807") || (strings.Contains(tag, "CMI") && !strings.Contains(tag, "CMIN2")) {
			hasCMI = true
		}
		if asn == "AS9808" || strings.HasPrefix(h.IP, "221.183.") || strings.HasPrefix(h.IP, "221.176.") || strings.Contains(tag, "CMNET") {
			hasCMNET = true
		}
		if asn == "AS4538" || strings.Contains(tag, "CERNET") {
			hasCERNET = true
		}

		for _, intl := range []string{"NTT", "Arelion", "Cogent", "HE.net", "GTT", "Lumen", "Cloudflare", "Google"} {
			if strings.EqualFold(h.CarrierTag, intl) {
				if _, ok := seenIntl[intl]; !ok {
					seenIntl[intl] = struct{}{}
					intlCarriers = append(intlCarriers, intl)
				}
			}
		}
		validIdx++
	}

	var detected []RouteLineInfo

	// 1. China Telecom: CN2 GIA vs CN2 GT vs 163
	if len(cn2Indices) > 0 {
		if len(ct163Indices) == 0 {
			detected = append(detected, RouteLineInfo{
				Code:  "CN2_GIA",
				Label: pickLang(lang, "电信 CN2 GIA", "China Telecom CN2 GIA"),
				Tier:  "premium",
				Description: pickLang(lang,
					"全程经由 59.43 (AS4809) 精品骨干，未经过 202.97 (163) 拥堵骨干网",
					"Pure 59.43 (AS4809) CN2 backbone without traversing AS4134 (163) congestion"),
			})
		} else {
			// Check if 202.97 appears BEFORE the first 59.43 hop (classic GT international/domestic handoff)
			firstCN2 := cn2Indices[0]
			lastCN2 := cn2Indices[len(cn2Indices)-1]
			first163 := ct163Indices[0]

			if first163 > lastCN2 && (validIdx-first163) <= 2 {
				// 59.43 handled the entire international & core backbone; 202.97 only appears at final 1-2 metro access hops
				detected = append(detected, RouteLineInfo{
					Code:  "CN2_GIA",
					Label: pickLang(lang, "电信 CN2 GIA", "China Telecom CN2 GIA"),
					Tier:  "premium",
					Description: pickLang(lang,
						"跨国及核心骨干走 59.43 (AS4809) 精品路由，仅末端城域接入落入电信普通网",
						"International & core backbone via 59.43 (AS4809), metro last-mile handoff only"),
				})
			} else if first163 < firstCN2 || len(ct163Indices) >= 2 {
				detected = append(detected, RouteLineInfo{
					Code:  "CN2_GT",
					Label: pickLang(lang, "电信 CN2 GT", "China Telecom CN2 GT"),
					Tier:  "standard",
					Description: pickLang(lang,
						"检测到 202.97 (AS4134) 与 59.43 (AS4809) 混合承载（半程 CN2 GT）",
						"Hybrid AS4134 (202.97) + AS4809 (59.43) routing (CN2 GT)"),
				})
			} else {
				detected = append(detected, RouteLineInfo{
					Code:  "CN2_GT",
					Label: pickLang(lang, "电信 CN2 GT", "China Telecom CN2 GT"),
					Tier:  "standard",
					Description: pickLang(lang,
						"骨干段混行 202.97 (AS4134) 与 59.43 (AS4809)",
						"Mixed AS4134 (163) and AS4809 (CN2) backbone hops"),
				})
			}
		}
	} else if len(ct163Indices) > 0 {
		detected = append(detected, RouteLineInfo{
			Code:  "CT_163",
			Label: pickLang(lang, "电信 163 骨干网", "China Telecom 163"),
			Tier:  "standard",
			Description: pickLang(lang,
				"经由 AS4134 (202.97) 电信普通 163 骨干网传输",
				"Standard China Telecom AS4134 (163) backbone"),
		})
	}

	// 2. China Unicom: 9929 vs 4837
	if has9929 {
		desc := pickLang(lang, "经由联通 AS9929 (CUII/A网) 精品线路传输", "China Unicom AS9929 (CUII) premium route")
		if has4837 {
			desc = pickLang(lang, "核心走联通 AS9929 (CUII) 精品网，末端经 AS4837 接入", "Core via AS9929 (CUII), edge handoff via AS4837")
		}
		detected = append(detected, RouteLineInfo{
			Code:        "CU_9929",
			Label:       pickLang(lang, "联通 9929 (CUII)", "China Unicom 9929"),
			Tier:        "premium",
			Description: desc,
		})
	} else if has4837 {
		detected = append(detected, RouteLineInfo{
			Code:  "CU_4837",
			Label: pickLang(lang, "联通 4837 (169)", "China Unicom 4837"),
			Tier:  "standard",
			Description: pickLang(lang,
				"经由联通 AS4837 (219.158) 普通民用骨干网传输",
				"Standard China Unicom AS4837 (169) backbone"),
		})
	}

	// 3. China Mobile: CMIN2 vs CMI vs CMNET
	if hasCMIN2 {
		detected = append(detected, RouteLineInfo{
			Code:  "CM_CMIN2",
			Label: pickLang(lang, "移动 CMIN2", "China Mobile CMIN2"),
			Tier:  "premium",
			Description: pickLang(lang,
				"经由移动 AS58807 (CMIN2) 国际精品线路传输",
				"China Mobile AS58807 (CMIN2) premium international route"),
		})
	} else if hasCMI {
		detected = append(detected, RouteLineInfo{
			Code:  "CM_CMI",
			Label: pickLang(lang, "移动 CMI", "China Mobile CMI"),
			Tier:  "standard",
			Description: pickLang(lang,
				"经由移动 AS58453 (CMI) 国际骨干网络传输",
				"China Mobile International AS58453 (CMI) backbone"),
		})
	} else if hasCMNET {
		detected = append(detected, RouteLineInfo{
			Code:  "CM_CMNET",
			Label: pickLang(lang, "移动 CMNET", "China Mobile CMNET"),
			Tier:  "standard",
			Description: pickLang(lang,
				"经由移动 AS9808 (CMNET) 骨干网传输",
				"China Mobile AS9808 (CMNET) backbone"),
		})
	}

	// 4. CERNET
	if hasCERNET {
		detected = append(detected, RouteLineInfo{
			Code:  "CERNET",
			Label: pickLang(lang, "教育网 CERNET", "CERNET (AS4538)"),
			Tier:  "standard",
			Description: pickLang(lang,
				"经由中国教育和科研计算机网 AS4538 传输",
				"China Education and Research Network AS4538"),
		})
	}

	// 5. Fallback to International Tier-1 BGP if no Chinese carrier backbone matched
	if len(detected) == 0 && len(intlCarriers) > 0 {
		detected = append(detected, RouteLineInfo{
			Code:  "INTL_BGP",
			Label: pickLang(lang, "国际 BGP 直连", "International BGP"),
			Tier:  "intl",
			Description: pickLang(lang,
				"经由国际骨干运营商直连: "+strings.Join(intlCarriers, " / "),
				"Routed via international Tier-1/BGP carriers: "+strings.Join(intlCarriers, " / ")),
		})
	}

	if len(detected) == 0 {
		return nil, nil
	}
	primary := detected[0]
	return &primary, detected
}

func pickLang(lang, zh, en string) string {
	if lang == "en" {
		return en
	}
	return zh
}
