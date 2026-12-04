package knowledge

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

const maxEmbedBatchSize = 10

// EmbedConfig configures an OpenAI-compatible multilingual /embeddings endpoint.
type EmbedConfig struct {
	Enabled  bool    `json:"enabled"`
	BaseURL  string  `json:"base_url"`
	APIKey   string  `json:"api_key"`
	Model    string  `json:"model"`
	TopK     int     `json:"top_k"`
	MinScore float64 `json:"min_score"`
}

// IsActive returns true when vector embedding retrieval is enabled and properly configured.
// Note: APIKey may be empty for local runtimes such as Ollama.
func (c EmbedConfig) IsActive() bool {
	return c.Enabled && strings.TrimSpace(c.BaseURL) != "" && strings.TrimSpace(c.Model) != ""
}

// NormalizeL2 returns a unit-length L2-normalized copy of vec.
func NormalizeL2(vec []float32) []float32 {
	if len(vec) == 0 {
		return nil
	}
	var sumSq float64
	for _, v := range vec {
		f := float64(v)
		sumSq += f * f
	}
	if sumSq <= 0 {
		out := make([]float32, len(vec))
		copy(out, vec)
		return out
	}
	invNorm := float32(1.0 / math.Sqrt(sumSq))
	out := make([]float32, len(vec))
	for i, v := range vec {
		out[i] = v * invNorm
	}
	return out
}

// EncodeFloat32 serializes a float32 slice into little-endian bytes for portable SQLite/PostgreSQL storage.
func EncodeFloat32(vec []float32) []byte {
	if len(vec) == 0 {
		return nil
	}
	buf := make([]byte, len(vec)*4)
	for i, v := range vec {
		binary.LittleEndian.PutUint32(buf[i*4:(i+1)*4], math.Float32bits(v))
	}
	return buf
}

// DecodeFloat32 deserializes little-endian bytes back into a float32 slice.
func DecodeFloat32(blob []byte) []float32 {
	if len(blob) == 0 || len(blob)%4 != 0 {
		return nil
	}
	n := len(blob) / 4
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		bits := binary.LittleEndian.Uint32(blob[i*4 : (i+1)*4])
		out[i] = math.Float32frombits(bits)
	}
	return out
}

// DotProduct computes the cosine similarity between two L2-normalized vectors.
func DotProduct(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var sum float64
	for i := range a {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

// EmbedTexts fetches L2-normalized embedding vectors from an OpenAI-compatible /embeddings endpoint.
// Requests are chunked into batches of at most 10 inputs to support DashScope, SiliconFlow, OpenAI, and Ollama.
func EmbedTexts(ctx context.Context, cfg EmbedConfig, texts []string) ([][]float32, error) {
	if !cfg.IsActive() {
		return nil, errors.New("向量模型未启用或缺少接口地址与模型名称")
	}
	if len(texts) == 0 {
		return nil, nil
	}

	endpoint := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/") + "/embeddings"
	modelName := strings.TrimSpace(cfg.Model)
	apiKey := strings.TrimSpace(cfg.APIKey)

	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += maxEmbedBatchSize {
		end := start + maxEmbedBatchSize
		if end > len(texts) {
			end = len(texts)
		}
		batch := make([]string, 0, end-start)
		for _, t := range texts[start:end] {
			clean := strings.TrimSpace(t)
			if clean == "" {
				clean = " "
			}
			batch = append(batch, clean)
		}

		vecs, err := requestEmbedBatch(ctx, endpoint, apiKey, modelName, batch)
		if err != nil {
			return nil, err
		}
		out = append(out, vecs...)
	}
	return out, nil
}

func requestEmbedBatch(ctx context.Context, endpoint, apiKey, modelName string, batch []string) ([][]float32, error) {
	payload, err := json.Marshal(map[string]any{
		"model": modelName,
		"input": batch,
	})
	if err != nil {
		return nil, err
	}

	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(cctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("向量接口请求失败: %w", err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("向量接口 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error,omitempty"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("解析向量接口响应失败: %w", err)
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		return nil, fmt.Errorf("向量接口错误: %s", parsed.Error.Message)
	}
	if len(parsed.Data) != len(batch) {
		return nil, fmt.Errorf("向量返回数量不匹配: 期望 %d，实际 %d", len(batch), len(parsed.Data))
	}

	vecs := make([][]float32, len(batch))
	seen := make([]bool, len(batch))
	for _, item := range parsed.Data {
		if item.Index < 0 || item.Index >= len(batch) {
			return nil, fmt.Errorf("向量索引越界: index=%d (batch=%d)", item.Index, len(batch))
		}
		if seen[item.Index] {
			return nil, fmt.Errorf("向量索引重复: index=%d", item.Index)
		}
		if len(item.Embedding) == 0 {
			return nil, fmt.Errorf("向量维度为空 (index=%d)", item.Index)
		}
		seen[item.Index] = true
		vecs[item.Index] = NormalizeL2(item.Embedding)
	}
	return vecs, nil
}

// TestConnection probes the embedding endpoint with a bilingual test phrase and reports dimension & latency.
func TestConnection(ctx context.Context, cfg EmbedConfig) (dim int, latencyMs int64, err error) {
	probeCfg := cfg
	probeCfg.Enabled = true
	if strings.TrimSpace(probeCfg.BaseURL) == "" || strings.TrimSpace(probeCfg.Model) == "" {
		return 0, 0, errors.New("请先填写向量接口地址 (Base URL) 与模型名称")
	}
	started := time.Now()
	vecs, err := EmbedTexts(ctx, probeCfg, []string{"产品起订量与交期查询 / Product MOQ and lead time inquiry"})
	latencyMs = time.Since(started).Milliseconds()
	if err != nil {
		return 0, latencyMs, err
	}
	if len(vecs) == 0 || len(vecs[0]) == 0 {
		return 0, latencyMs, errors.New("向量接口返回为空")
	}
	return len(vecs[0]), latencyMs, nil
}
