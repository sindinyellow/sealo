package main_test

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type dockerIgnoreRule struct {
	negate  bool
	pattern string
	re      *regexp.Regexp
}

type dockerMatcher struct {
	rules []dockerIgnoreRule
}

func compileDockerGlob(pat string) *regexp.Regexp {
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pat); i++ {
		if i+1 < len(pat) && pat[i] == '*' && pat[i+1] == '*' {
			if i+2 < len(pat) && pat[i+2] == '/' {
				b.WriteString("(?:.*/)?")
				i += 2
				continue
			}
			b.WriteString(".*")
			i++
			continue
		}
		switch pat[i] {
		case '*':
			b.WriteString("[^/]*")
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(pat[i : i+1]))
		}
	}
	b.WriteByte('$')
	return regexp.MustCompile(b.String())
}

func newDockerMatcher(raw string) *dockerMatcher {
	m := &dockerMatcher{}
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		neg := false
		if strings.HasPrefix(trimmed, "!") {
			neg = true
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "!"))
		}
		trimmed = strings.TrimPrefix(trimmed, "./")
		trimmed = strings.TrimPrefix(trimmed, "/")
		trimmed = strings.TrimSuffix(trimmed, "/")
		if trimmed == "" {
			continue
		}
		m.rules = append(m.rules, dockerIgnoreRule{
			negate:  neg,
			pattern: trimmed,
			re:      compileDockerGlob(trimmed),
		})
	}
	return m
}

// matches evaluates .dockerignore rules in order against relPath (last match wins, matching moby/patternmatcher).
func (m *dockerMatcher) matches(relPath string) (ignored bool, lastMatchIdx int) {
	lastMatchIdx = -1
	for idx, r := range m.rules {
		if r.re.MatchString(relPath) {
			ignored = !r.negate
			lastMatchIdx = idx
		}
	}
	return ignored, lastMatchIdx
}

// matchesOrParentMatches models moby/patternmatcher's MatchesOrParentMatches semantics.
func (m *dockerMatcher) matchesOrParentMatches(relPath string) bool {
	relPath = strings.TrimPrefix(path.Clean(filepath.ToSlash(relPath)), "/")
	if relPath == "" || relPath == "." {
		return false
	}
	ignored, leafIdx := m.matches(relPath)
	if ignored {
		return true
	}
	parts := strings.Split(relPath, "/")
	for i := 0; i < len(parts)-1; i++ {
		prefix := strings.Join(parts[:i+1], "/")
		parentIgnored, parentIdx := m.matches(prefix)
		if parentIgnored && parentIdx >= leafIdx {
			return true
		}
	}
	return false
}

// shouldSkipDir mirrors BuildKit fsutil directory pruning: only skip a directory if it is ignored
// and no subsequent negation rule exists after the ignoring rule.
func (m *dockerMatcher) shouldSkipDir(relDir string) bool {
	relDir = strings.TrimPrefix(path.Clean(filepath.ToSlash(relDir)), "/")
	if !m.matchesOrParentMatches(relDir) {
		return false
	}
	_, idx := m.matches(relDir)
	for i := idx + 1; i < len(m.rules); i++ {
		if m.rules[i].negate {
			return false
		}
	}
	return true
}

func TestDockerBuildContextAllowlistAndDockerfileIsolation(t *testing.T) {
	rootDir, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}

	ignoreBytes, err := os.ReadFile(filepath.Join(rootDir, ".dockerignore"))
	if err != nil {
		t.Fatalf("read .dockerignore: %v", err)
	}
	matcher := newDockerMatcher(string(ignoreBytes))

	dockerfileBytes, err := os.ReadFile(filepath.Join(rootDir, "Dockerfile"))
	if err != nil {
		t.Fatalf("read Dockerfile: %v", err)
	}
	dfText := string(dockerfileBytes)

	// 1. Dockerfile must NOT use broad wildcards COPY . . or COPY web/ ./, and must stay single-binary cmd/sealo
	for _, forbidden := range []string{"COPY . .", "COPY web/ ./", "COPY web/ .", "sealo-cloud"} {
		if strings.Contains(dfText, forbidden) {
			t.Fatalf("Dockerfile contains forbidden instruction/reference %q", forbidden)
		}
	}
	for _, requiredCopy := range []string{
		"COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./",
		"COPY web/index.html web/tsconfig.json web/vite.config.ts web/postcss.config.js web/tailwind.config.js ./",
		"COPY web/src ./src",
		"COPY embed.go ./",
		"COPY cmd ./cmd",
		"COPY internal ./internal",
		"COPY --from=web-builder /app/web/dist ./web/dist",
		"./cmd/sealo",
	} {
		if !strings.Contains(dfText, requiredCopy) {
			t.Fatalf("Dockerfile missing explicit allowlist copy or target %q", requiredCopy)
		}
	}

	// 2. Default mount dir, custom root mount dirs, custom subdirs inside cmd/internal/web/src, and secrets MUST be excluded
	mustExclude := []string{
		".env",
		".env.local",
		"data/.jwt_secret",
		"data/sealo.db",
		"data/sealo.db-wal",
		"data/sealo.db-shm",
		"data/sealo.db-journal",
		"data/wa_store.db",
		"data/media/pic.png",
		"data/sentinel_secret.txt",
		"custom_host_mount/.jwt_secret",
		"custom_host_mount/sentinel.txt",
		"custom_host_mount/media/pic.png",
		"cmd/.jwt_secret",
		"cmd/custom_data/.jwt_secret",
		"cmd/custom_data/sealo.db",
		"cmd/data/media/pic.png",
		"internal/.jwt_secret",
		"internal/.env",
		"internal/.env.local",
		"internal/custom_data/.jwt_secret",
		"internal/custom_data/sealo.db-wal",
		"internal/data/media/invoice.png",
		"internal/data/media/nested/doc.pdf",
		"internal/data/sealo.log",
		"internal/secret.db",
		"internal/leak.key",
		"web/custom_mount/.jwt_secret",
		"web/custom_mount/secret.json",
		"web/src/.jwt_secret",
		"web/src/custom_data/.jwt_secret",
		"web/src/data/media/photo.jpg",
		"web/src/leak.pem",
		"web/dist/index.html",
		"web/dist/.keep",
		"web/tests/inbox_regression.test.tsx",
		"web/node_modules/react/index.js",
		"README.md",
	}
	for _, p := range mustExclude {
		if !matcher.matchesOrParentMatches(p) {
			t.Fatalf("expected .dockerignore to exclude %q, but it was allowed", p)
		}
	}

	// 3. All Go and frontend build inputs MUST be allowed (including real tree scan of cmd/, internal/, web/src/)
	mustInclude := []string{
		"go.mod",
		"go.sum",
		"embed.go",
		"cmd/sealo/main.go",
		"internal/core/server/oss_media_test.go",
		"web/package.json",
		"web/pnpm-lock.yaml",
		"web/pnpm-workspace.yaml",
		"web/index.html",
		"web/tsconfig.json",
		"web/vite.config.ts",
		"web/postcss.config.js",
		"web/tailwind.config.js",
		"web/src/main.tsx",
		"web/src/App.tsx",
		"web/src/components/InboxThreeColumn.tsx",
	}
	for _, p := range mustInclude {
		if matcher.matchesOrParentMatches(p) {
			t.Fatalf("expected .dockerignore to allow build input %q, but it was excluded", p)
		}
		if _, err := os.Stat(filepath.Join(rootDir, filepath.FromSlash(p))); err != nil {
			t.Fatalf("required build input %q missing on disk: %v", p, err)
		}
	}
	for _, srcRoot := range []string{"cmd", "internal", "web/src"} {
		absSub := filepath.Join(rootDir, filepath.FromSlash(srcRoot))
		err := filepath.WalkDir(absSub, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(rootDir, p)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			ext := strings.ToLower(filepath.Ext(d.Name()))
			switch ext {
			case ".go", ".html", ".ts", ".tsx", ".css", ".json":
				if matcher.matchesOrParentMatches(relSlash) {
					t.Fatalf("real build input %q was unexpectedly excluded by .dockerignore", relSlash)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk real source dir %s: %v", srcRoot, err)
		}
	}

	// 4. Temp disk-walk check with synthetic standalone persistent trees across default, custom root, and allowlisted source subtrees
	t.Run("temp_tree_walk_filters_synthetic_sentinels", func(t *testing.T) {
		srcTmp := t.TempDir()
		stageTmp := t.TempDir()
		sentinelToken := "DOCKER_CONTEXT_SENTINEL_SECRET_9911"

		writeTmp := func(rel, content string) {
			full := filepath.Join(srcTmp, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatalf("mkdir %s: %v", rel, err)
			}
			if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
				t.Fatalf("write %s: %v", rel, err)
			}
		}

		sentinels := []string{
			".env",
			".env.production",
			"data/.jwt_secret",
			"data/sealo.db",
			"data/sealo.db-wal",
			"data/sealo.db-shm",
			"data/sealo.db-journal",
			"data/wa_store.db",
			"data/media/pic.jpg",
			"my_custom_data/.jwt_secret",
			"my_custom_data/sealo.db",
			"my_custom_data/media/photo.png",
			"my_custom_data/secret_creds.txt",
			"cmd/.jwt_secret",
			"cmd/custom_data/.jwt_secret",
			"cmd/custom_data/sealo.db",
			"cmd/data/media/card.png",
			"internal/.jwt_secret",
			"internal/.env",
			"internal/data/.jwt_secret",
			"internal/data/sealo.db",
			"internal/data/sealo.db-wal",
			"internal/data/wa_store.db",
			"internal/data/sealo.log",
			"internal/data/media/quote.png",
			"internal/data/media/sub/contract.pdf",
			"web/my_custom_mount/secret.json",
			"web/src/.jwt_secret",
			"web/src/data/media/avatar.jpg",
			"web/dist/assets/old.js",
			"web/dist/.keep",
			"web/tests/inbox_regression.test.tsx",
			"web/node_modules/pkg/index.js",
			"web/src/leak.key",
		}
		for _, rel := range sentinels {
			writeTmp(rel, sentinelToken)
		}

		writeTmp("go.mod", "module example.com/sealo\n")
		writeTmp("go.sum", "")
		writeTmp("embed.go", "package sealo\n")
		writeTmp("cmd/sealo/main.go", "package main\n")
		writeTmp("internal/core/server/oss_media_test.go", "package server\n")
		writeTmp("web/package.json", "{}")
		writeTmp("web/pnpm-lock.yaml", "lockfileVersion: '9.0'\n")
		writeTmp("web/pnpm-workspace.yaml", "packages:\n  - .\n")
		writeTmp("web/index.html", "<html/>")
		writeTmp("web/tsconfig.json", "{}")
		writeTmp("web/vite.config.ts", "export default {}\n")
		writeTmp("web/postcss.config.js", "export default {}\n")
		writeTmp("web/tailwind.config.js", "export default {}\n")
		writeTmp("web/src/main.tsx", "export {}\n")

		err := filepath.WalkDir(srcTmp, func(p string, d os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(srcTmp, p)
			if err != nil || rel == "." {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			if d.IsDir() {
				if matcher.shouldSkipDir(relSlash) {
					return filepath.SkipDir
				}
				return nil
			}
			if matcher.matchesOrParentMatches(relSlash) {
				return nil
			}
			dst := filepath.Join(stageTmp, rel)
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(string(data), sentinelToken) {
				t.Fatalf("sentinel file leaked into staged Docker context: %s", relSlash)
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			return os.WriteFile(dst, data, 0o644)
		})
		if err != nil {
			t.Fatalf("walk staged context: %v", err)
		}

		for _, expect := range []string{
			"go.mod",
			"embed.go",
			"cmd/sealo/main.go",
			"internal/core/server/oss_media_test.go",
			"web/package.json",
			"web/src/main.tsx",
		} {
			if _, err := os.Stat(filepath.Join(stageTmp, filepath.FromSlash(expect))); err != nil {
				t.Fatalf("expected %s in staged context: %v", expect, err)
			}
		}
	})
}
