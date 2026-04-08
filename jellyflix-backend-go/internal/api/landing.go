package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

var webDistPath = findWebDist()

func findWebDist() string {
	candidates := []string{
		"web/dist",
		"./web/dist",
		"/app/web/dist",
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			abs, _ := filepath.Abs(p)
			return abs
		}
	}
	return ""
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if webDistPath == "" {
		s.writePlaceholderHTML(w)
		return
	}

	path := strings.TrimSpace(r.URL.Path)
	if path == "" {
		path = "/"
	}

	if strings.HasPrefix(path, "/web") {
		target := strings.TrimPrefix(path, "/web")
		if target == "" {
			target = "/"
		}
		if rawQuery := strings.TrimSpace(r.URL.RawQuery); rawQuery != "" {
			target += "?" + rawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}

	if path == "/" || !strings.Contains(filepath.Base(path), ".") {
		s.serveWebAsset(w, r, "/index.html")
		return
	}

	s.serveWebAsset(w, r, path)
}

func (s *Server) handleWebPlaceholder(w http.ResponseWriter, r *http.Request) {
	s.handleRoot(w, r)
}

func (s *Server) serveWebAsset(w http.ResponseWriter, r *http.Request, assetPath string) {
	if webDistPath == "" {
		s.writePlaceholderHTML(w)
		return
	}

	cleanPath := filepath.Clean(strings.TrimPrefix(assetPath, "/"))
	if strings.HasPrefix(cleanPath, "..") {
		http.NotFound(w, r)
		return
	}

	fullPath := filepath.Join(webDistPath, cleanPath)
	info, err := os.Stat(fullPath)
	if err != nil {
		if !strings.Contains(cleanPath, ".") {
			s.serveWebAsset(w, r, "/index.html")
			return
		}
		http.NotFound(w, r)
		return
	}

	if info.IsDir() {
		s.serveWebAsset(w, r, "/index.html")
		return
	}

	ext := strings.ToLower(filepath.Ext(cleanPath))
	contentTypes := map[string]string{
		".html":  "text/html; charset=utf-8",
		".js":    "application/javascript",
		".mjs":   "application/javascript",
		".css":   "text/css",
		".json":  "application/json",
		".svg":   "image/svg+xml",
		".png":   "image/png",
		".jpg":   "image/jpeg",
		".jpeg":  "image/jpeg",
		".webp":  "image/webp",
		".gif":   "image/gif",
		".ico":   "image/x-icon",
		".woff":  "font/woff",
		".woff2": "font/woff2",
		".ttf":   "font/ttf",
	}
	if ct, ok := contentTypes[ext]; ok {
		w.Header().Set("Content-Type", ct)
	}

	if strings.Contains(cleanPath, ".") && !strings.HasSuffix(cleanPath, ".html") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}

	http.ServeFile(w, r, fullPath)
}

func (s *Server) writePlaceholderHTML(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	html := strings.ReplaceAll(`<!doctype html>
<html lang="pt-BR">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Jellyflix</title>
  <style>
    :root { color-scheme: dark; --bg: #080808; --panel: #141414; --line: rgba(255,255,255,.08); --text: #fff; --muted: rgba(255,255,255,.6); --accent: #e50914; }
    * { box-sizing: border-box; }
    body { margin: 0; min-height: 100vh; display: grid; place-items: center; padding: 24px; font: 16px/1.5 "Segoe UI", system-ui, sans-serif; color: var(--text); background: radial-gradient(circle at top, rgba(229,9,20,.18), transparent 36%), linear-gradient(180deg, #0d1017 0%, var(--bg) 100%); }
    main { width: min(640px, 100%); padding: 32px; border: 1px solid var(--line); border-radius: 20px; background: linear-gradient(180deg, rgba(18,20,26,.94), rgba(12,13,18,.98)); box-shadow: 0 28px 80px rgba(0,0,0,.45); }
    .eyebrow { display: inline-flex; padding: 6px 10px; border-radius: 999px; background: rgba(229,9,20,.14); color: #ff6b74; font-size: 12px; font-weight: 600; letter-spacing: .08em; text-transform: uppercase; }
    h1 { margin: 16px 0 12px; font-size: clamp(32px, 6vw, 52px); line-height: 1.05; }
    p { margin: 0 0 12px; color: var(--muted); }
    code { padding: 2px 6px; border-radius: 8px; background: rgba(255,255,255,.06); color: var(--text); }
  </style>
</head>
<body>
  <main>
    <span class="eyebrow">Jellyflix</span>
    <h1>Backend Go ativo.</h1>
    <p>API rodando em <code>%s</code></p>
    <p>Frontend será servido aqui quando o build do web for incluído.</p>
  </main>
</body>
</html>`, "%s", s.cfg.PublishedServerURL)
	_, _ = w.Write([]byte(html))
}
