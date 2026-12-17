package tuihost

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	ansiCSIRegex     = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)
	ansiCharsetRegex = regexp.MustCompile(`\x1b\([A-Za-z]`)
	ansiOSCRegex     = regexp.MustCompile(`\x1b\]0;[^\x07]*\x07`)

	totalDownloadSizeRegex = regexp.MustCompile(`(?:Total\s+)?Download\s+Size:\s*([0-9.]+)\s*([A-Za-z]+)`)
	dlFileRegex            = regexp.MustCompile(`Downloading\s+([^.\s\r\n]+\.?[^\s\r\n]*)`)
	downloadingRegex       = regexp.MustCompile(`(?i)downloading`)
	curlLeadingPctRegex    = regexp.MustCompile(`^\s*(\d+)\s+([0-9.]+[kKmMgGtT]?)`)
	sizeRatioRegex         = regexp.MustCompile(`([0-9.]+)\s*([A-Za-z]+)\s*/\s*([0-9.]+)\s*([A-Za-z]+)`)
	singleSizeRegex        = regexp.MustCompile(`([0-9.]+)\s*([KkMmGg]i?B)`)
	parenPctRegex          = regexp.MustCompile(`\(\s*(\d+)%\s*\)`)
	gitObjPctRegex         = regexp.MustCompile(`Receiving objects:\s*(\d+)%`)
	spacePctRegex          = regexp.MustCompile(`\s+(\d+)%\s+`)
	stepProgressRegex      = regexp.MustCompile(`\(\s*\d+/\d+\s*\)`)
)

type execProgressTracker struct {
	active          bool
	downloadActive  bool
	totalDownloadMB float64
	progress        float64
}

func (t *execProgressTracker) reset() {
	t.active = true
	t.downloadActive = false
	t.totalDownloadMB = 0
	t.progress = 0
}

func stripTerminalSequences(raw string) string {
	if !strings.ContainsRune(raw, '\x1b') {
		return raw
	}
	if strings.Contains(raw, "\x1b[") {
		raw = ansiCSIRegex.ReplaceAllString(raw, "")
	}
	if strings.Contains(raw, "\x1b(") {
		raw = ansiCharsetRegex.ReplaceAllString(raw, "")
	}
	if strings.Contains(raw, "\x1b]") {
		raw = ansiOSCRegex.ReplaceAllString(raw, "")
	}
	return raw
}

func cleanTerminalChunk(raw string) string {
	if !strings.ContainsAny(raw, "\x1b\r") {
		return raw
	}
	s := stripTerminalSequences(raw)
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}

func parseSizeMB(valStr, unitStr string) (float64, bool) {
	val, err := strconv.ParseFloat(valStr, 64)
	if err != nil {
		return 0, false
	}
	u := strings.ToLower(unitStr)
	switch {
	case strings.Contains(u, "g"):
		return val * 1024.0, true
	case strings.Contains(u, "m"):
		return val, true
	case strings.Contains(u, "k"):
		return val / 1024.0, true
	case strings.Contains(u, "b"):
		return val / (1024.0 * 1024.0), true
	default:
		return val, true
	}
}

func shouldAdvanceProgress(candidate, current float64) bool {
	return candidate > current || (candidate <= 0.2 && current >= 0.8)
}

type progressUpdate struct {
	statusText      string
	statusFG        string
	hasStatus       bool
	percent         float64
	progressChanged bool
}

func (t *execProgressTracker) processChunk(chunk string) progressUpdate {
	var out progressUpdate
	if !t.active || chunk == "" {
		return out
	}

	newP := t.progress

	for line := range strings.SplitSeq(chunk, "\n") {
		if line == "" {
			continue
		}
		if strings.Contains(line, "Size:") {
			if m := totalDownloadSizeRegex.FindStringSubmatch(line); len(m) == 3 {
				if mb, ok := parseSizeMB(m[1], m[2]); ok && mb > 0 {
					t.totalDownloadMB = mb
					t.downloadActive = true
				}
			}
			continue
		}

		switch {
		case strings.Contains(line, "[Y/n]") || strings.Contains(line, "[y/N]"):
			t.downloadActive = false
			out.hasStatus = true
			out.statusText = "Waiting for confirmation…"
			out.statusFG = cYellow
			continue
		case strings.Contains(line, "-> Downloading") || strings.Contains(line, ":: Retrieving packages"):
			t.downloadActive = true
			t.progress = 0
			newP = 0
			out.percent = 0
			out.progressChanged = true
			out.hasStatus = true
			out.statusFG = cCyan
			if m := dlFileRegex.FindStringSubmatch(line); len(m) == 2 {
				out.statusText = "Downloading " + m[1] + "..."
			} else {
				out.statusText = "Downloading sources..."
			}
		case strings.Contains(line, "==> Retrieving sources") ||
			strings.Contains(line, "Receiving objects") ||
			strings.Contains(line, "% Total") ||
			strings.Contains(line, "% Received") ||
			strings.Contains(line, "Resuming transfer") ||
			(strings.ContainsAny(line, "dD") && downloadingRegex.MatchString(line)):
			t.downloadActive = true
		}

		switch {
		case strings.Contains(line, "resolving dependencies") || strings.Contains(line, "looking for conflicting packages"):
			t.downloadActive = false
			out.hasStatus = true
			out.statusText = "Resolving dependencies…"
			out.statusFG = cCyan
		case strings.Contains(line, "checking package integrity") || strings.Contains(line, "checking keys in keyring"):
			t.downloadActive = false
			out.hasStatus = true
			out.statusText = "Verifying packages…"
			out.statusFG = cCyan
		case strings.Contains(line, "==> Starting build"):
			t.downloadActive = false
			out.hasStatus = true
			out.statusText = "Building package..."
			out.statusFG = cYellow
		case strings.Contains(line, "==> Entering fakeroot") || strings.Contains(line, "==> Starting package"):
			t.downloadActive = false
			out.hasStatus = true
			out.statusText = "Packaging..."
			out.statusFG = cYellow
		case strings.Contains(line, ":: Processing package changes") || strings.Contains(line, "==> Installing"):
			t.downloadActive = false
			out.hasStatus = true
			out.statusText = "Installing package..."
			out.statusFG = cCyan
		case strings.Contains(line, ":: Running post-transaction hooks"):
			t.downloadActive = false
			out.hasStatus = true
			out.statusText = "Running post-transaction hooks..."
			out.statusFG = cCyan
		case strings.Contains(line, "==> Validating source files") ||
			strings.Contains(line, "==> Extracting sources") ||
			strings.Contains(line, "==> Checking runtime dependencies") ||
			(strings.Contains(line, "(") && stepProgressRegex.MatchString(line)):
			t.downloadActive = false
		}

		if lead := strings.TrimSpace(line); len(lead) > 0 && lead[0] >= '0' && lead[0] <= '9' {
			if m := curlLeadingPctRegex.FindStringSubmatch(line); len(m) == 3 && m[2] != "0" && m[2] != "" {
				t.downloadActive = true
				pct, err := strconv.Atoi(m[1])
				hasUnit := strings.ContainsAny(strings.ToLower(m[2]), "kmgt")
				valNum, _ := strconv.ParseFloat(m[2], 64)
				isTiny := !hasUnit && valNum < 10000
				if err == nil && pct >= 0 && pct <= 100 && !isTiny {
					pNorm := float64(pct) / 100.0
					if shouldAdvanceProgress(pNorm, newP) {
						newP = pNorm
					}
				}
			}

		}
		if !t.downloadActive {
			continue
		}

		if ratioMatches := sizeRatioRegex.FindAllStringSubmatch(line, -1); len(ratioMatches) > 0 {
			for _, m := range ratioMatches {
				cur, ok1 := parseSizeMB(m[1], m[2])
				tot, ok2 := parseSizeMB(m[3], m[4])
				if ok1 && ok2 && tot > 0 {
					pct := math.Round((cur/tot)*100) / 100.0
					if pct <= 1.0 && shouldAdvanceProgress(pct, newP) {
						newP = pct
					}
				}
			}
		} else if t.totalDownloadMB > 0 {
			for _, loc := range singleSizeRegex.FindAllStringSubmatchIndex(line, -1) {
				if loc[1] < len(line) && line[loc[1]] == '/' {
					continue
				}
				cur, ok := parseSizeMB(line[loc[2]:loc[3]], line[loc[4]:loc[5]])
				if ok && cur > 0 && cur <= t.totalDownloadMB {
					pct := math.Round((cur/t.totalDownloadMB)*100) / 100.0
					if pct <= 1.0 && shouldAdvanceProgress(pct, newP) {
						newP = pct
					}
				}
			}
		}

		if strings.Contains(line, "%") {
			for _, re := range []*regexp.Regexp{parenPctRegex, gitObjPctRegex, spacePctRegex} {
				for _, m := range re.FindAllStringSubmatch(line, -1) {
					if pct, err := strconv.Atoi(m[1]); err == nil && pct >= 0 && pct <= 100 {
						pNorm := float64(pct) / 100.0
						if shouldAdvanceProgress(pNorm, newP) {
							newP = pNorm
						}
					}
				}
			}
		}
	}

	if newP != t.progress && shouldAdvanceProgress(newP, t.progress) {
		t.progress = newP
		out.percent = newP
		out.progressChanged = true
		out.hasStatus = true
		if t.downloadActive {
			out.statusText = fmt.Sprintf("Downloading: %.0f%%", newP*100)
		}
		out.statusFG = cCyan
	}

	return out
}
