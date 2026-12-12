// Package server is the background program: it keeps this machine in sync and serves the
// dashboard and its API on 127.0.0.1.
package server

import (
	"context"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/netip"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/lavindeep/agent-hangar/internal/api"
	"github.com/lavindeep/agent-hangar/internal/hangar"
)

type Server struct {
	d      *hangar.Hangar
	assets fs.FS
	// pairing reads who may use the dashboard from another device, or nil when it isn't shared,
	// and change saves a change to that. Both go to config.json on every call, so the owner's
	// commands take effect without a restart.
	pairing func() *Pairing
	change  func(func(*Pairing) error) error
	token   string
	// One change or sync at a time. The engine also holds a file lock against other processes.
	// Other reads take neither, so the dashboard answers while a sync waits on the network.
	// The engine replaces each file whole, so a read sees it before or after a change.
	mu sync.Mutex
}

func New(d *hangar.Hangar, assets fs.FS, pairing func() *Pairing, change func(func(*Pairing) error) error) *Server {
	return &Server{d: d, assets: assets, pairing: pairing, change: change, token: hex.EncodeToString(random(24))}
}

// Loop syncs when something on this machine changes and when the repository does, until
// ctx ends or this setup goes away. It looks at local files every 2 seconds and asks
// the repository every 60.
func (s *Server) Loop(ctx context.Context) {
	if ctx.Err() != nil || s.d.CheckSetup() != nil || s.d.Updated() {
		return
	}
	ctx, stop := context.WithCancel(ctx)
	// Keep checking Git while a local sync waits for a push, and keep
	// watching edits while another machine asks about a program update.
	remote := make(chan struct{}, 1)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		check := time.NewTicker(2 * time.Second)
		defer check.Stop()
		defer s.d.StopUpdates()
		var next time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-check.C:
				if now.Before(next) && !s.d.WaitingForUpdate() {
					continue
				}
				next = now.Add(time.Minute)
			}
			changed, err := s.remoteChanged(ctx, check.C)
			if err != nil {
				return
			}
			if changed {
				select {
				case remote <- struct{}{}:
				default:
				}
			}
		}
	}()
	defer func() { stop(); <-finished }()
	// A deferred sync or an edit waiting for auto mode needs another look even
	// when no files change.
	var recheck time.Time
	sync := func() {
		// A dashboard action might itself be waiting for the command stopping the
		// service. Try again on the next tick so shutdown never waits behind it.
		if !s.mu.TryLock() {
			recheck = time.Now()
			return
		}
		defer s.mu.Unlock()
		report, err := s.d.SyncContext(ctx)
		if err != nil && ctx.Err() == nil {
			log.Printf("sync failed: %v", err)
		}
		recheck = report.Recheck
	}
	// An edit made while Git pushes a report hasn't been scanned yet. Compare
	// the next look with the files from before the sync.
	synced := s.d.Fingerprint()
	sync()
	previous := synced
	var changedAt time.Time
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if ctx.Err() != nil {
			return
		}
		if err := s.d.CheckSetup(); err != nil {
			log.Printf("stopping the dashboard: %v", err)
			return
		}
		if s.d.Updated() {
			return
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
		select {
		case <-remote:
			due = true
		default:
		}
		if due {
			sync()
			synced, changedAt = current, time.Time{}
		}
	}
}

// The remote check can outlast a setup. Keep checking its identity while git waits.
func (s *Server) remoteChanged(ctx context.Context, ticks <-chan time.Time) (bool, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	result := make(chan bool)
	go func() { result <- s.d.RemoteChanged(ctx) }()
	for {
		select {
		case changed := <-result:
			return changed, ctx.Err()
		case <-ticks:
			if err := s.d.CheckSetup(); err != nil {
				cancel()
				<-result
				return false, err
			}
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

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	// Pairing happens before a device has a page token. Only the dashboard's
	// own page should be able to spend a pairing attempt from a browser.
	pair := http.NewCrossOriginProtection().Handler(http.HandlerFunc(s.pair))
	// allows lists each route's method, so a request with another method gets 405.
	allows := map[string]string{}
	get := func(pattern string, handle func(r *http.Request) (any, error)) {
		allows[pattern] = "GET, HEAD"
		mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
			s.respond(w, handle, r)
		})
	}
	// A post changes something, then answers with the dashboard's new state.
	postResult := func(pattern string, handle func(*http.Request) (any, error)) {
		allows[pattern] = "POST"
		mux.HandleFunc("POST "+pattern, func(w http.ResponseWriter, r *http.Request) {
			// The token is in the page this server sent. A page from any other site can't
			// read it, and can't send the header without a preflight this server refuses.
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Hangar-Token")), []byte(s.token)) != 1 {
				writeJSON(w, http.StatusForbidden, api.Error{Error: "This page is out of date. Reload it."})
				return
			}
			s.respond(w, func(r *http.Request) (any, error) {
				s.mu.Lock()
				defer s.mu.Unlock()
				return handle(r)
			}, r)
		})
	}
	post := func(pattern string, handle func(*http.Request) error) {
		postResult(pattern, func(r *http.Request) (any, error) {
			if err := handle(r); err != nil {
				return nil, err
			}
			return s.d.Overview(), nil
		})
	}

	get("/api/overview", func(*http.Request) (any, error) { return s.d.Overview(), nil })
	get("/api/dashboard", func(r *http.Request) (any, error) {
		info, err := s.d.DashboardFiles()
		if err != nil || s.pairing == nil {
			return info, err
		}
		if pairing := s.pairing(); pairing != nil {
			info.Shared = true
			current := deviceIndex(r, pairing)
			for i, device := range pairing.Devices {
				info.Devices = append(info.Devices, api.PairedDevice{Name: device.Name, Paired: device.Paired, Current: i == current})
			}
		}
		return info, nil
	})
	get("/api/self", func(*http.Request) (any, error) { return api.Self{Self: s.d.MachineID()}, nil })
	get("/api/changes/diff", func(r *http.Request) (any, error) {
		return s.d.ChangeDiff(r.URL.Query().Get("id"), r.URL.Query().Get("version"))
	})
	get("/api/history/diff", func(r *http.Request) (any, error) { return s.d.HistoryDiff(r.URL.Query().Get("commit")) })
	get("/api/library/file", func(r *http.Request) (any, error) { return s.d.File(r.URL.Query().Get("path")) })

	type decision struct {
		IDs      []string          `json:"ids"`
		Versions map[string]string `json:"versions"`
		Head     string            `json:"head"`
	}
	postDecision := func(pattern string, decide func(decision) error) {
		post(pattern, func(r *http.Request) error {
			var body decision
			if err := decode(r, &body); err != nil {
				return err
			}
			for _, id := range body.IDs {
				if body.Versions[id] == "" {
					return errors.New("refresh the dashboard and review these changes again")
				}
			}
			return decide(body)
		})
	}
	postDecision("/api/changes/accept", func(b decision) error {
		return s.d.AcceptAt(b.Head, b.IDs, b.Versions, false)
	})
	postDecision("/api/changes/accept-separate", func(b decision) error {
		return s.d.AcceptAt(b.Head, b.IDs, b.Versions, true)
	})
	postDecision("/api/changes/discard", func(b decision) error { return s.d.Discard(b.IDs, b.Versions) })
	postDecision("/api/changes/keep-local", func(b decision) error { return s.d.KeepLocal(b.IDs, b.Versions) })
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
			Head   string `json:"head"`
			Commit string `json:"commit"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		return s.d.RollbackAt(body.Head, body.Commit)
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
			Scope     string            `json:"scope"`
			Key       string            `json:"key"`
			File      string            `json:"file"`
			Head      string            `json:"head"`
			Overrides map[string]string `json:"overrides"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		return s.d.AssignInstructionsAt(body.Head, body.Scope, body.Key, body.File, body.Overrides)
	})
	post("/api/assign/only", func(r *http.Request) error {
		var body struct {
			Kind string   `json:"kind"`
			Name string   `json:"name"`
			Only []string `json:"only"`
			Head string   `json:"head"`
		}
		if err := decode(r, &body); err != nil {
			return err
		}
		return s.d.AssignOnlyAt(body.Head, body.Kind, body.Name, body.Only)
	})
	post("/api/import/files", func(r *http.Request) error {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return errors.New("the dropped files couldn't be read")
		}
		headers := r.MultipartForm.File["files"]
		manifest := r.MultipartForm.Value["paths"]
		var paths []string
		if len(manifest) != 1 || json.Unmarshal([]byte(manifest[0]), &paths) != nil || len(paths) != len(headers) {
			return errors.New("the dropped files couldn't be matched to their names. Reload the dashboard and drop them again")
		}
		files := map[string][]byte{}
		for i, header := range headers {
			name := paths[i]
			if _, exists := files[name]; exists {
				return fmt.Errorf("%q was dropped more than once. Rename one copy and drop the files again", name)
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
	postResult("/api/import/link", func(r *http.Request) (any, error) {
		var body struct {
			URL string `json:"url"`
		}
		if err := decode(r, &body); err != nil {
			return nil, err
		}
		name, err := s.d.ImportLink(body.URL)
		if err != nil {
			return nil, err
		}
		return api.LinkImport{Overview: s.d.Overview(), ImportedSkill: name}, nil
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
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { s.page(w, r, s.token) })

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// A page on another site could frame the dashboard and trick the owner into clicking.
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'none'")
		if s.stale(w) {
			return
		}
		// A page on another site can make a browser call 127.0.0.1 under its own name, and a
		// request through Tailscale comes from another device. Neither is this machine, so
		// each needs the cookie of a paired device.
		if !local(r) {
			pairing := s.pairing()
			switch {
			case pairing == nil:
				writeJSON(w, http.StatusForbidden, api.Error{Error: fmt.Sprintf("Agent Hangar doesn't answer to %q. Open it at 127.0.0.1 on the machine. To use it from another device, run this at a terminal on the machine: hangar share", r.Host)})
				return
			case deviceIndex(r, pairing) >= 0:
			case r.Method == http.MethodPost && r.URL.Path == "/pair":
				pair.ServeHTTP(w, r)
				return
			case strings.HasPrefix(r.URL.Path, "/api/"):
				writeJSON(w, http.StatusUnauthorized, api.Error{Error: "This device isn't paired with Agent Hangar."})
				return
			default:
				// The pairing page is the dashboard's own page without its token.
				s.page(w, r, "")
				return
			}
		}
		mux.ServeHTTP(w, r)
	})
}

var tokenMeta = regexp.MustCompile(`<meta name="hangar-token"[^>]*>`)

// page serves the dashboard. index.html gets this run's token, and is never cached, so a
// restart of the program is picked up by a reload.
func (s *Server) page(w http.ResponseWriter, r *http.Request, token string) {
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
	meta := `<meta name="hangar-token" content="` + token + `">`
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

func (s *Server) stale(w http.ResponseWriter) bool {
	if s.d == nil || s.d.CheckSetup() == nil {
		return false
	}
	writeJSON(w, http.StatusServiceUnavailable, api.Error{Error: "This dashboard is out of date. Restart Agent Hangar."})
	return true
}

func (s *Server) respond(w http.ResponseWriter, handle func(r *http.Request) (any, error), r *http.Request) {
	value, err := handle(r)
	// An unlocked read may have seen the clone of a replacement setup.
	if s.stale(w) {
		return
	}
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
		_, size := utf8.DecodeRuneInString(text)
		text = strings.ToUpper(text[:size]) + text[size:]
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
