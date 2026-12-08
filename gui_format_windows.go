//go:build windows

package main

import (
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// Formatting helpers
// ---------------------------------------------------------------------------

// parseCoreLine maps one mihomo logfmt line (time="..." level=... msg="...")
// to a log level and a clean message for the log panel.
func parseCoreLine(line string) (int, string) {
	lv := 0
	switch extractLogfmt(line, "level") {
	case "warning", "warn":
		lv = 1
	case "error", "fatal":
		lv = 2
	}
	if msg := extractLogfmt(line, "msg"); msg != "" {
		return lv, msg
	}
	return lv, line
}

// extractLogfmt pulls the value of key from a logfmt line. Values are quoted
// (msg="...") or bare words (level=info).
func extractLogfmt(line, key string) string {
	i := strings.Index(line, key+"=")
	if i < 0 {
		return ""
	}
	rest := line[i+len(key)+1:]
	if !strings.HasPrefix(rest, `"`) {
		if j := strings.IndexByte(rest, ' '); j >= 0 {
			rest = rest[:j]
		}
		return rest
	}
	rest = rest[1:]
	if j := strings.IndexByte(rest, '"'); j >= 0 {
		return rest[:j]
	}
	return rest
}

// coloCountry maps a Cloudflare colo code (metro IATA) to its ISO country,
// so the endpoint list and status tiles can show a flag next to it.
var coloCountry = map[string]string{
	// United States
	"LAX": "US", "SEA": "US", "SJC": "US", "SFO": "US", "DFW": "US",
	"IAD": "US", "EWR": "US", "JFK": "US", "ORD": "US", "MIA": "US",
	"ATL": "US", "BOS": "US", "PHX": "US", "DEN": "US", "LAS": "US",
	"PDX": "US", "MCI": "US", "SLC": "US", "DTW": "US", "MSP": "US",
	"CLT": "US", "BNA": "US", "PIT": "US", "CLE": "US", "IND": "US",
	"CMH": "US", "RDU": "US", "TPA": "US", "AUS": "US", "SAT": "US",
	// Canada
	"YYZ": "CA", "YVR": "CA", "YOW": "CA", "YUL": "CA", "YYC": "CA",
	// Latin America
	"GRU": "BR", "GIG": "BR", "POA": "BR", "CWB": "BR", "BOG": "CO",
	"LIM": "PE", "SCL": "CL", "EZE": "AR", "MEX": "MX", "QRO": "MX",
	"CCS": "VE", "SJO": "CR", "PTY": "PA",
	// Europe
	"LHR": "GB", "MAN": "GB", "EDI": "GB", "AMS": "NL", "FRA": "DE",
	"MUC": "DE", "DUS": "DE", "HAM": "DE", "BER": "DE", "CDG": "FR",
	"MRS": "FR", "LYS": "FR", "MXP": "IT", "FCO": "IT", "MAD": "ES",
	"BCN": "ES", "ARN": "SE", "CPH": "DK", "OSL": "NO", "HEL": "FI",
	"WAW": "PL", "VIE": "AT", "ZRH": "CH", "GVA": "CH", "BRU": "BE",
	"LIS": "PT", "PRG": "CZ", "BUD": "HU", "OTP": "RO", "SOF": "BG",
	"ATH": "GR", "DUB": "IE", "LUX": "LU", "KEF": "IS",
	// Middle East / Africa
	"DXB": "AE", "FJR": "AE", "DOH": "QA", "KWI": "KW", "RUH": "SA",
	"TLV": "IL", "IST": "TR", "JNB": "ZA", "CPT": "ZA", "NBO": "KE",
	"LOS": "NG", "CAI": "EG", "CMN": "MA",
	// Asia-Pacific
	"SIN": "SG", "HKG": "HK", "NRT": "JP", "KIX": "JP", "ICN": "KR",
	"TPE": "TW", "BOM": "IN", "DEL": "IN", "MAA": "IN", "BLR": "IN",
	"BKK": "TH", "SGN": "VN", "HAN": "VN", "MNL": "PH", "CGK": "ID",
	"DPS": "ID", "KUL": "MY", "PEN": "MY", "SYD": "AU", "MEL": "AU",
	"PER": "AU", "BNE": "AU", "AKL": "NZ", "WLG": "NZ",
	// CIS
	"SVO": "RU", "LED": "RU", "ALA": "KZ", "TAS": "UZ", "KBP": "UA",
	"MSQ": "BY",
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func latencyText(ms int64) string {
	if ms <= 0 {
		return "—"
	}
	return strconv.FormatInt(ms, 10) + "ms"
}

func sizeText(b int64) string {
	if b >= 1<<20 {
		return strconv.FormatFloat(float64(b)/(1<<20), 'f', 1, 64) + " MB"
	}
	return strconv.FormatInt(b/1024, 10) + " KB"
}
