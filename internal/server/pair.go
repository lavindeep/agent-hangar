package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/lavindeep/agent-hangar/internal/api"
)

// Pairing is who may use the dashboard from another device, kept in config.json beside what
// hangar share set up. The command line and the server both change it.
type Pairing struct {
	// Code pairs the next device. Only the owner's commands make one.
	Code    *Code    `json:"code,omitempty"`
	Devices []Device `json:"devices,omitempty"`
}

// Code is a one-time code as config.json keeps it, with the wrong codes heard while it waits.
type Code struct {
	Hash    string    `json:"hash"`
	Expires time.Time `json:"expires"`
	Wrong   int       `json:"wrong,omitempty"`
}

// Device is a paired device. Its cookie is on the device, and only the hash is kept here.
type Device struct {
	Name   string    `json:"name"`
	Hash   string    `json:"hash"`
	Paired time.Time `json:"paired"`
}

const (
	// CodeLife is how long a code works. It is long enough to pick up a phone and type it.
	CodeLife = 10 * time.Minute
	// codeTries is how many wrong codes are heard before the waiting code stops working.
	codeTries = 5
	// codeLetters has 32 characters and leaves out 0, 1, I and O, which read alike.
	codeLetters  = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	deviceCookie = "hangar_device"
)

func random(bytes int) []byte {
	raw := make([]byte, bytes)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	return raw
}

func hashed(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// typed is a code the way NewCode hashed it, however it was typed: in either case, with or
// without the dash.
func typed(code string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == ' ' {
			return -1
		}
		return r
	}, strings.ToUpper(code))
}

// NewCode makes a code for the owner to type on the next device, and what config.json keeps of
// it. Eight characters of 32 are 40 bits, and a waiting code hears only five guesses.
func NewCode() (string, *Code) {
	code := random(8)
	for i, b := range code {
		code[i] = codeLetters[b%32]
	}
	return string(code[:4]) + "-" + string(code[4:]), &Code{Hash: hashed(string(code)), Expires: time.Now().Add(CodeLife)}
}

// local reports whether a request came from this machine and not through a proxy.
func local(r *http.Request) bool {
	return !forwarded(r) && Loopback(hostName(r.Host))
}

// deviceIndex returns -1 for an unpaired browser. Compare every device on every check.
func deviceIndex(r *http.Request, pairing *Pairing) int {
	cookie, err := r.Cookie(deviceCookie)
	if err != nil {
		return -1
	}
	hash, match := []byte(hashed(cookie.Value)), -1
	for i, device := range pairing.Devices {
		equal := subtle.ConstantTimeCompare(hash, []byte(device.Hash))
		match = subtle.ConstantTimeSelect(equal, i, match)
	}
	return match
}

// deviceName names a device after what its browser says it runs on, so hangar devices can tell
// two apart. It never repeats what the browser sent, which the owner's terminal would print.
func deviceName(agent string, taken []Device) string {
	name := "Device"
	// Android says Linux too, so it comes first.
	for _, kind := range [][2]string{{"iPhone", "iPhone"}, {"iPad", "iPad"}, {"Android", "Android"}, {"Windows", "Windows"}, {"Macintosh", "Mac"}, {"Linux", "Linux"}} {
		if strings.Contains(agent, kind[0]) {
			name = kind[1]
			break
		}
	}
	for number := 1; ; number++ {
		candidate := name
		if number > 1 {
			candidate = fmt.Sprintf("%s-%d", name, number)
		}
		used := false
		for _, device := range taken {
			used = used || device.Name == candidate
		}
		if !used {
			return candidate
		}
	}
}

// pair answers a device that isn't paired yet and sends a code. The right code, while it
// waits, pairs the device: the cookie goes to the device and its hash to config.json. The code
// is checked and used up in one change to config.json, so the same code can't pair two devices
// and a wrong try is counted even across a restart. Every refusal reads the same, so a guess
// learns nothing from it.
func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	_ = decode(r, &body)
	secret := hex.EncodeToString(random(32))
	paired := false
	err := s.change(func(pairing *Pairing) error {
		code := pairing.Code
		if code == nil || time.Now().After(code.Expires) {
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(hashed(typed(body.Code))), []byte(code.Hash)) != 1 {
			if code.Wrong++; code.Wrong >= codeTries {
				pairing.Code = nil
			}
			return nil
		}
		pairing.Code, paired = nil, true
		pairing.Devices = append(pairing.Devices, Device{Name: deviceName(r.UserAgent(), pairing.Devices), Hash: hashed(secret), Paired: time.Now().UTC().Truncate(time.Second)})
		return nil
	})
	if err != nil && paired {
		writeJSON(w, http.StatusInternalServerError, api.Error{Error: sentence("this device couldn't be paired: " + err.Error())})
		return
	}
	if !paired {
		writeJSON(w, http.StatusForbidden, api.Error{Error: "That code didn't work. A code works once, for 10 minutes. For a new one, run this at a terminal on the machine: hangar pair"})
		return
	}
	// Browsers keep a cookie for 400 days at most, so a device pairs again after that.
	http.SetCookie(w, &http.Cookie{Name: deviceCookie, Value: secret, Path: "/", MaxAge: 400 * 24 * 60 * 60, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, struct{}{})
}
