package server

import (
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

// StaticHandler 托管 embed.FS 中的前端构建产物，优先返回 .br/.gz 预压缩文件，并支持 SPA 路由回退。
func StaticHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.NotFound(w, r)
			return
		}
		cleanPath := path.Clean("/" + r.URL.Path)
		if cleanPath == "/" {
			cleanPath = "/index.html"
		}
		rel := strings.TrimPrefix(cleanPath, "/")

		if serveEmbeddedFile(w, r, fsys, rel) {
			return
		}
		// 对非 API 且不含文件扩展名的前端路由，回退到 index.html
		if !strings.HasPrefix(cleanPath, "/api/") && !strings.Contains(path.Base(cleanPath), ".") {
			if serveEmbeddedFile(w, r, fsys, "index.html") {
				return
			}
		}
		http.NotFound(w, r)
	})
}

func serveEmbeddedFile(w http.ResponseWriter, r *http.Request, fsys fs.FS, rel string) bool {
	info, err := fs.Stat(fsys, rel)
	if err != nil || info.IsDir() {
		return false
	}

	contentType := detectMimeType(rel)
	acceptEnc := r.Header.Get("Accept-Encoding")
	target := rel
	encoding := ""

	if strings.Contains(acceptEnc, "br") {
		if _, err := fs.Stat(fsys, rel+".br"); err == nil {
			target = rel + ".br"
			encoding = "br"
		}
	}
	if encoding == "" && strings.Contains(acceptEnc, "gzip") {
		if _, err := fs.Stat(fsys, rel+".gz"); err == nil {
			target = rel + ".gz"
			encoding = "gzip"
		}
	}

	f, err := fsys.Open(target)
	if err != nil {
		return false
	}
	defer f.Close()

	if contentType != "" {
		w.Header().Set("Content-Type", contentType)
	}
	if encoding != "" {
		w.Header().Set("Content-Encoding", encoding)
		w.Header().Add("Vary", "Accept-Encoding")
	}
	if strings.HasPrefix(rel, "assets/") && rel != "assets/default-wallpaper.webp" {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else if rel == "index.html" || rel == "sw.js" {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		stat, _ := f.Stat()
		modTime := info.ModTime()
		if stat != nil {
			modTime = stat.ModTime()
		}
		http.ServeContent(w, r, path.Base(rel), modTime, rs)
		return true
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return false
	}
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
	return true
}

func detectMimeType(rel string) string {
	ext := strings.ToLower(filepath.Ext(rel))
	switch ext {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".ico":
		return "image/x-icon"
	case ".json":
		return "application/json; charset=utf-8"
	case ".webmanifest":
		return "application/manifest+json; charset=utf-8"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	default:
		if ct := mime.TypeByExtension(ext); ct != "" {
			return ct
		}
		return "application/octet-stream"
	}
}
