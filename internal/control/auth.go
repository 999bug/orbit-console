package control

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

func jwtToken(secret string, user authUser, expiresAt time.Time) string {
	claims := jwt.MapClaims{
		"sub":      user.ID,
		"username": user.Username,
		"role":     user.Role,
		"sv":       user.SessionVersion,
		"exp":      expiresAt.Unix(),
		"iat":      time.Now().Unix(),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, _ := token.SignedString([]byte(secret))
	return signed
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &request); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	request.Username = strings.TrimSpace(request.Username)
	if request.Username == "" || request.Password == "" {
		writeError(w, http.StatusBadRequest, "username and password are required")
		return
	}
	user := authUser{}
	var passwordHash string
	err := s.db.QueryRow(`SELECT id, username, password_hash, role, session_version FROM users WHERE username = ?`, request.Username).Scan(&user.ID, &user.Username, &passwordHash, &user.Role, &user.SessionVersion)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(request.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	now := time.Now()
	token := jwtToken(s.jwtSecret, user, now.Add(12*time.Hour))
	http.SetCookie(w, &http.Cookie{
		Name:     "orbit_session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   strings.HasPrefix(strings.ToLower(s.cfg.PublicURL), "https://"),
		SameSite: http.SameSiteLaxMode,
		Expires:  now.Add(12 * time.Hour),
	})
	s.audit(user, r, "auth.login", "user", strconv.FormatInt(user.ID, 10), map[string]string{"username": user.Username})
	writeJSON(w, http.StatusOK, user)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	if _, err := s.db.Exec(`UPDATE users SET session_version = session_version + 1 WHERE id = ?`, user.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to revoke session")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "orbit_session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   strings.HasPrefix(strings.ToLower(s.cfg.PublicURL), "https://"),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
	s.audit(user, r, "auth.logout", "user", strconv.FormatInt(user.ID, 10), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, user)
}
