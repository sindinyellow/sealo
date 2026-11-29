package knowledge

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sindinyellow/sealo/internal/model"
)

var (
	qaQuestionRegex = regexp.MustCompile(`(?i)^\s*(?:q\s*[:：]|问\s*[:：]|问题\s*[:：])\s*(.+)$`)
	qaAnswerRegex   = regexp.MustCompile(`(?i)^\s*(?:a\s*[:：]|答\s*[:：]|答案\s*[:：]|回答\s*[:：])\s*(.*)$`)
	qaKeywordRegex  = regexp.MustCompile(`(?i)^\s*(?:keywords?|tags?|关键词|标签)\s*[:：]\s*(.+)$`)
	qaAliasRegex    = regexp.MustCompile(`(?i)^\s*(?:aliases?|相似问法|别名)\s*[:：]\s*(.+)$`)
	qaCategoryRegex = regexp.MustCompile(`(?i)^\s*(?:category|分类)\s*[:：]\s*(.+)$`)
)

// ParseBatchImport parses CSV, Markdown, or plain text content into normalized KnowledgeItem records.
func ParseBatchImport(filename, content, defaultCategory string) ([]model.KnowledgeItem, error) {
	clean := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	clean = strings.TrimSpace(strings.ReplaceAll(clean, "\r\n", "\n"))
	if clean == "" {
		return nil, errors.New("导入内容不能为空")
	}

	defCat := strings.TrimSpace(defaultCategory)
	if defCat == "" {
		defCat = "产品与规格"
	}

	baseName := strings.TrimSpace(filepath.Base(filename))
	if baseName == "." || baseName == "/" || baseName == `\` {
		baseName = ""
	}
	ext := strings.ToLower(filepath.Ext(baseName))

	var items []model.KnowledgeItem
	var err error
	switch ext {
	case ".csv":
		items, err = parseCSVImport(clean, defCat, baseName)
	default:
		items, err = parseTextOrMarkdownImport(clean, defCat, baseName)
	}
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, errors.New("未解析出有效的知识条目，请检查内容格式")
	}
	return items, nil
}

func parseCSVImport(content, defaultCategory, sourceName string) ([]model.KnowledgeItem, error) {
	reader := csv.NewReader(strings.NewReader(content))
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true

	var rows [][]string
	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("CSV 解析失败: %w", err)
		}
		empty := true
		for _, cell := range rec {
			if strings.TrimSpace(cell) != "" {
				empty = false
				break
			}
		}
		if !empty {
			rows = append(rows, rec)
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("CSV 文件内容为空")
	}

	colMap := detectCSVColumns(rows[0])
	startRow := 0
	if colMap.hasHeader {
		startRow = 1
	}

	items := make([]model.KnowledgeItem, 0, len(rows))
	for i := startRow; i < len(rows); i++ {
		rec := rows[i]
		title := csvCell(rec, colMap.titleIdx)
		answer := csvCell(rec, colMap.contentIdx)
		if title == "" && answer == "" {
			continue
		}
		if title == "" {
			title = firstLineSummary(answer, 60)
		}
		if answer == "" {
			answer = title
		}
		cat := csvCell(rec, colMap.categoryIdx)
		if cat == "" {
			cat = defaultCategory
		}
		itemType := model.KnowledgeTypeFAQ
		if rawType := csvCell(rec, colMap.typeIdx); rawType != "" {
			itemType = NormalizeItemType(rawType)
		}
		items = append(items, model.KnowledgeItem{
			ItemType:    itemType,
			Category:    cat,
			Title:       truncateImportStr(title, 240),
			Aliases:     csvCell(rec, colMap.aliasesIdx),
			Keywords:    truncateImportStr(csvCell(rec, colMap.keywordsIdx), 500),
			Content:     answer,
			SourceName:  sourceName,
			Enabled:     true,
			EmbedStatus: model.KnowledgeEmbedNone,
		})
	}
	return items, nil
}

type csvColumnMap struct {
	hasHeader   bool
	titleIdx    int
	contentIdx  int
	categoryIdx int
	keywordsIdx int
	aliasesIdx  int
	typeIdx     int
}

func detectCSVColumns(header []string) csvColumnMap {
	m := csvColumnMap{
		titleIdx:    0,
		contentIdx:  1,
		categoryIdx: 2,
		keywordsIdx: 3,
		aliasesIdx:  4,
		typeIdx:     5,
	}
	matchedTitle, matchedContent, matchedMeta := -1, -1, false
	catIdx, kwIdx, aliasIdx, typeIdx := -1, -1, -1, -1

	for idx, raw := range header {
		h := strings.ToLower(strings.TrimSpace(raw))
		switch h {
		case "问题", "标准问", "标题", "知识标题", "question", "title", "q":
			if matchedTitle == -1 {
				matchedTitle = idx
			}
		case "答案", "回答", "内容", "正文", "answer", "content", "a":
			if matchedContent == -1 {
				matchedContent = idx
			}
		case "分类", "类别", "目录", "category":
			catIdx = idx
			matchedMeta = true
		case "关键词", "标签", "sku", "keywords", "keyword", "tags", "tag":
			kwIdx = idx
			matchedMeta = true
		case "相似问法", "别名", "同义问", "aliases", "alias":
			aliasIdx = idx
			matchedMeta = true
		case "类型", "type", "item_type":
			typeIdx = idx
			matchedMeta = true
		}
	}

	if matchedTitle >= 0 || matchedContent >= 0 || matchedMeta {
		m.hasHeader = true
		m.titleIdx = matchedTitle
		m.contentIdx = matchedContent
		m.categoryIdx = catIdx
		m.keywordsIdx = kwIdx
		m.aliasesIdx = aliasIdx
		m.typeIdx = typeIdx
	}
	return m
}

func csvCell(rec []string, idx int) string {
	if idx < 0 || idx >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[idx])
}

func parseTextOrMarkdownImport(content, defaultCategory, sourceName string) ([]model.KnowledgeItem, error) {
	if qaItems := parseQABlocks(content, defaultCategory, sourceName); len(qaItems) > 0 {
		return qaItems, nil
	}

	// Check for Markdown top/second-level sections
	lines := strings.Split(content, "\n")
	type secBlock struct {
		title string
		body  []string
	}
	var blocks []secBlock
	var curTitle string
	var curBody []string
	hasHeading := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if h, ok := parseMarkdownHeading(trimmed); ok && (strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ")) {
			hasHeading = true
			if curTitle != "" || len(curBody) > 0 {
				blocks = append(blocks, secBlock{title: curTitle, body: curBody})
			}
			curTitle = h
			curBody = nil
			continue
		}
		curBody = append(curBody, line)
	}
	if curTitle != "" || len(curBody) > 0 {
		blocks = append(blocks, secBlock{title: curTitle, body: curBody})
	}

	if hasHeading {
		items := make([]model.KnowledgeItem, 0, len(blocks))
		for _, b := range blocks {
			body := strings.TrimSpace(strings.Join(b.body, "\n"))
			title := strings.TrimSpace(b.title)
			if title == "" && body == "" {
				continue
			}
			if title == "" {
				title = firstLineSummary(body, 60)
			}
			if body == "" {
				body = title
			}
			items = append(items, model.KnowledgeItem{
				ItemType:    model.KnowledgeTypeArticle,
				Category:    defaultCategory,
				Title:       truncateImportStr(title, 240),
				Content:     body,
				SourceName:  sourceName,
				Enabled:     true,
				EmbedStatus: model.KnowledgeEmbedNone,
			})
		}
		if len(items) > 0 {
			return items, nil
		}
	}

	// Fallback: split plain text by horizontal rules or blank-line paragraphs if large, or single article.
	rawSegs := splitBySeparatorOrParagraphs(content)
	items := make([]model.KnowledgeItem, 0, len(rawSegs))
	for idx, seg := range rawSegs {
		seg = strings.TrimSpace(seg)
		if seg == "" {
			continue
		}
		title := firstLineSummary(seg, 60)
		if title == "" && sourceName != "" {
			title = fmt.Sprintf("%s #%d", sourceName, idx+1)
		}
		items = append(items, model.KnowledgeItem{
			ItemType:    model.KnowledgeTypeArticle,
			Category:    defaultCategory,
			Title:       truncateImportStr(title, 240),
			Content:     seg,
			SourceName:  sourceName,
			Enabled:     true,
			EmbedStatus: model.KnowledgeEmbedNone,
		})
	}
	return items, nil
}

func parseQABlocks(content, defaultCategory, sourceName string) []model.KnowledgeItem {
	lines := strings.Split(content, "\n")
	var items []model.KnowledgeItem

	var curQ, curCat, curKW, curAlias string
	var ansLines []string
	inAnswer := false

	flush := func() {
		q := strings.TrimSpace(curQ)
		a := strings.TrimSpace(strings.Join(ansLines, "\n"))
		if q != "" && a != "" {
			cat := strings.TrimSpace(curCat)
			if cat == "" {
				cat = defaultCategory
			}
			items = append(items, model.KnowledgeItem{
				ItemType:    model.KnowledgeTypeFAQ,
				Category:    cat,
				Title:       truncateImportStr(q, 240),
				Aliases:     strings.TrimSpace(curAlias),
				Keywords:    truncateImportStr(strings.TrimSpace(curKW), 500),
				Content:     a,
				SourceName:  sourceName,
				Enabled:     true,
				EmbedStatus: model.KnowledgeEmbedNone,
			})
		}
		curQ, curCat, curKW, curAlias = "", "", "", ""
		ansLines = nil
		inAnswer = false
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" || trimmed == "===" {
			flush()
			continue
		}
		if m := qaQuestionRegex.FindStringSubmatch(line); len(m) == 2 {
			flush()
			curQ = strings.TrimSpace(m[1])
			continue
		}
		if curQ != "" {
			if m := qaAnswerRegex.FindStringSubmatch(line); len(m) == 2 {
				inAnswer = true
				if first := strings.TrimSpace(m[1]); first != "" {
					ansLines = append(ansLines, first)
				}
				continue
			}
			if !inAnswer {
				if m := qaCategoryRegex.FindStringSubmatch(line); len(m) == 2 {
					curCat = strings.TrimSpace(m[1])
					continue
				}
				if m := qaKeywordRegex.FindStringSubmatch(line); len(m) == 2 {
					curKW = strings.TrimSpace(m[1])
					continue
				}
				if m := qaAliasRegex.FindStringSubmatch(line); len(m) == 2 {
					curAlias = strings.TrimSpace(m[1])
					continue
				}
			}
			if inAnswer {
				ansLines = append(ansLines, line)
			} else if trimmed != "" {
				// Continuation of multi-line question before A:
				curQ += " " + trimmed
			}
		}
	}
	flush()
	return items
}

func splitBySeparatorOrParagraphs(content string) []string {
	if strings.Contains(content, "\n---\n") {
		return strings.Split(content, "\n---\n")
	}
	// If relatively short, keep as a single coherent article so chunks share one parent KnowledgeItem.
	if len([]rune(content)) <= 1800 {
		return []string{content}
	}
	paras := strings.Split(content, "\n\n")
	var grouped []string
	var buf []string
	bufLen := 0
	for _, p := range paras {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		pl := len([]rune(p))
		if bufLen > 0 && bufLen+pl > 1200 {
			grouped = append(grouped, strings.Join(buf, "\n\n"))
			buf = nil
			bufLen = 0
		}
		buf = append(buf, p)
		bufLen += pl
	}
	if len(buf) > 0 {
		grouped = append(grouped, strings.Join(buf, "\n\n"))
	}
	return grouped
}

func firstLineSummary(text string, maxRunes int) string {
	for _, line := range strings.Split(text, "\n") {
		clean := strings.TrimSpace(strings.TrimLeft(line, "#*-• "))
		if clean != "" {
			return truncateImportStr(clean, maxRunes)
		}
	}
	return ""
}

func truncateImportStr(s string, maxRunes int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxRunes {
		return string(r)
	}
	return string(r[:maxRunes])
}
