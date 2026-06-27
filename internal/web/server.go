// Package web 提供看板 Web 服务：REST API + 登录认证 + 内嵌前端。
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"sync/atomic"
	"time"

	"frp-monitor/internal/config"
	"frp-monitor/internal/store"
)

//go:embed static
var staticFS embed.FS

// Server 是看板 Web 服务。
type Server struct {
	store    *store.Store
	users    []config.WebUser
	sessions *sessionStore
	mux      *http.ServeMux

	frpsReachable atomic.Bool  // 最近一次采集 frps 是否可达
	lastPoll      atomic.Int64 // 最近一次采集时间（unix）
}

// New 构造 Web 服务并注册路由。
func New(st *store.Store, cfg config.WebConfig) *Server {
	s := &Server{
		store:    st,
		users:    cfg.Users,
		sessions: newSessionStore(),
		mux:      http.NewServeMux(),
	}
	s.routes()
	return s
}

// routes 注册全部路由（Go 1.22+ method+path 模式）。
func (s *Server) routes() {
	// 内嵌前端静态资源。
	sub, _ := fs.Sub(staticFS, "static")
	s.mux.Handle("GET /", http.FileServer(http.FS(sub)))

	// 公开接口。
	s.mux.HandleFunc("POST /api/login", s.handleLogin)
	s.mux.HandleFunc("POST /api/logout", s.handleLogout)

	// 需鉴权接口。
	s.mux.Handle("GET /api/overview", s.auth(http.HandlerFunc(s.handleOverview)))
	s.mux.Handle("GET /api/events", s.auth(http.HandlerFunc(s.handleEvents)))
	s.mux.Handle("GET /api/hosts/{host}", s.auth(http.HandlerFunc(s.handleHostDetail)))
	s.mux.Handle("GET /api/labels", s.auth(http.HandlerFunc(s.handleListLabels)))
	s.mux.Handle("PUT /api/labels", s.auth(http.HandlerFunc(s.handlePutLabel)))
}

// Handler 返回底层 mux，便于 httptest 测试。
func (s *Server) Handler() http.Handler { return s.mux }

// Run 启动 HTTP 服务（阻塞）。
func (s *Server) Run(listen string) error {
	srv := &http.Server{Addr: listen, Handler: s.mux, ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

// SetFrpsStatus 由采集循环每轮调用，更新 frps 可达状态与采集时间。
func (s *Server) SetFrpsStatus(reachable bool, at time.Time) {
	s.frpsReachable.Store(reachable)
	s.lastPoll.Store(at.Unix())
}
