package knowledge

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/sindinyellow/sealo/internal/model"
)

// ChunkDraft represents a generated text slice ready for database storage and embedding.
type ChunkDraft struct {
	Index         int
	Text          string
	TokenEstimate int
}

// NormalizeItemType normalizes knowledge item types to faq or article.
func NormalizeItemType(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case model.KnowledgeTypeArticle, "doc", "document", "spec", "文章", "文档":
		return model.KnowledgeTypeArticle
	default:
		return model.KnowledgeTypeFAQ
	}
}

// EstimateTokens computes a lightweight cross-lingual token count estimate for a chunk.
func EstimateTokens(text string) int {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return 0
	}
	var cjk, other int
	for _, r := range clean {
		if unicode.Is(unicode.Han, r) {
			cjk++
		} else if !unicode.IsSpace(r) {
			other++
		}
	}
	est := int(float64(cjk)*1.3 + float64(other)*0.32)
	if est < 1 {
		return 1
	}
	return est
}

// BuildItemChunks slices a KnowledgeItem into context-enriched chunks suitable for multilingual embedding and lexical matching.
func BuildItemChunks(item model.KnowledgeItem) []ChunkDraft {
	itemType := NormalizeItemType(item.ItemType)
	category := strings.TrimSpace(item.Category)
	if category == "" {
		category = "默认分类"
	}
	title := strings.TrimSpace(item.Title)
	keywords := strings.TrimSpace(item.Keywords)
	aliases := strings.TrimSpace(item.Aliases)
	content := strings.TrimSpace(strings.ReplaceAll(item.Content, "\r\n", "\n"))

	titleLabel := "标准问"
	if itemType == model.KnowledgeTypeArticle {
		titleLabel = "知识标题"
	}
	var headerParts []string
	headerParts = append(headerParts, fmt.Sprintf("[分类: %s] %s: %s", category, titleLabel, title))
	if keywords != "" {
		headerParts = append(headerParts, "关键词: "+keywords)
	}
	if aliases != "" {
		normAliases := strings.ReplaceAll(strings.ReplaceAll(aliases, "\r\n", " / "), "\n", " / ")
		headerParts = append(headerParts, "相似问法: "+strings.TrimSpace(normAliases))
	}
	header := strings.Join(headerParts, " | ")

	if content == "" {
		return []ChunkDraft{{
			Index:         0,
			Text:          header,
			TokenEstimate: EstimateTokens(header),
		}}
	}

	if itemType == model.KnowledgeTypeFAQ {
		full := header + "\n标准答案: " + content
		if len([]rune(full)) <= 800 {
			return []ChunkDraft{{
				Index:         0,
				Text:          full,
				TokenEstimate: EstimateTokens(full),
			}}
		}
		parts := sliceTextWithOverlap(content, 600, 100)
		out := make([]ChunkDraft, 0, len(parts))
		for idx, p := range parts {
			txt := header + "\n标准答案: " + p
			out = append(out, ChunkDraft{
				Index:         idx,
				Text:          txt,
				TokenEstimate: EstimateTokens(txt),
			})
		}
		return out
	}

	// Article type: split by Markdown section headings first, then paragraph/sentence windows.
	sections := splitMarkdownSections(content)
	out := make([]ChunkDraft, 0, len(sections))
	chunkIdx := 0
	for _, sec := range sections {
		secHeader := header
		if sec.Heading != "" {
			secHeader += " | 章节: " + sec.Heading
		}
		body := strings.TrimSpace(sec.Body)
		if body == "" {
			if sec.Heading == "" {
				continue
			}
			body = sec.Heading
		}
		parts := sliceTextWithOverlap(body, 550, 80)
		for _, p := range parts {
			txt := secHeader + "\n" + p
			out = append(out, ChunkDraft{
				Index:         chunkIdx,
				Text:          txt,
				TokenEstimate: EstimateTokens(txt),
			})
			chunkIdx++
		}
	}
	if len(out) == 0 {
		full := header + "\n" + content
		out = append(out, ChunkDraft{
			Index:         0,
			Text:          full,
			TokenEstimate: EstimateTokens(full),
		})
	}
	return out
}

type mdSection struct {
	Heading string
	Body    string
}

func splitMarkdownSections(content string) []mdSection {
	lines := strings.Split(content, "\n")
	var sections []mdSection
	var curHeading string
	var curBuf []string

	flush := func() {
		body := strings.TrimSpace(strings.Join(curBuf, "\n"))
		if curHeading != "" || body != "" {
			sections = append(sections, mdSection{
				Heading: curHeading,
				Body:    body,
			})
		}
		curBuf = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if h, ok := parseMarkdownHeading(trimmed); ok {
			flush()
			curHeading = h
			continue
		}
		curBuf = append(curBuf, line)
	}
	flush()
	if len(sections) == 0 {
		return []mdSection{{Body: content}}
	}
	return sections
}

func parseMarkdownHeading(line string) (string, bool) {
	if !strings.HasPrefix(line, "#") {
		return "", false
	}
	hashes := 0
	for hashes < len(line) && line[hashes] == '#' {
		hashes++
	}
	if hashes < 1 || hashes > 4 || hashes >= len(line) {
		return "", false
	}
	if line[hashes] != ' ' && line[hashes] != '\t' {
		return "", false
	}
	heading := strings.TrimSpace(line[hashes:])
	if heading == "" {
		return "", false
	}
	return heading, true
}

func sliceTextWithOverlap(text string, maxRunes int, overlapRunes int) []string {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return nil
	}
	if len([]rune(clean)) <= maxRunes {
		return []string{clean}
	}

	units := splitIntoUnits(clean, maxRunes)
	var chunks []string
	var curUnits []string
	curLen := 0

	for _, u := range units {
		uLen := len([]rune(u))
		if curLen > 0 && curLen+1+uLen > maxRunes {
			chunkStr := strings.TrimSpace(strings.Join(curUnits, "\n"))
			if chunkStr != "" {
				chunks = append(chunks, chunkStr)
			}
			// Build overlap tail from trailing units
			var tail []string
			tailLen := 0
			for i := len(curUnits) - 1; i >= 0; i-- {
				ul := len([]rune(curUnits[i]))
				if tailLen > 0 && tailLen+1+ul > overlapRunes {
					break
				}
				tail = append([]string{curUnits[i]}, tail...)
				tailLen += ul + 1
				if tailLen >= overlapRunes {
					break
				}
			}
			curUnits = tail
			curLen = tailLen
		}
		curUnits = append(curUnits, u)
		if curLen == 0 {
			curLen = uLen
		} else {
			curLen += 1 + uLen
		}
	}
	if len(curUnits) > 0 {
		chunkStr := strings.TrimSpace(strings.Join(curUnits, "\n"))
		if chunkStr != "" {
			chunks = append(chunks, chunkStr)
		}
	}
	if len(chunks) == 0 {
		return []string{clean}
	}
	return chunks
}

func splitIntoUnits(text string, maxRunes int) []string {
	rawParas := strings.Split(text, "\n\n")
	var units []string
	for _, para := range rawParas {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if len([]rune(para)) <= maxRunes {
			units = append(units, para)
			continue
		}
		// Split oversized paragraph by newlines or sentence boundaries
		lines := strings.Split(para, "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if len([]rune(line)) <= maxRunes {
				units = append(units, line)
				continue
			}
			sentences := splitSentences(line)
			for _, sent := range sentences {
				if len([]rune(sent)) <= maxRunes {
					units = append(units, sent)
				} else {
					units = append(units, hardSplitRunes(sent, maxRunes)...)
				}
			}
		}
	}
	return units
}

func splitSentences(line string) []string {
	runes := []rune(line)
	var out []string
	start := 0
	for i, r := range runes {
		isEnd := r == '。' || r == '！' || r == '？' || r == ';' || r == '；'
		if !isEnd && (r == '.' || r == '!' || r == '?') {
			// Avoid splitting decimal numbers or abbreviations like "1.5" or "e.g."
			nextIsSpaceOrEnd := i == len(runes)-1 || unicode.IsSpace(runes[i+1])
			prevIsDigit := i > 0 && unicode.IsDigit(runes[i-1])
			nextIsDigit := i+1 < len(runes) && unicode.IsDigit(runes[i+1])
			if nextIsSpaceOrEnd && !(prevIsDigit && nextIsDigit) {
				isEnd = true
			}
		}
		if isEnd {
			seg := strings.TrimSpace(string(runes[start : i+1]))
			if seg != "" {
				out = append(out, seg)
			}
			start = i + 1
		}
	}
	if start < len(runes) {
		seg := strings.TrimSpace(string(runes[start:]))
		if seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

func hardSplitRunes(s string, maxRunes int) []string {
	runes := []rune(s)
	if maxRunes <= 0 || len(runes) <= maxRunes {
		return []string{s}
	}
	step := maxRunes - 60
	if step < maxRunes/2 {
		step = maxRunes
	}
	var out []string
	for i := 0; i < len(runes); i += step {
		end := i + maxRunes
		if end > len(runes) {
			end = len(runes)
		}
		seg := strings.TrimSpace(string(runes[i:end]))
		if seg != "" {
			out = append(out, seg)
		}
		if end == len(runes) {
			break
		}
	}
	return out
}
