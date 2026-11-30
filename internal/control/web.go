package control

import (
	"embed"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:web/dist
var webAssets embed.FS

//go:embed install_agent.sh
var installAgentScript []byte

//go:embed install_agent.ps1
var installAgentPs1 []byte

//go:embed install_worker.sh
var installWorkerScript []byte

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	clean := path.Clean(r.URL.Path)
	if clean == "." || clean == "/" {
		clean = "/index.html"
	}
	filePath := strings.TrimPrefix(clean, "/")
	data, err := webAssets.ReadFile("web/dist/" + filePath)
	if err != nil {
		data, err = webAssets.ReadFile("web/dist/index.html")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "frontend assets are missing")
			return
		}
		filePath = "index.html"
	}
	contentType := mime.TypeByExtension(path.Ext(filePath))
	if contentType == "" {
		contentType = "text/html; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	if strings.HasPrefix(filePath, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	_, _ = w.Write(data)
}

func (s *Server) handleInstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-sh; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(installAgentScript)
}

func (s *Server) handleInstallAgentPs1(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(installAgentPs1)
}

func (s *Server) handleWorkerInstallScript(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/x-sh; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(installWorkerScript)
}
