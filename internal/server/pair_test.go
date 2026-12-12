package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
)

// sharedDashboard is a server whose pairings a test holds in memory. A nil pairing means the
// dashboard isn't shared.
type sharedDashboard struct {
	pairing *Pairing
	handler http.Handler
	token   string
}

func newSharedDashboard(pairing *Pairing) *sharedDashboard {
	d := &sharedDashboard{pairing: pairing}
	assets := fstest.MapFS{"index.html": {Data: []byte(`<html><head><meta name="hangar-token" content=""></head></html>`)}}
	s := New(nil, assets, func() *Pairing { return d.pairing }, func(change func(*Pairing) error) error {
		if d.pairing == nil {
			return errors.New("not shared")
		}
		return change(d.pairing)
	})
	d.handler, d.token = s.Handler(), s.token
	return d
}

// code makes a waiting code, as hangar pair does.
func (d *sharedDashboard) code() string {
	code, waiting := NewCode()
	d.pairing.Code = waiting
	return code
}

func (d *sharedDashboard) send(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	d.handler.ServeHTTP(w, r)
	return w
}

// remote sends a request the way Tailscale Serve passes one on: with the Host its client chose
// and an X-Forwarded-Host header.
func (d *sharedDashboard) remote(method, path, host, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = host
	r.Header.Set("X-Forwarded-Host", host)
	r.Header.Set("User-Agent", "Mozilla/5.0 (iPhone; CPU iPhone OS 26_1 like Mac OS X)")
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	return d.send(r)
}

func (d *sharedDashboard) pairWith(code string) *httptest.ResponseRecorder {
	return d.remote("POST", "/pair", "box.tail1234.ts.net", `{"code": "`+code+`"}`)
}

func TestAnotherDeviceGetsOnlyThePairingPageUntilItPairs(t *testing.T) {
	d := newSharedDashboard(&Pairing{})
	code := d.code()
	// Tailscale passes on whatever Host the device sent, so a device may claim to be this machine.
	for _, host := range []string{"box.tail1234.ts.net", "127.0.0.1:4747", "localhost"} {
		for _, path := range []string{"/api/overview", "/api/dashboard", "/api/changes/diff?id=x", "/api/missing"} {
			if w := d.remote("GET", path, host, ""); w.Code != http.StatusUnauthorized {
				t.Errorf("GET %s as %s before pairing should get 401, got %d %s", path, host, w.Code, w.Body)
			}
		}
		if w := d.remote("POST", "/api/sync", host, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("POST /api/sync as %s before pairing should get 401, got %d", host, w.Code)
		}
		page := d.remote("GET", "/", host, "")
		if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "<html>") || strings.Contains(page.Body.String(), d.token) {
			t.Errorf("a device that isn't paired should get the page without this run's token, got %d %s", page.Code, page.Body)
		}
	}

	paired := d.pairWith(strings.ToLower(code))
	if paired.Code != http.StatusOK || len(paired.Result().Cookies()) != 1 {
		t.Fatalf("the code, typed in lower case, should pair the device: %d %s", paired.Code, paired.Body)
	}
	cookie := paired.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteStrictMode {
		t.Errorf("the cookie should be HttpOnly, Secure and SameSite=Strict: %s", paired.Header().Get("Set-Cookie"))
	}
	if d.pairing.Code != nil || len(d.pairing.Devices) != 1 || d.pairing.Devices[0].Name != "iPhone" {
		t.Fatalf("pairing should use up the code and record the device: %+v", d.pairing)
	}
	if kept := d.pairing.Devices[0].Hash; kept == cookie.Value || kept != hashed(cookie.Value) {
		t.Error("config.json should keep a hash of the cookie, not the cookie")
	}
	if again := d.pairWith(code); again.Code != http.StatusForbidden || len(again.Result().Cookies()) != 0 {
		t.Errorf("a code works once, so sending it again should pair nothing: %d", again.Code)
	}

	// A paired device gets what this machine gets, and still needs the page's token to change anything.
	if w := d.remote("GET", "/api/missing", "box.tail1234.ts.net", "", cookie); w.Code != http.StatusNotFound {
		t.Errorf("a paired device should reach the API, got %d %s", w.Code, w.Body)
	}
	if page := d.remote("GET", "/", "box.tail1234.ts.net", "", cookie); !strings.Contains(page.Body.String(), d.token) {
		t.Error("a paired device's page should carry this run's token")
	}
	if w := d.remote("POST", "/api/sync", "box.tail1234.ts.net", "", cookie); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "out of date") {
		t.Errorf("a paired device's POST without the page token should be refused, got %d %s", w.Code, w.Body)
	}
	if w := d.remote("GET", "/api/missing", "box.tail1234.ts.net", "", &http.Cookie{Name: deviceCookie, Value: "guess"}); w.Code != http.StatusUnauthorized {
		t.Errorf("a cookie nobody was given should get 401, got %d", w.Code)
	}

	// hangar unpair removes the device from the list.
	d.pairing.Devices = nil
	if w := d.remote("GET", "/api/missing", "box.tail1234.ts.net", "", cookie); w.Code != http.StatusUnauthorized {
		t.Errorf("an unpaired device should get 401 again, got %d", w.Code)
	}
}

func TestACodeStopsWorkingAfterFiveWrongTriesAndAfterTenMinutes(t *testing.T) {
	d := newSharedDashboard(&Pairing{})
	code := d.code()
	for try := 1; try <= 5; try++ {
		if w := d.pairWith("AAAA-AAAA"); w.Code != http.StatusForbidden {
			t.Fatalf("wrong code %d should be refused, got %d", try, w.Code)
		}
	}
	if w := d.pairWith(code); w.Code != http.StatusForbidden || d.pairing.Code != nil || len(d.pairing.Devices) != 0 {
		t.Errorf("after five wrong tries the right code should no longer pair, got %d %+v", w.Code, d.pairing)
	}

	// A new code starts a new count, and config.json keeps it, so a restart doesn't reset it.
	code = d.code()
	for try := 1; try <= 4; try++ {
		d.pairWith("AAAA-AAAA")
	}
	if d.pairing.Code == nil || d.pairing.Code.Wrong != 4 {
		t.Fatalf("config.json should count four wrong tries: %+v", d.pairing.Code)
	}
	restarted := newSharedDashboard(d.pairing)
	if w := restarted.pairWith("AAAA-AAAA"); w.Code != http.StatusForbidden || d.pairing.Code != nil {
		t.Errorf("the fifth wrong try after a restart should use the code up: %+v", d.pairing.Code)
	}
	code = d.code()
	for try := 1; try <= 4; try++ {
		d.pairWith("AAAA-AAAA")
	}
	if w := d.pairWith(code); w.Code != http.StatusOK {
		t.Errorf("four wrong tries should leave the code working, got %d %s", w.Code, w.Body)
	}

	code = d.code()
	d.pairing.Code.Expires = time.Now().Add(-time.Second)
	if w := d.pairWith(code); w.Code != http.StatusForbidden || len(d.pairing.Devices) != 1 {
		t.Errorf("a code older than 10 minutes should pair nothing, got %d", w.Code)
	}
	d.pairing.Code = nil
	if w := d.pairWith(code); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "hangar pair") {
		t.Errorf("with no code waiting, the refusal should say how to get one: %d %s", w.Code, w.Body)
	}
}

func TestThisMachineNeedsNoPairingAndOnlyASharedDashboardOffersIt(t *testing.T) {
	shared, private := newSharedDashboard(&Pairing{}), newSharedDashboard(nil)
	direct := func(d *sharedDashboard, host string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/api/missing", nil)
		r.Host = host
		return d.send(r)
	}
	for _, d := range []*sharedDashboard{shared, private} {
		for _, host := range []string{"127.0.0.1:4747", "localhost:4747", "[::1]:4747"} {
			if w := direct(d, host); w.Code != http.StatusNotFound {
				t.Errorf("this machine, as %s, should reach the API with no cookie, got %d %s", host, w.Code, w.Body)
			}
		}
	}
	// A page on another site calls 127.0.0.1 under its own name. Its browser sends no cookie for that name.
	if w := direct(shared, "another.example"); w.Code != http.StatusUnauthorized {
		t.Errorf("another site's name should get 401 from a shared dashboard, got %d", w.Code)
	}
	for _, w := range []*httptest.ResponseRecorder{
		direct(private, "another.example"),
		private.remote("GET", "/api/missing", "127.0.0.1:4747", ""),
		private.remote("GET", "/", "box.tail1234.ts.net", ""),
		private.pairWith("AAAA-AAAA"),
	} {
		if w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "hangar share") {
			t.Errorf("a dashboard that isn't shared should refuse another device and name hangar share, got %d %s", w.Code, w.Body)
		}
	}
}

func TestPairingOnlyCountsAttemptsFromTheDashboard(t *testing.T) {
	d := newSharedDashboard(&Pairing{})
	code := d.code()
	const dashboard = "https://box.tail1234.ts.net"
	send := func(origin, value string) int {
		r := httptest.NewRequest("POST", dashboard+"/pair", strings.NewReader(`{"code":"`+value+`"}`))
		r.Header.Set("Origin", origin)
		return d.send(r).Code
	}
	if send("https://other.example", "wrong") != http.StatusForbidden || d.pairing.Code.Wrong != 0 {
		t.Fatal("another site used a pairing attempt")
	}
	if send(dashboard, code) != http.StatusOK {
		t.Fatal("the pairing page could not use its code")
	}
}

func TestDashboardShowsDevicesWithoutPairingSecrets(t *testing.T) {
	d, _, _ := testLibrary(t)
	pairing := &Pairing{
		Code: &Code{Hash: "private-code-hash"},
		Devices: []Device{
			{Name: "My phone", Hash: "private-device-hash", Paired: time.Now()},
			{Name: "iPad", Hash: hashed("private-tablet-cookie"), Paired: time.Now()},
		},
	}
	handler := New(d, nil, func() *Pairing { return pairing }, nil).Handler()
	read := func() string {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:4747/api/dashboard", nil))
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "private-") || strings.Contains(body, "hash") || !strings.Contains(body, "backup.zip") {
			t.Fatalf("unexpected dashboard response (%d): %s", w.Code, body)
		}
		return body
	}
	if body := read(); !strings.Contains(body, `"shared":true`) || !strings.Contains(body, "My phone") || strings.Contains(body, `"current":true`) {
		t.Fatal(body)
	}
	req := httptest.NewRequest("GET", "https://box.tail1234.ts.net/api/dashboard", nil)
	req.AddCookie(&http.Cookie{Name: deviceCookie, Value: "private-tablet-cookie"})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	body := w.Body.String()
	if w.Code != 200 || strings.Contains(body, "private-") || strings.Contains(body, hashed("private-tablet-cookie")) {
		t.Fatal("dashboard did not protect paired device details")
	}
	var dashboard api.Dashboard
	if err := json.Unmarshal(w.Body.Bytes(), &dashboard); err != nil || len(dashboard.Devices) != 2 || dashboard.Devices[0].Current || !dashboard.Devices[1].Current {
		t.Fatalf("wrong browser marked as current: %v, %+v", err, dashboard.Devices)
	}
	pairing = nil
	if body := read(); !strings.Contains(body, `"shared":false`) || !strings.Contains(body, `"devices":[]`) {
		t.Fatal(body)
	}
}
