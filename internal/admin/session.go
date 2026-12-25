package admin

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/gyohng/gyrouter/internal/config"
)

const cookie = "gyrouter"

// Setup gives a fresh instance its password — GYROUTER_PASSWORD, or one made up and shown
// once in the log — and the secret its sessions are signed with. The variable may hold the
// password's bcrypt hash instead.
func Setup(cfg *config.File, log *slog.Logger) error {
	if cfg.Snapshot().Settings.Password != "" {
		return nil
	}

	password := os.Getenv("GYROUTER_PASSWORD")
	if password == "" {
		password = config.NewSecret()[:16]
		log.Info("the admin password, shown this once", "password", password)
	}

	return cfg.Update(func(c *config.Config) error {
		if _, err := bcrypt.Cost([]byte(password)); err == nil {
			c.Settings.Password, c.Settings.Secret = password, config.NewSecret()
			return nil
		}

		return setPassword(&c.Settings, password)
	})
}

// setPassword changes the password, and the secret with it: every session signed with
// the old one ends.
func setPassword(set *config.Settings, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return errors.New("a password can be 72 bytes at most")
	}

	set.Password, set.Secret = string(hash), config.NewSecret()

	return nil
}

// A session is its own expiry, signed. There is no table of them, so a restart signs
// nobody out.
func sign(secret string, expires int64) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprint(mac, expires)

	return fmt.Sprintf("%d.%x", expires, mac.Sum(nil))
}

func (s *Server) signedIn(r *http.Request) bool {
	c, err := r.Cookie(cookie)
	if err != nil {
		return false
	}

	at, _, _ := strings.Cut(c.Value, ".")
	expires, _ := strconv.ParseInt(at, 10, 64)
	good := sign(s.Config.Snapshot().Settings.Secret, expires)

	return time.Now().Unix() < expires && hmac.Equal([]byte(c.Value), []byte(good))
}

// session lets a request through to next when it comes with a session.
func (s *Server) session(next http.HandlerFunc) http.Handler {
	return s.open(func(w http.ResponseWriter, r *http.Request) {
		if !s.signedIn(r) {
			refuse(w, http.StatusUnauthorized, errors.New("sign in first"))
			return
		}

		next(w, r)
	})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}

	r.Body = http.MaxBytesReader(w, r.Body, 4<<10) // from anybody

	if !read(w, r, &in) {
		return
	}

	// Each wrong password makes the next answer slower.
	time.Sleep(min(time.Duration(s.wrong.Load())*500*time.Millisecond, 4*time.Second))

	set := s.Config.Snapshot().Settings

	// One at a time, so that many at once neither guess faster nor take every processor.
	s.guess.Lock()
	err := bcrypt.CompareHashAndPassword([]byte(set.Password), []byte(in.Password))
	s.guess.Unlock()

	if err != nil {
		s.wrong.Add(1)
		refuse(w, http.StatusUnauthorized, errors.New("that is not the password"))

		return
	}

	s.wrong.Store(0)
	s.signIn(w, r, set.Secret)
	reply(w, http.StatusOK, struct{}{})
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request, secret string) {
	expires := time.Now().AddDate(0, 0, 30)

	http.SetCookie(w, &http.Cookie{
		Name: cookie, Value: sign(secret, expires.Unix()), Path: "/", Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

// logout ends every session, as there is no telling one from another: a copy of the cookie is no
// good from then on.
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if s.signedIn(r) {
		err := s.Config.Update(func(c *config.Config) error {
			c.Settings.Secret = config.NewSecret()
			return nil
		})
		if err != nil {
			refuse(w, http.StatusInternalServerError, err)
			return
		}
	}

	http.SetCookie(w, &http.Cookie{Name: cookie, Path: "/", MaxAge: -1})
	reply(w, http.StatusOK, struct{}{})
}
