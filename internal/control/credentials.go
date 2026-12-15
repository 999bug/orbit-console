package control

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type sshCredential struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Username     string    `json:"username"`
	Port         int       `json:"port"`
	Password     string    `json:"-"`
	SudoPassword string    `json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type sshCredentialInput struct {
	Name         string `json:"name"`
	Username     string `json:"username"`
	Password     string `json:"password"`
	SudoPassword string `json:"sudo_password"`
	Port         int    `json:"port"`
}

func (s *Server) handleSSHCredentials(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAuth(w, r, "admin"); !ok {
		return
	}
	rows, err := s.db.Query(`SELECT id, name, username, port, created_at, updated_at FROM ssh_credentials ORDER BY created_at DESC`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load SSH credentials")
		return
	}
	defer rows.Close()
	credentials := make([]sshCredential, 0)
	for rows.Next() {
		var credential sshCredential
		if err := rows.Scan(&credential.ID, &credential.Name, &credential.Username, &credential.Port, &credential.CreatedAt, &credential.UpdatedAt); err != nil {
			writeError(w, http.StatusInternalServerError, "failed to decode SSH credential")
			return
		}
		credentials = append(credentials, credential)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load SSH credentials")
		return
	}
	writeJSON(w, http.StatusOK, credentials)
}

func (s *Server) handleCreateSSHCredential(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	var input sshCredentialInput
	if err := readJSON(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.Username = strings.TrimSpace(input.Username)
	if input.Name == "" || input.Username == "" || input.Password == "" {
		writeError(w, http.StatusBadRequest, "name, username and password are required")
		return
	}
	if len(input.Name) > 100 || len(input.Username) > 200 || len(input.Password) > 4096 || len(input.SudoPassword) > 4096 {
		writeError(w, http.StatusBadRequest, "credential fields are too long")
		return
	}
	if input.Port <= 0 {
		input.Port = 22
	}
	if input.Port > 65535 {
		writeError(w, http.StatusBadRequest, "invalid SSH port")
		return
	}
	var existing int64
	err := s.db.QueryRow(`SELECT id FROM ssh_credentials WHERE name = ?`, input.Name).Scan(&existing)
	if err == nil {
		writeError(w, http.StatusConflict, "credential name already exists")
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "failed to check credential name")
		return
	}
	passwordCiphertext, err := s.encryptCredentialSecret(input.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to protect credential")
		return
	}
	sudoCiphertext, err := s.encryptCredentialSecret(input.SudoPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to protect credential")
		return
	}
	now := time.Now().UTC()
	result, err := s.db.Exec(`INSERT INTO ssh_credentials(name, username, password_ciphertext, sudo_password_ciphertext, port, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?)`, input.Name, input.Username, passwordCiphertext, sudoCiphertext, input.Port, now, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create SSH credential")
		return
	}
	id, _ := result.LastInsertId()
	s.audit(user, r, "ssh_credential.create", "ssh_credential", fmt.Sprint(id), map[string]any{"name": input.Name, "username": input.Username, "port": input.Port})
	writeJSON(w, http.StatusCreated, sshCredential{ID: id, Name: input.Name, Username: input.Username, Port: input.Port, CreatedAt: now, UpdatedAt: now})
}

func (s *Server) handleDeleteSSHCredential(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAuth(w, r, "admin")
	if !ok {
		return
	}
	id := pathID(r, "id")
	result, err := s.db.Exec(`DELETE FROM ssh_credentials WHERE id = ?`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to delete SSH credential")
		return
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		writeError(w, http.StatusNotFound, "SSH credential not found")
		return
	}
	s.audit(user, r, "ssh_credential.delete", "ssh_credential", fmt.Sprint(id), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// createAutoSSHCredential 为快速添加主机时手动输入的 SSH 密码生成可复用的凭据记录。
func (s *Server) createAutoSSHCredential(baseName, username, password, sudoPassword string, port int) (sshCredential, error) {
	if port <= 0 {
		port = 22
	}
	baseName = strings.TrimSpace(baseName)
	if baseName == "" {
		baseName = "auto-ssh"
	}
	if len(baseName) > 80 {
		baseName = baseName[:80]
	}
	var lastErr error
	for attempt := 0; attempt < 20; attempt++ {
		name := baseName
		if attempt > 0 {
			name = fmt.Sprintf("%s-%d", baseName, attempt+1)
		}
		var existing int64
		err := s.db.QueryRow(`SELECT id FROM ssh_credentials WHERE name = ?`, name).Scan(&existing)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return sshCredential{}, err
		}
		passwordCiphertext, err := s.encryptCredentialSecret(password)
		if err != nil {
			return sshCredential{}, err
		}
		sudoCiphertext, err := s.encryptCredentialSecret(sudoPassword)
		if err != nil {
			return sshCredential{}, err
		}
		now := time.Now().UTC()
		result, err := s.db.Exec(`INSERT INTO ssh_credentials(name, username, password_ciphertext, sudo_password_ciphertext, port, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?)`,
			name, username, passwordCiphertext, sudoCiphertext, port, now, now)
		if err != nil {
			lastErr = err
			continue
		}
		id, _ := result.LastInsertId()
		return sshCredential{ID: id, Name: name, Username: username, Port: port, Password: password, SudoPassword: sudoPassword, CreatedAt: now, UpdatedAt: now}, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("failed to allocate SSH credential name")
	}
	return sshCredential{}, lastErr
}

func (s *Server) credentialByID(id int64) (sshCredential, error) {
	var credential sshCredential
	var passwordCiphertext, sudoCiphertext []byte
	err := s.db.QueryRow(`SELECT id, name, username, port, password_ciphertext, sudo_password_ciphertext, created_at, updated_at FROM ssh_credentials WHERE id = ?`, id).Scan(
		&credential.ID, &credential.Name, &credential.Username, &credential.Port, &passwordCiphertext, &sudoCiphertext, &credential.CreatedAt, &credential.UpdatedAt,
	)
	if err != nil {
		return credential, err
	}
	credential.Password, err = s.decryptCredentialSecret(passwordCiphertext)
	if err != nil {
		return credential, err
	}
	credential.SudoPassword, err = s.decryptCredentialSecret(sudoCiphertext)
	if err != nil {
		return credential, err
	}
	return credential, nil
}

func (s *Server) encryptCredentialSecret(plaintext string) ([]byte, error) {
	key := sha256.Sum256([]byte(s.jwtSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(plaintext), nil), nil
}

func (s *Server) decryptCredentialSecret(ciphertext []byte) (string, error) {
	key := sha256.Sum256([]byte(s.jwtSecret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(ciphertext) < gcm.NonceSize() {
		return "", fmt.Errorf("invalid credential ciphertext")
	}
	nonce, payload := ciphertext[:gcm.NonceSize()], ciphertext[gcm.NonceSize():]
	plaintext, err := gcm.Open(nil, nonce, payload, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt credential: %w", err)
	}
	return string(plaintext), nil
}
