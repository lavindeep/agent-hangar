// Package server is the background program: it keeps this machine in sync and serves the
// dashboard and its API on 127.0.0.1.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/hangar"
)

type Server struct {
	d      *hangar.Hangar
	assets fs.FS
	// hosts returns extra names the dashboard may be opened under, such as the machine's
	// tailnet name when `tailscale serve` forwards to it. It is asked on every request, so
	// `hangar allow` takes effect without a restart.
	hosts func() []string
	token string
	// One change or sync at a time. The engine also holds a file lock against other processes.
	// Other reads take neither, so the dashboard answers while a sync waits on the network.
	// The engine replaces each file whole, so a read sees it before or after a change.
	mu sync.Mutex
}

func New(d *hangar.Hangar, assets fs.FS, hosts func() []string) *Server {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	return &Server{d: d, assets: assets, hosts: hosts, token: hex.EncodeToString(raw)}
}

// Loop syncs when something on this machine changes and when the repository does, until
// ctx ends. It looks at local files every 2 seconds and asks the repository every 60.
func (s *Server) Loop(ctx context.Context) {
	// recheck is when an edit becomes old enough for auto mode to accept. Nothing else
	// would wake the loop for it.
	var recheck time.Time
	sync := func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		report, err := s.d.Sync()
		if err != nil {
			log.Printf("sync failed: %v", err)
		}
		recheck = report.Recheck
	}
	sync()
	synced := s.d.Fingerprint()
	previous := synced
	var changedAt, askedAt time.Time
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		now := time.Now()
		current := s.d.Fingerprint()
		due := false
		if current != synced {
			if changedAt.IsZero() {
				changedAt = now
			}
			// An agent writes a skill in bursts. Wait until two looks in a row match, or
			// 10 seconds, so one edit is one upload.
			due = current == previous || now.Sub(changedAt) > 10*time.Second
		}
		previous = current
		due = due || (!recheck.IsZero() && now.After(recheck))
		if !due && now.Sub(askedAt) >= time.Minute {
			askedAt = now
			due = s.d.RemoteChanged()
		}
		if due {
			sync()
			synced = s.d.Fingerprint()
			previous, changedAt = synced, time.Time{}
		}
	}
}

// hostName is the machine name in a Host header, without its port.
func hostName(host string) string {
	if stripped, _, err := net.SplitHostPort(host); err == nil {
		host = stripped
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.String()
	}
	return host
}

// savedAddress is the only shape a saved name may take, apart from a bare IPv6 address: a host
// name or a bracketed IPv6 address, with an optional scheme, port and trailing slash. Anything
// else, such as a user, a path or a query, allows nothing, because a browser may read it
// differently.
var savedAddress = regexp.MustCompile(`^(?:[a-zA-Z][a-zA-Z0-9+.-]*://)?(?:([a-zA-Z0-9._-]+)|\[([^\]]*)\])(?::[0-9]+)?/?$`)

// AllowedName is the machine name in a name given to hangar allow, or "" when it isn't one. An
// IPv6 address must be one a browser accepts, and is written the way hostName writes it.
func AllowedName(saved string) string {
	address := strings.TrimSpace(saved)
	if match := savedAddress.FindStringSubmatch(address); match != nil {
		if match[1] != "" {
			return hostName(match[1])
		}
		address = match[2]
	}
	ip, err := netip.ParseAddr(address)
	if err != nil || !ip.Is6() || ip.Zone() != "" {
		return ""
	}
	return ip.String()
}

// Loopback reports whether name reaches only this machine. The dashboard always answers to it.
func Loopback(name string) bool {
	return name == "127.0.0.1" || name == "localhost" || name == "::1"
}

// forwardingHeaders are what a proxy such as tailscale serve adds to a request it passes on.
var forwardingHeaders = []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto"}

// forwarded reports whether a proxy passed the request on from another device. Such a
// request carries whatever Host its client sent, so it can't count as this machine.
func forwarded(r *http.Request) bool {
	for _, header := range forwardingHeaders {
		if _, found := r.Header[header]; found {
			return true
		}
	}
	return false
}

func (s *Server) allowedHost(host string, forwarded bool) bool {
	name := hostName(host)
	if Loopback(name) {
		return !forwarded
	}
	for _, allowed := range s.hosts() {
		if saved := AllowedName(allowed); saved != "" && name == saved {
			return true
		}
	}
	return false
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// allows lists each route's method, so a request with another method gets 405.
	allows := map[string]string{}
	get := func(pattern string, handle func(r *http.Request) (any, error)) {
		allows[pattern] = "GET, HEAD"
		mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
			respond(w, handle, r)
		})
	}
	// A post changes something, then answers with the dashboard's new state.
	post := func(pattern string, handle func(r *http.Request) error) {
		allows[pattern] = "POST"
		mux.HandleFunc("POST "+pattern, func(w http.ResponseWriter, r *http.Request) {
			// The token is in the page this server sent. A page from any other site can't
			// read it, and can't send the header without a preflight this server refuses.
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Hangar-Token")), []byte(s.token)) != 1 {
				writeJSON(w, http.StatusForbidden, api.Error{Error: "This page is out of date. Reload it."})
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			respond(w, func(r *http.Request) (any, error) {
				if err := handle(r); err != nil {
					return nil, err
				}
				return s.d.Overview(), nil
			}, r)
		})
	}

	get("/api/overview", func(*http.Request) (any, error) { return s.d.Overview(), nil })
	get("/api/changes/diff", func(r *http.Request) (any, error) {
		return s.d.ChangeDiff(r.URL.Query().Get("id"), r.URL.Query().Get("version"))
	})
	get("/api/history/diff", func(r *http.Request) (any, error) { return s.d.HistoryDiff(r.URL.Query().Get("commit")) })
	get("/api/library/file", func(r *http.Request) (any, error) { return s.d.File(r.URL.Query().Get("path")) })

	postDecision := func(pattern string, decide func([]string, map[string]string) error) {
		post(pattern, func(r *http.Request) error {
			var body struct {
				IDs      []string          `json:"ids"`
				Versions map[string]string `json:"versions"`
			}
			if err := decode(r, &body); err != nil {
				return err
			}
			return decide(body.IDs, body.Versions)
		})
	}
	postDecision("/api/changes/accept", s.d.Accept)
	postDecision("/api/changes/accept-separate", s.d.AcceptSeparate)
	postDecision("/api/changes/discard", s.d.Discard)
	postDecision("/api/changes/keep-local", s.d.KeepLocal)
	post("/api/changes/offer", func(r *http.Request) error {
		var body struct {
			Machine string `json:"machine"`
			Item    string `json:"item"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		return s.d.OfferAgain(body.Machine, body.Item)
	})
	post("/api/history/rollback", func(r *http.Request) error {
		var body struct {
			Commit string `json:"commit"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		return s.d.Rollback(body.Commit)
	})
	post("/api/mode", func(r *http.Request) error {
		var body struct {
			Mode string `json:"mode"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		return s.d.SetMode(body.Mode)
	})
	post("/api/assign/instructions", func(r *http.Request) error {
		var body struct {
			Scope string  `json:"scope"`
			Key   string  `json:"key"`
			File  *string `json:"file"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		file := ""
		if body.File != nil {
			file = *body.File
		}
		return s.d.AssignInstructions(body.Scope, body.Key, file)
	})
	post("/api/assign/only", func(r *http.Request) error {
		var body struct {
			Kind string   `json:"kind"`
			Name string   `json:"name"`
			Only []string `json:"only"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		return s.d.AssignOnly(body.Kind, body.Name, body.Only)
	})
	post("/api/import/files", func(r *http.Request) error {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return errors.New("the dropped files couldn't be read")
		}
		files := map[string][]byte{}
		for _, header := range r.MultipartForm.File["files"] {
			// The browser sends a dropped folder's relative path as the file name.
			name := header.Filename
			if _, params, err := mime.ParseMediaType(header.Header.Get("Content-Disposition")); err == nil && params["filename"] != "" {
				name = params["filename"]
			}
			file, err := header.Open()
			if err != nil {
				return err
			}
			const limit = 8 << 20
			content, err := io.ReadAll(io.LimitReader(file, limit+1))
			file.Close()
			if err != nil {
				return err
			}
			if len(content) > limit {
				return fmt.Errorf("nothing was imported, because %s is larger than 8 MiB", name)
			}
			files[name] = content
		}
		return s.d.ImportFiles(r.FormValue("kind"), r.FormValue("name"), files)
	})
	post("/api/import/link", func(r *http.Request) error {
		var body struct {
			URL string `json:"url"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		_, err := s.d.ImportLink(body.URL)
		return err
	})
	post("/api/sync", func(*http.Request) error {
		report, err := s.d.Sync()
		// Offline, a check finds nothing new, which must not read as "no new changes".
		if err == nil && !report.Online {
			// Named, since the owner may be reading this on another device.
			err = fmt.Errorf("%s couldn't reach the library's repository, so nothing new came in. Check its network, then try again.", s.d.Name())
		}
		return err
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if method := allows[r.URL.Path]; method != "" {
			w.Header().Set("Allow", method)
			writeJSON(w, http.StatusMethodNotAllowed, api.Error{Error: "This address takes only " + method + " requests."})
			return
		}
		writeJSON(w, http.StatusNotFound, api.Error{Error: "There is nothing at this address."})
	})
	mux.HandleFunc("/", s.page)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A page on another site could frame the dashboard and trick the owner into clicking.
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		// A page on another site can make a browser call 127.0.0.1 under its own name.
		// Refusing every name but this machine's stops that.
		if !s.allowedHost(r.Host, forwarded(r)) {
			refusal := fmt.Sprintf("Agent Hangar doesn't answer to %q. Open it at 127.0.0.1.", r.Host)
			if forwarded(r) {
				refusal = fmt.Sprintf("Agent Hangar doesn't answer to %q from another device.", r.Host)
			}
			// Suggest only a name that, once saved, is the name this check compares.
			if name := hostName(r.Host); name != "" && AllowedName(name) == name && !Loopback(name) {
				refusal += " If that name is yours, run this at a terminal on the machine: hangar allow " + name
			}
			writeJSON(w, http.StatusForbidden, api.Error{Error: refusal})
			return
		}
		mux.ServeHTTP(w, r)
	})
}

var tokenMeta = regexp.MustCompile(`<meta name="hangar-token"[^>]*>`)

// page serves the dashboard. index.html gets this run's token, and is never cached, so a
// restart of the program is picked up by a reload.
func (s *Server) page(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	if name != "index.html" {
		info, err := fs.Stat(s.assets, name)
		if err == nil && info.IsDir() {
			// The page loads its files by relative paths, so it only works at the root.
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		if err == nil {
			// The build puts a content hash in each name under assets/, so those never change.
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			http.ServeFileFS(w, r, s.assets, name)
			return
		}
	}
	index, err := fs.ReadFile(s.assets, "index.html")
	if err != nil {
		http.Error(w, "This build of Agent Hangar has no dashboard in it. Build it with `make`, or use the command line: hangar changes", http.StatusNotFound)
		return
	}
	meta := `<meta name="hangar-token" content="` + s.token + `">`
	page := string(index)
	if tokenMeta.MatchString(page) {
		page = tokenMeta.ReplaceAllLiteralString(page, meta)
	} else {
		page = strings.Replace(page, "</head>", meta+"</head>", 1)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	io.WriteString(w, page)
}

func decode(r *http.Request, into any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(into); err != nil {
		return errors.New("the request couldn't be read")
	}
	return nil
}

func respond(w http.ResponseWriter, handle func(r *http.Request) (any, error), r *http.Request) {
	value, err := handle(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, api.Error{Error: sentence(err.Error())})
		return
	}
	writeJSON(w, http.StatusOK, value)
}

// sentence starts a message with a capital and ends it with a full stop. A message that
// starts with a path or a file name keeps its case, since skills/up isn't Skills/up.
func sentence(text string) string {
	if text == "" {
		return text
	}
	if first, _, _ := strings.Cut(text, " "); !strings.ContainsAny(first, "/.") {
		text = strings.ToUpper(text[:1]) + text[1:]
	}
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
