package server

import (
	"io"
	"net/http"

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
	ctx := r.Context()
	if who, ok := s.credential(r); ok && who.agent != "" {
		ctx = app.ByAgent(ctx)
	} else if ok && op.Name == "timeline_get" {
		s.app.SawTimeline(ctx)
	}
	out, err := op.Call(ctx, body)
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
