// Command server is a stand-in for the part of Proton's API that
// proton-filter uses, for recording the demo GIFs. It keeps filters in memory,
// seeded from seed/, listens on the loopback address only and exits after
// -ttl. It is not part of the released program.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed seed/*.sieve
var seedFS embed.FS

type filter struct {
	ID       string `json:"ID"`
	Name     string `json:"Name"`
	Status   int    `json:"Status"`
	Priority int    `json:"Priority"`
	Version  int    `json:"Version"`
	Sieve    string `json:"Sieve"`
}

type store struct {
	mu      sync.Mutex
	filters []filter
	next    int
	tokens  int

	// Signing in with a QR code: the code counts as scanned and approved
	// approveAfter after it was asked for.
	approveAfter time.Duration
	forkAt       time.Time
}

func (s *store) add(name, sieve string, status int) filter {
	s.next++
	f := filter{ID: "demo-filter-" + strconv.Itoa(s.next), Name: name, Status: status, Priority: s.next, Version: 2, Sieve: sieve}
	s.filters = append(s.filters, f)
	return f
}

func (s *store) find(id string) int {
	for i, f := range s.filters {
		if f.ID == id {
			return i
		}
	}
	return -1
}

func reply(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]any{"Code": status * 10, "Error": msg})
}

func (s *store) handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("POST /auth/v4/refresh", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.tokens++
		n := s.tokens
		s.mu.Unlock()
		reply(w, 200, map[string]any{
			"Code": 1000, "UID": "demo-uid", "TokenType": "Bearer",
			"AccessToken":  "demo-access-" + strconv.Itoa(n),
			"RefreshToken": "demo-refresh-" + strconv.Itoa(n),
		})
	})

	mux.HandleFunc("POST /auth/v4/sessions", func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{
			"Code": 1000, "UID": "demo-anon-uid", "TokenType": "Bearer",
			"AccessToken": "demo-anon-access", "RefreshToken": "demo-anon-refresh",
		})
	})
	mux.HandleFunc("GET /auth/v4/sessions/forks", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.forkAt = time.Now()
		s.mu.Unlock()
		reply(w, 200, map[string]any{"Code": 1000, "Selector": "demo-selector", "UserCode": "7KQ4M2XD"})
	})
	mux.HandleFunc("GET /auth/v4/sessions/forks/{selector}", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		waited := time.Since(s.forkAt)
		s.mu.Unlock()
		if r.PathValue("selector") != "demo-selector" || waited < s.approveAfter {
			fail(w, 422, "The code has not been approved yet")
			return
		}
		reply(w, 200, map[string]any{
			"Code": 1000, "UID": "demo-uid", "TokenType": "Bearer",
			"AccessToken": "demo-access-0", "RefreshToken": "demo-refresh-0",
		})
	})

	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer demo-access-") {
				fail(w, 401, "Invalid access token")
				return
			}
			h(w, r)
		}
	}
	read := func(w http.ResponseWriter, r *http.Request) (filter, bool) {
		var in filter
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
			fail(w, 400, "Bad request")
			return in, false
		}
		return in, true
	}

	mux.HandleFunc("GET /core/v4/users", authed(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, 200, map[string]any{"Code": 1000, "User": map[string]any{"Name": "demo"}})
	}))
	mux.HandleFunc("DELETE /auth/v4", authed(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"Code": 1000})
	}))
	mux.HandleFunc("GET /mail/v4/filters", authed(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		out := append([]filter{}, s.filters...)
		sort.Slice(out, func(i, j int) bool { return out[i].Priority < out[j].Priority })
		reply(w, 200, map[string]any{"Code": 1000, "Filters": out})
	}))
	mux.HandleFunc("PUT /mail/v4/filters/check", authed(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 200, map[string]any{"Code": 1000, "Issues": []any{}})
	}))
	mux.HandleFunc("POST /mail/v4/messages/apply-filters", authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ FilterIDs []string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
			fail(w, 400, "Bad request")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for _, id := range in.FilterIDs {
			if s.find(id) < 0 {
				fail(w, 404, "Filter does not exist")
				return
			}
		}
		reply(w, 200, map[string]any{"Code": 1000})
	}))
	mux.HandleFunc("POST /mail/v4/filters", authed(func(w http.ResponseWriter, r *http.Request) {
		in, ok := read(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		reply(w, 200, map[string]any{"Code": 1000, "Filter": s.add(in.Name, in.Sieve, in.Status)})
	}))
	mux.HandleFunc("PUT /mail/v4/filters/order", authed(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ FilterIDs []string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in); err != nil {
			fail(w, 400, "Bad request")
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		for n, id := range in.FilterIDs {
			i := s.find(id)
			if i < 0 {
				fail(w, 404, "Filter does not exist")
				return
			}
			s.filters[i].Priority = n + 1
		}
		reply(w, 200, map[string]any{"Code": 1000})
	}))
	mux.HandleFunc("PUT /mail/v4/filters/{id}/{action}", authed(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := s.find(r.PathValue("id"))
		status, known := map[string]int{"enable": 1, "disable": 0}[r.PathValue("action")]
		if i < 0 || !known {
			fail(w, 404, "Filter does not exist")
			return
		}
		s.filters[i].Status = status
		reply(w, 200, map[string]any{"Code": 1000})
	}))
	mux.HandleFunc("PUT /mail/v4/filters/{id}", authed(func(w http.ResponseWriter, r *http.Request) {
		in, ok := read(w, r)
		if !ok {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		i := s.find(r.PathValue("id"))
		if i < 0 {
			fail(w, 404, "Filter does not exist")
			return
		}
		// Proton turns a filter on when it is updated, whatever status is sent.
		s.filters[i].Name, s.filters[i].Sieve, s.filters[i].Status = in.Name, in.Sieve, 1
		reply(w, 200, map[string]any{"Code": 1000, "Filter": s.filters[i]})
	}))
	mux.HandleFunc("DELETE /mail/v4/filters/{id}", authed(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		i := s.find(r.PathValue("id"))
		if i < 0 {
			fail(w, 404, "Filter does not exist")
			return
		}
		s.filters = append(s.filters[:i], s.filters[i+1:]...)
		reply(w, 200, map[string]any{"Code": 1000})
	}))
	return mux
}

func main() {
	port := flag.Int("port", 0, "port on 127.0.0.1 (0 picks a free one)")
	ttl := flag.Duration("ttl", 2*time.Minute, "exit after this long")
	approve := flag.Duration("approve-after", 4*time.Second, "how long a login code waits before it counts as scanned")
	flag.Parse()

	s := &store{approveAfter: *approve}
	entries, err := seedFS.ReadDir("seed")
	if err != nil {
		log.Fatal(err)
	}
	for _, e := range entries { // sorted by name
		data, err := seedFS.ReadFile("seed/" + e.Name())
		if err != nil {
			log.Fatal(err)
		}
		s.add(strings.TrimSuffix(e.Name(), ".sieve"), string(data), 1)
	}

	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("listening on %s", ln.Addr())
	go func() { time.Sleep(*ttl); os.Exit(0) }()
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.Serve(ln))
}
