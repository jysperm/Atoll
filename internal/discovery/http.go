package discovery

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	protocolVersion = 1
	poweredBy       = "Atoll (jysperm/Atoll)"

	postsPerPage    = 500
	maxCellsPerList = 256
)

// The documents exchanged, as DISCOVERY.md specifies them.

type NodeInfo struct {
	Domain   string   `json:"domain"`
	Networks []string `json:"networks"`
}

type NodesDocument struct {
	// Version of the protocol; see DISCOVERY.md for when it goes up.
	Version   int        `json:"discovery"`
	PoweredBy string     `json:"powered_by,omitempty"`
	Networks  []string   `json:"networks"`
	Nodes     []NodeInfo `json:"nodes"`
}

type Announcement struct {
	Domain string `json:"domain"`
	// Cells by network.
	Cells map[string][]int `json:"cells,omitempty"`
}

type PostInfo struct {
	ID       string    `json:"id"`
	Modified time.Time `json:"modified"`
	Cells    []int     `json:"cells"`
}

type PostsDocument struct {
	Posts []PostInfo `json:"posts"`
	After string     `json:"after,omitempty"`
}

type Query struct {
	Networks []string   `json:"networks"`
	Vector   string     `json:"vector"`
	Since    *time.Time `json:"since,omitempty"`
	Limit    int        `json:"limit,omitempty"`
}

type Result struct {
	Domain string  `json:"domain"`
	ID     string  `json:"id"`
	Score  float64 `json:"score"`
}

type ResultsDocument struct {
	Results []Result `json:"results"`
}

// Handler serves the part of the index other instances use, under /discovery/.
func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /discovery/nodes.json", s.handleNodes)
	mux.HandleFunc("GET /discovery/posts.json", s.handlePosts)
	mux.HandleFunc("POST /discovery/announce", s.handleAnnounce)
	mux.HandleFunc("POST /discovery/search", s.handleSearch)
	return mux
}

func (s *Service) handleNodes(w http.ResponseWriter, r *http.Request) {
	key, ok := parseKey(r.URL.Query().Get("near"))
	if !ok {
		s.fail(w, errBadRequest)
		return
	}
	doc := NodesDocument{Version: protocolVersion, PoweredBy: poweredBy, Networks: s.networkIDs(), Nodes: []NodeInfo{}}
	for _, n := range s.table.closest(key, "", maxNodesPerAnswer) {
		doc.Nodes = append(doc.Nodes, NodeInfo{Domain: n.domain, Networks: n.networks})
	}
	s.answer(w, http.StatusOK, doc)
}

func (s *Service) handlePosts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	cells := parseInts(q.Get("cells"))
	doc, err := s.ownList(r.Context(), q.Get("network"), cells[:min(len(cells), maxCellsPerList)], q.Get("after"))
	if err != nil {
		s.fail(w, err)
		return
	}
	s.answer(w, http.StatusOK, doc)
}

func (s *Service) handleAnnounce(w http.ResponseWriter, r *http.Request) {
	var a Announcement
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&a); err != nil {
		s.fail(w, errBadRequest)
		return
	}
	domain, err := s.normalize(a.Domain)
	if err != nil || domain == s.domain {
		s.fail(w, errBadRequest)
		return
	}
	if err := s.accept(r.Context(), domain, a.Cells); err != nil {
		s.fail(w, err)
		return
	}
	if !s.table.has(domain) {
		s.greet(domain)
	}
	s.Options.Wake()
	s.answer(w, http.StatusAccepted, struct{}{})
}

func (s *Service) handleSearch(w http.ResponseWriter, r *http.Request) {
	var q Query
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&q); err != nil {
		s.fail(w, errBadRequest)
		return
	}
	doc, err := s.searchKept(r.Context(), q)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.answer(w, http.StatusOK, doc)
}

func (s *Service) answer(w http.ResponseWriter, status int, doc any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(doc)
}

func (s *Service) fail(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, errBadRequest):
		status = http.StatusBadRequest
	case errors.Is(err, errNoNetwork):
		status = http.StatusNotFound
	default:
		s.warn("answer a request", err)
		err = errors.New("internal error")
	}
	s.answer(w, status, map[string]string{"error": err.Error()})
}

func parseInts(s string) []int {
	var out []int
	for _, p := range strings.Split(s, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(p)); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func jsonInts(list []int) string {
	b, _ := json.Marshal(list)
	if list == nil {
		return "[]"
	}
	return string(b)
}

func lastPart(url string) string { return url[strings.LastIndex(url, "/")+1:] }
