package server

import (
	"io"
	"net/http"
	"strings"

	"github.com/jysperm/Atoll/internal/app"
)

func (s *Server) handleOp(w http.ResponseWriter, r *http.Request) {
	op := s.ops.Get(r.PathValue("op"))
	if op == nil {
		writeError(w, http.StatusNotFound, "no such operation")
		return
	}
	if op.Public {
		if !s.limit(w, r, "public", 300) {
			return
		}
	} else if !s.isOwner(r) {
		writeError(w, http.StatusUnauthorized, "sign in first")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "request too large")
		return
	}
	out, err := op.Call(r.Context(), body)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, app.MaxMediaSize+1<<20)
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "send the file as multipart field \"file\"")
		return
	}
	defer file.Close()
	media, err := s.app.SaveMedia(r.Context(), file, r.FormValue("alt"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, media)
}

// handleProxy fetches media from another instance on the owner's behalf.
// Media of restricted items needs a signed request, which a browser cannot make.
func (s *Server) handleProxy(w http.ResponseWriter, r *http.Request) {
	res, err := s.app.FetchMedia(r.Context(), r.URL.Query().Get("url"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer res.Body.Close()
	contentType := res.Header.Get("Content-Type")
	kind, _, _ := strings.Cut(contentType, "/")
	if res.StatusCode != http.StatusOK || (kind != "image" && kind != "video" && kind != "audio") || strings.Contains(contentType, "svg") {
		writeError(w, http.StatusBadGateway, "the media could not be loaded")
		return
	}
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("Cache-Control", "private, max-age=86400")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if n := res.Header.Get("Content-Length"); n != "" {
		h.Set("Content-Length", n)
	}
	io.Copy(w, io.LimitReader(res.Body, app.MaxMediaSize))
}
