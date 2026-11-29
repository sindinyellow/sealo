package ai

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	reHeadingLine    = regexp.MustCompile(`(?m)^\s*#{1,6}\s+`)
	reBlockquoteLine = regexp.MustCompile(`(?m)^\s*>\s+`)
	reBulletLine     = regexp.MustCompile(`(?m)^\s*[-*•·]\s+`)
	reNumberedLine   = regexp.MustCompile(`(?m)^\s*\d+[.)、]\s+`)
	reBoldAsterisk   = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	reBoldUnderscore = regexp.MustCompile(`__([^_\n]+)__`)
	reInlineCode     = regexp.MustCompile("`([^`\n]+)`")
	reCodeFence      = regexp.MustCompile("(?m)^\\s*```[a-zA-Z0-9_-]*\\s*$")
)

var commonAbbreviations = map[string]struct{}{
	"mr": {}, "mrs": {}, "ms": {}, "dr": {}, "prof": {},
	"no": {}, "vs": {}, "etc": {}, "approx": {}, "st": {},
	"e.g": {}, "i.e": {}, "u.s": {}, "u.k": {},
}

type sentenceUnit struct {
	text       string
	newPara    bool
	isQuestion bool
}

// SanitizeChatBubbleText strips Markdown formatting, bullet markers, and heading syntax
// while preserving numeric values (e.g., prices like $14.8 or specs like 420gsm).
func SanitizeChatBubbleText(s string) string {
	cleaned := strings.ReplaceAll(s, "\r\n", "\n")
	cleaned = strings.ReplaceAll(cleaned, "\r", "\n")
	cleaned = reCodeFence.ReplaceAllString(cleaned, "")
	cleaned = reBoldAsterisk.ReplaceAllString(cleaned, "$1")
	cleaned = reBoldUnderscore.ReplaceAllString(cleaned, "$1")
	cleaned = reInlineCode.ReplaceAllString(cleaned, "$1")
	cleaned = reHeadingLine.ReplaceAllString(cleaned, "")
	cleaned = reBlockquoteLine.ReplaceAllString(cleaned, "")
	cleaned = reBulletLine.ReplaceAllString(cleaned, "")
	cleaned = reNumberedLine.ReplaceAllString(cleaned, "")

	lines := strings.Split(cleaned, "\n")
	outLines := make([]string, 0, len(lines))
	for _, ln := range lines {
		ln = collapseHorizontalSpaces(strings.TrimSpace(ln))
		if ln != "" {
			outLines = append(outLines, ln)
		}
	}
	return strings.TrimSpace(strings.Join(outLines, "\n"))
}

func collapseHorizontalSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' {
			if !lastSpace {
				b.WriteRune(' ')
				lastSpace = true
			}
			continue
		}
		lastSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// SplitIntoHumanBubbles splits a sanitized reply into 1..maxBubbles natural WhatsApp bubbles.
// Short single-line replies stay intact as 1 bubble to avoid robotic over-fragmentation.
func SplitIntoHumanBubbles(text string, maxBubbles int) []string {
	cleaned := SanitizeChatBubbleText(text)
	if cleaned == "" {
		return nil
	}
	if maxBubbles <= 1 {
		return []string{cleaned}
	}

	if !strings.Contains(cleaned, "\n") {
		runeLen := len([]rune(cleaned))
		if ContainsCJK(cleaned) && runeLen <= 55 {
			return []string{cleaned}
		}
		if !ContainsCJK(cleaned) && runeLen <= 115 {
			return []string{cleaned}
		}
	}

	paras := strings.Split(cleaned, "\n")
	var units []sentenceUnit
	for pIdx, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		sents := splitNaturalSentences(p)
		for sIdx, sent := range sents {
			sent = strings.TrimSpace(sent)
			if sent == "" {
				continue
			}
			units = append(units, sentenceUnit{
				text:       sent,
				newPara:    pIdx > 0 && sIdx == 0,
				isQuestion: endsWithQuestion(sent),
			})
		}
	}

	if len(units) <= 1 {
		return []string{cleaned}
	}

	// Merge tiny trailing/leading fragments (< 6 runes) into neighboring units
	units = mergeTinyUnits(units, 6)
	if len(units) <= 1 {
		return []string{units[0].text}
	}

	// If explicit multi-paragraph input came cleanly separated and still within maxBubbles,
	// also gently merge overly tiny same-paragraph sentence pairs so bubbles feel natural.
	units = mergeCompactSameParagraphStatements(units)

	for len(units) > maxBubbles {
		idx := pickBestMergePair(units)
		units[idx] = mergeUnits(units[idx], units[idx+1])
		units = append(units[:idx+1], units[idx+2:]...)
	}

	out := make([]string, 0, len(units))
	for _, u := range units {
		if t := strings.TrimSpace(u.text); t != "" {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return []string{cleaned}
	}
	return out
}

func splitNaturalSentences(p string) []string {
	runes := []rune(p)
	n := len(runes)
	if n == 0 {
		return nil
	}
	var out []string
	start := 0

	for i := 0; i < n; i++ {
		r := runes[i]
		isBreak := false

		switch r {
		case '。', '！', '？', '；':
			isBreak = true
		case '!', '?':
			if i == n-1 || unicode.IsSpace(runes[i+1]) || isClosingPunct(runes[i+1]) {
				isBreak = true
			}
		case '.':
			if isEnglishSentenceDot(runes, i) {
				isBreak = true
			}
		}

		if !isBreak {
			continue
		}

		// Consume trailing closing quotes/brackets or repeated !/?
		j := i
		for j+1 < n && (runes[j+1] == '!' || runes[j+1] == '?' || runes[j+1] == '！' || runes[j+1] == '？' || isClosingPunct(runes[j+1])) {
			j++
		}
		seg := strings.TrimSpace(string(runes[start : j+1]))
		if seg != "" {
			out = append(out, seg)
		}
		// Advance past whitespace
		nextStart := j + 1
		for nextStart < n && unicode.IsSpace(runes[nextStart]) {
			nextStart++
		}
		start = nextStart
		i = nextStart - 1
	}

	if start < n {
		if rem := strings.TrimSpace(string(runes[start:])); rem != "" {
			out = append(out, rem)
		}
	}
	if len(out) == 0 {
		return []string{p}
	}
	return out
}

func isClosingPunct(r rune) bool {
	switch r {
	case '"', '\'', '”', '’', ')', '）', '」', '』', '】':
		return true
	default:
		return false
	}
}

func isEnglishSentenceDot(runes []rune, idx int) bool {
	n := len(runes)
	if idx <= 0 {
		return false
	}
	// Do not break numbers / decimals like $14.8 or 7.5
	if unicode.IsDigit(runes[idx-1]) && idx+1 < n && unicode.IsDigit(runes[idx+1]) {
		return false
	}
	// Must end the paragraph or be followed by closing punctuation / whitespace
	if idx+1 < n && !unicode.IsSpace(runes[idx+1]) && !isClosingPunct(runes[idx+1]) {
		return false
	}
	// Extract the token preceding the dot to avoid splitting "Mr.", "No.", "e.g." etc.
	tokStart := idx - 1
	for tokStart >= 0 && !unicode.IsSpace(runes[tokStart]) {
		tokStart--
	}
	word := strings.ToLower(strings.TrimSpace(string(runes[tokStart+1 : idx])))
	if word == "" {
		return false
	}
	if _, isAbbr := commonAbbreviations[word]; isAbbr {
		return false
	}
	// Avoid splitting bullet-like numbering residuals or single-letter initials like "J."
	if len([]rune(word)) == 1 && !unicode.IsDigit(runes[idx-1]) {
		return false
	}
	return true
}

func endsWithQuestion(s string) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(s), "\"'”’）)」』】 ")
	if trimmed == "" {
		return false
	}
	return strings.HasSuffix(trimmed, "?") || strings.HasSuffix(trimmed, "？")
}

func mergeTinyUnits(units []sentenceUnit, minRunes int) []sentenceUnit {
	if len(units) <= 1 {
		return units
	}
	res := make([]sentenceUnit, 0, len(units))
	for _, u := range units {
		if len([]rune(u.text)) < minRunes && len(res) > 0 {
			last := len(res) - 1
			res[last] = mergeUnits(res[last], u)
			continue
		}
		res = append(res, u)
	}
	if len(res) > 1 && len([]rune(res[0].text)) < minRunes {
		res[1] = sentenceUnit{
			text:       joinSentenceUnits(res[0].text, res[1].text),
			newPara:    res[0].newPara,
			isQuestion: res[1].isQuestion,
		}
		res = res[1:]
	}
	return res
}

func mergeCompactSameParagraphStatements(units []sentenceUnit) []sentenceUnit {
	if len(units) <= 2 {
		return units
	}
	res := make([]sentenceUnit, 0, len(units))
	for _, u := range units {
		if len(res) == 0 {
			res = append(res, u)
			continue
		}
		prev := &res[len(res)-1]
		// Keep explicit paragraph breaks and trailing questions independent
		if !u.newPara && !u.isQuestion && !prev.isQuestion {
			combinedRunes := len([]rune(prev.text)) + 1 + len([]rune(u.text))
			shortLimit := 85
			if ContainsCJK(prev.text) || ContainsCJK(u.text) {
				shortLimit = 45
			}
			if combinedRunes <= shortLimit {
				*prev = mergeUnits(*prev, u)
				continue
			}
		}
		res = append(res, u)
	}
	return res
}

func pickBestMergePair(units []sentenceUnit) int {
	bestIdx := 0
	bestScore := int(^uint(0) >> 1)
	lastIdx := len(units) - 1
	for i := 0; i < lastIdx; i++ {
		score := len([]rune(units[i].text)) + len([]rune(units[i+1].text))
		if units[i+1].newPara {
			score += 40
		}
		// Strongly prefer keeping a standalone trailing question as its own final bubble
		if i+1 == lastIdx && units[i+1].isQuestion {
			score += 120
		}
		if score < bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	return bestIdx
}

func mergeUnits(a, b sentenceUnit) sentenceUnit {
	return sentenceUnit{
		text:       joinSentenceUnits(a.text, b.text),
		newPara:    a.newPara,
		isQuestion: b.isQuestion,
	}
}

func joinSentenceUnits(a, b string) string {
	a = strings.TrimSpace(a)
	b = strings.TrimSpace(b)
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	// If either side uses CJK ending punctuation, simple space looks clean or tight for CJK
	lastRune := []rune(a)[len([]rune(a))-1]
	if lastRune == '。' || lastRune == '！' || lastRune == '？' || lastRune == '；' {
		return a + b
	}
	return a + " " + b
}

func splitChineseToMatchCount(zh string, target int) []string {
	if target <= 1 {
		clean := SanitizeChatBubbleText(zh)
		if clean == "" {
			return nil
		}
		return []string{clean}
	}
	cleaned := SanitizeChatBubbleText(zh)
	if cleaned == "" {
		return nil
	}
	paras := strings.Split(cleaned, "\n")
	var units []sentenceUnit
	for pIdx, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		for sIdx, s := range splitNaturalSentences(p) {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			units = append(units, sentenceUnit{
				text:       s,
				newPara:    pIdx > 0 && sIdx == 0,
				isQuestion: endsWithQuestion(s),
			})
		}
	}
	if len(units) < target {
		return nil
	}
	for len(units) > target {
		idx := pickBestMergePair(units)
		units[idx] = mergeUnits(units[idx], units[idx+1])
		units = append(units[:idx+1], units[idx+2:]...)
	}
	out := make([]string, 0, len(units))
	for _, u := range units {
		out = append(out, u.text)
	}
	return out
}

// FinalizeHumanLikeDecision normalizes ReplySegments, ZhSegments, ReplyText, and ZhTranslation
// according to the human-like chat configuration while keeping full backward compatibility.
func FinalizeHumanLikeDecision(dec *AutoReplyDecision, cfg Config) {
	if dec == nil {
		return
	}
	if !dec.ShouldReply || dec.NeedHuman {
		dec.ReplySegments = nil
		dec.ZhSegments = nil
		return
	}

	maxBubbles := cfg.MaxReplyBubbles
	if maxBubbles <= 0 {
		maxBubbles = 3
	} else if maxBubbles > 4 {
		maxBubbles = 4
	}

	if !cfg.HumanLikeReply {
		combined := strings.TrimSpace(dec.ReplyText)
		if combined == "" && len(dec.ReplySegments) > 0 {
			var parts []string
			for _, seg := range dec.ReplySegments {
				if t := strings.TrimSpace(seg); t != "" {
					parts = append(parts, t)
				}
			}
			combined = strings.Join(parts, "\n")
		}
		dec.ReplyText = combined
		if combined != "" {
			dec.ReplySegments = []string{combined}
		} else {
			dec.ReplySegments = nil
		}

		zhCombined := strings.TrimSpace(dec.ZhTranslation)
		if zhCombined == "" && len(dec.ZhSegments) > 0 {
			var parts []string
			for _, seg := range dec.ZhSegments {
				if t := strings.TrimSpace(seg); t != "" {
					parts = append(parts, t)
				}
			}
			zhCombined = strings.Join(parts, "\n")
		}
		dec.ZhTranslation = zhCombined
		if zhCombined != "" {
			dec.ZhSegments = []string{zhCombined}
		} else {
			dec.ZhSegments = nil
		}
		return
	}

	// Sanitize raw ReplySegments if LLM already supplied them
	var cleanedSegs []string
	for _, seg := range dec.ReplySegments {
		if c := SanitizeChatBubbleText(seg); c != "" {
			cleanedSegs = append(cleanedSegs, c)
		}
	}

	// Build segments from ReplyText if model did not supply reply_segments
	if len(cleanedSegs) == 0 {
		cleanedText := SanitizeChatBubbleText(dec.ReplyText)
		cleanedSegs = SplitIntoHumanBubbles(cleanedText, maxBubbles)
	} else if len(cleanedSegs) > maxBubbles {
		// Merge excess segments cleanly down to maxBubbles
		units := make([]sentenceUnit, 0, len(cleanedSegs))
		for i, seg := range cleanedSegs {
			units = append(units, sentenceUnit{
				text:       seg,
				newPara:    i > 0,
				isQuestion: endsWithQuestion(seg),
			})
		}
		for len(units) > maxBubbles {
			idx := pickBestMergePair(units)
			units[idx] = mergeUnits(units[idx], units[idx+1])
			units = append(units[:idx+1], units[idx+2:]...)
		}
		cleanedSegs = make([]string, 0, len(units))
		for _, u := range units {
			if strings.TrimSpace(u.text) != "" {
				cleanedSegs = append(cleanedSegs, u.text)
			}
		}
	}

	if len(cleanedSegs) == 0 {
		dec.ShouldReply = false
		dec.ReplyText = ""
		dec.ReplySegments = nil
		dec.ZhSegments = nil
		return
	}

	dec.ReplySegments = cleanedSegs
	dec.ReplyText = strings.Join(cleanedSegs, "\n")

	// Clean & align ZhSegments
	var cleanedZh []string
	for _, zs := range dec.ZhSegments {
		if c := SanitizeChatBubbleText(zs); c != "" {
			cleanedZh = append(cleanedZh, c)
		}
	}
	if len(cleanedZh) > 0 && strings.TrimSpace(dec.ZhTranslation) == "" {
		dec.ZhTranslation = strings.Join(cleanedZh, "\n")
	} else {
		dec.ZhTranslation = SanitizeChatBubbleText(dec.ZhTranslation)
	}

	if len(cleanedZh) == len(cleanedSegs) {
		dec.ZhSegments = cleanedZh
	} else if len(cleanedSegs) == 1 {
		if dec.ZhTranslation != "" {
			dec.ZhSegments = []string{dec.ZhTranslation}
		} else {
			dec.ZhSegments = nil
		}
	} else if dec.ZhTranslation != "" {
		dec.ZhSegments = splitChineseToMatchCount(dec.ZhTranslation, len(cleanedSegs))
	} else {
		dec.ZhSegments = nil
	}
}

// summarizeKnowledgeSnippet creates a concise 1-2 sentence plain-text summary for zero-key demo fallback.
func summarizeKnowledgeSnippet(raw string, maxSentences int) string {
	clean := SanitizeChatBubbleText(raw)
	if clean == "" {
		return ""
	}
	if maxSentences <= 0 {
		maxSentences = 2
	}
	var allSents []string
	for _, line := range strings.Split(clean, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		for _, s := range splitNaturalSentences(line) {
			s = strings.TrimSpace(s)
			if s != "" {
				allSents = append(allSents, s)
			}
			if len(allSents) >= maxSentences {
				break
			}
		}
		if len(allSents) >= maxSentences {
			break
		}
	}
	if len(allSents) == 0 {
		return truncateRunes(clean, 100)
	}
	return truncateRunes(strings.Join(allSents, " "), 120)
}
