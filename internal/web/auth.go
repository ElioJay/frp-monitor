package web

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"frp-monitor/internal/config"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookie = "fm_session"
const sessionTTL = 12 * time.Hour

// session 是一条登录会话。
type session struct {
	user   string
	expiry time.Time
}

// sessionStore 是并发安全的内存会话表。
type sessionStore struct {
	mu sync.Mutex
	m  map[string]session
}

func newSessionStore() *sessionStore { return &sessionStore{m: map[string]session{}} }

// create 新建会话并返回 token。
func (s *sessionStore) create(user string) string {
	tok := randomToken()
	s.mu.Lock()
	s.m[tok] = session{user: user, expiry: time.Now().Add(sessionTTL)}
	s.mu.Unlock()
	return tok
}

// valid 校验 token 是否有效（未过期）。
func (s *sessionStore) valid(tok string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.m[tok]
	if !ok {
		return false
	}
	if time.Now().After(sess.expiry) {
		delete(s.m, tok)
		return false
	}
	return true
}

// remove 删除会话（登出）。
func (s *sessionStore) remove(tok string) {
	s.mu.Lock()
	delete(s.m, tok)
	s.mu.Unlock()
}

// randomToken 生成 32 字节随机十六进制 token。
func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// verifyUser 用 bcrypt 校验用户名+密码。
func verifyUser(users []config.WebUser, name, password string) bool {
	for _, u := range users {
		if u.Name == name {
			return bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil
		}
	}
	return false
}

// auth 中间件：校验 session cookie，未登录返回 401。
func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || !s.sessions.valid(c.Value) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
