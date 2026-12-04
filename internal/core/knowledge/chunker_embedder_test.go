package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode"
)

func stripAllWhitespace(s string) string {
	var b strings.Builder
	for _, r := range s {
		if !unicode.IsSpace(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// assertChunksValid verifies bounded chunk rune length, no duplicate chunks, strict forward progress, order, and zero dropped content.
func assertChunksValid(t *testing.T, orig string, maxRunes int, chunks []string) {
	t.Helper()
	if len(chunks) == 0 {
		t.Fatalf("expected non-empty chunks")
	}

	origStripped := stripAllWhitespace(orig)
	origRunes := []rune(origStripped)
	coveredUntil := 0
	prevFull := ""

	for idx, ch := range chunks {
		rl := len([]rune(ch))
		if rl == 0 || rl > maxRunes {
			t.Fatalf("chunk %d rune length %d out of bounds (1..%d): %q", idx, rl, maxRunes, ch)
		}
		if idx > 0 && ch == prevFull {
			t.Fatalf("chunk %d duplicates chunk %d identically: %q", idx, idx-1, ch)
		}
		if idx > 0 && strings.Contains(ch, prevFull) && rl == len([]rune(prevFull)) {
			t.Fatalf("chunk %d repeats previous chunk %d", idx, idx-1)
		}
		prevFull = ch

		chStripped := stripAllWhitespace(ch)
		chRunes := []rune(chStripped)
		remOrig := string(origRunes[coveredUntil:])
		prevOrig := string(origRunes[:coveredUntil])

		// Chunk idx must decompose into: [contiguous suffix ending at coveredUntil] + [non-empty prefix starting at coveredUntil].
		matched := false
		for startOff := 0; startOff < len(chRunes); startOff++ {
			overlapPart := string(chRunes[:startOff])
			newPart := string(chRunes[startOff:])
			if (overlapPart == "" || strings.HasSuffix(prevOrig, overlapPart)) && strings.HasPrefix(remOrig, newPart) {
				coveredUntil += len(chRunes) - startOff
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("chunk %d does not advance contiguously from coveredUntil=%d (rem=%q, chunk=%q)",
				idx, coveredUntil, string(origRunes[coveredUntil:minInt(coveredUntil+40, len(origRunes))]), chStripped)
		}
	}

	if coveredUntil != len(origRunes) {
		t.Fatalf("incomplete content coverage: covered %d/%d non-whitespace runes (remaining=%q)",
			coveredUntil, len(origRunes), string(origRunes[coveredUntil:minInt(coveredUntil+40, len(origRunes))]))
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestSliceTextWithOverlapBoundsProgressAndCoverage(t *testing.T) {
	t.Run("chinese_multi_paragraph_and_long_sentences", func(t *testing.T) {
		var sb strings.Builder
		for i := 1; i <= 25; i++ {
			sb.WriteString(fmt.Sprintf("第%02d条产品规格说明：X%03d 型号采用304不锈钢机身与双层真空隔热结构，支持激光刻字定制与彩盒包装，标准起订量为五百件。", i, i))
			if i%3 == 0 {
				sb.WriteString("\n\n")
			} else {
				sb.WriteString("\n")
			}
		}
		src := sb.String()
		chunks := sliceTextWithOverlap(src, 200, 50)
		assertChunksValid(t, src, 200, chunks)
		if len(chunks) < 5 {
			t.Fatalf("expected multiple chunks, got %d", len(chunks))
		}
	})

	t.Run("english_prose_with_word_boundaries", func(t *testing.T) {
		var sb strings.Builder
		for i := 1; i <= 30; i++ {
			sb.WriteString(fmt.Sprintf("Clause %02d guarantees DDP air freight clearance, SGS inspection reports, and 12-month factory replacement warranty for order batch B%02d. ", i, i))
			if i%4 == 0 {
				sb.WriteString("\n\n")
			}
		}
		src := sb.String()
		chunks := sliceTextWithOverlap(src, 220, 60)
		assertChunksValid(t, src, 220, chunks)
		if len(chunks) < 5 {
			t.Fatalf("expected multiple chunks, got %d", len(chunks))
		}
	})

	t.Run("long_unpunctuated_chinese_and_ascii", func(t *testing.T) {
		var zhB, ascB strings.Builder
		for i := 0; i < 45; i++ {
			zhB.WriteString(fmt.Sprintf("序列号%02d无标点超长中文技术参数测试正文", i))
			ascB.WriteString(fmt.Sprintf("ITEM%02dSKU8899XY", i))
		}
		longZH := zhB.String()
		chunksZH := sliceTextWithOverlap(longZH, 180, 45)
		assertChunksValid(t, longZH, 180, chunksZH)

		longASCII := ascB.String()
		chunksASCII := sliceTextWithOverlap(longASCII, 180, 45)
		assertChunksValid(t, longASCII, 180, chunksASCII)

		// Also verify repeated periodic unpunctuated text makes strict bounded chunks without crashing or duplicating
		periodic := strings.Repeat("AB", 400)
		chunksPer := sliceTextWithOverlap(periodic, 150, 40)
		if len(chunksPer) < 5 {
			t.Fatalf("expected >=5 chunks for periodic text, got %d", len(chunksPer))
		}
		for i, c := range chunksPer {
			if len([]rune(c)) > 150 {
				t.Fatalf("periodic chunk %d exceeds 150 runes: %d", i, len([]rune(c)))
			}
			if i > 0 && c == chunksPer[i-1] {
				t.Fatalf("periodic chunk %d duplicates previous chunk", i)
			}
		}
	})

	t.Run("overlap_larger_than_maxRunes_and_exact_unit_size", func(t *testing.T) {
		// Reproduces the prior tailLen == 0 overflow where a unit == maxRunes was forced into overlap tail + doubled chunk.
		u1 := strings.Repeat("A", 120)
		u2 := strings.Repeat("B", 120)
		u3 := strings.Repeat("C", 120)
		src := u1 + "\n" + u2 + "\n" + u3
		chunks := sliceTextWithOverlap(src, 120, 150)
		assertChunksValid(t, src, 120, chunks)
	})
}

func TestRequestEmbedBatchIndexValidation(t *testing.T) {
	makeMockServer := func(handler http.HandlerFunc) *httptest.Server {
		return httptest.NewServer(handler)
	}

	t.Run("out_of_order_valid_indices_mapped_to_matching_inputs", func(t *testing.T) {
		srv := makeMockServer(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []map[string]any{
					{"index": 2, "embedding": []float32{0, 0, 1}},
					{"index": 0, "embedding": []float32{1, 0, 0}},
					{"index": 1, "embedding": []float32{0, 1, 0}},
				},
			})
		})
		defer srv.Close()

		vecs, err := EmbedTexts(context.Background(), EmbedConfig{
			Enabled: true,
			BaseURL: srv.URL,
			Model:   "mock-embed",
		}, []string{"text-0", "text-1", "text-2"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(vecs) != 3 {
			t.Fatalf("expected 3 vecs, got %d", len(vecs))
		}
		if vecs[0][0] != 1 || vecs[1][1] != 1 || vecs[2][2] != 1 {
			t.Fatalf("misaligned vectors after out-of-order response: %+v", vecs)
		}
	})

	badResponses := []struct {
		name string
		data []map[string]any
	}{
		{
			name: "duplicate_index",
			data: []map[string]any{
				{"index": 0, "embedding": []float32{1, 0}},
				{"index": 0, "embedding": []float32{0, 1}},
			},
		},
		{
			name: "negative_index",
			data: []map[string]any{
				{"index": -1, "embedding": []float32{1, 0}},
				{"index": 1, "embedding": []float32{0, 1}},
			},
		},
		{
			name: "out_of_range_index",
			data: []map[string]any{
				{"index": 0, "embedding": []float32{1, 0}},
				{"index": 2, "embedding": []float32{0, 1}},
			},
		},
	}

	for _, tc := range badResponses {
		t.Run(tc.name, func(t *testing.T) {
			srv := makeMockServer(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"data": tc.data})
			})
			defer srv.Close()

			_, err := EmbedTexts(context.Background(), EmbedConfig{
				Enabled: true,
				BaseURL: srv.URL,
				Model:   "mock-embed",
			}, []string{"a", "b"})
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
