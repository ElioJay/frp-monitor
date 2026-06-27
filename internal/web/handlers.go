package web

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"frp-monitor/internal/store"
)

// writeJSON 输出 JSON 响应。
func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

type loginReq struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

// handleLogin 校验凭据并下发 session cookie。
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if !verifyUser(s.users, req.User, req.Password) {
		http.Error(w, "invalid credentials", http.StatusUnauthorized)
		return
	}
	tok := s.sessions.create(req.User)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode,
	})
	writeJSON(w, http.StatusOK, map[string]string{"user": req.User})
}

// handleLogout 清除会话。
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.sessions.remove(c.Value)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// proxyView 是返回给前端的代理视图（含业务标签）。
type proxyView struct {
	Name       string  `json:"name"`
	Type       string  `json:"type"`
	Endpoint   string  `json:"endpoint"`
	Status     string  `json:"status"`
	TrafficIn  int64   `json:"traffic_in"`
	TrafficOut int64   `json:"traffic_out"`
	CurConns   int     `json:"cur_conns"`
	Owner      string  `json:"owner"`
	Usage      string  `json:"usage"`
	Note       string  `json:"note"`
	LastStart  string  `json:"last_start"`
	LastClose  string  `json:"last_close"`
	UptimeDay  float64 `json:"uptime_24h"`
}

// hostView 是按 host 分组的视图。
type hostView struct {
	Host    string      `json:"host"`
	Online  int         `json:"online"`
	Total   int         `json:"total"`
	Proxies []proxyView `json:"proxies"`
}

// effectiveHost 计算代理归属的 host：proxy_meta.host_override 优先。
func effectiveHost(p store.ProxyRow, meta map[string]store.ProxyMeta) string {
	if m, ok := meta[p.Name]; ok && m.HostOverride != "" {
		return m.HostOverride
	}
	return p.Host
}

// buildHosts 从存储构建按 host 分组的视图，返回 (hosts, 在线数, 总数)。
func (s *Server) buildHosts() ([]hostView, int, int, error) {
	proxies, err := s.store.ListProxies()
	if err != nil {
		return nil, 0, 0, err
	}
	meta, err := s.store.ListProxyMeta()
	if err != nil {
		return nil, 0, 0, err
	}
	byHost := map[string]*hostView{}
	var order []string
	totalOnline := 0
	for _, p := range proxies {
		h := effectiveHost(p, meta)
		hv, ok := byHost[h]
		if !ok {
			hv = &hostView{Host: h}
			byHost[h] = hv
			order = append(order, h)
		}
		m := meta[p.Name]
		hv.Proxies = append(hv.Proxies, proxyView{
			Name: p.Name, Type: p.Type, Endpoint: p.Endpoint, Status: p.Status,
			TrafficIn: p.TrafficIn, TrafficOut: p.TrafficOut, CurConns: p.CurConns,
			Owner: m.Owner, Usage: m.Usage, Note: m.Note, LastStart: p.LastStart, LastClose: p.LastClose,
		})
		hv.Total++
		if p.Status == "online" {
			hv.Online++
			totalOnline++
		}
	}
	sort.Strings(order)
	hosts := make([]hostView, 0, len(order))
	for _, h := range order {
		hosts = append(hosts, *byHost[h])
	}
	return hosts, totalOnline, len(proxies), nil
}

// handleOverview 返回总览 + 按 host 分组。
func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	hosts, online, total, err := s.buildHosts()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": map[string]any{
			"hosts":          len(hosts),
			"proxies_online": online,
			"proxies_total":  total,
			"offline":        total - online,
			"frps_reachable": s.frpsReachable.Load(),
			"last_poll":      s.lastPoll.Load(),
		},
		"hosts": hosts,
	})
}

// handleEvents 返回历史事件，可选 host 过滤与 limit。
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	limit := 200
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}
	events, err := s.store.ListEvents(host, limit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// handleHostDetail 返回单 host 详情（含近 24h 在线率）与最近事件。
func (s *Server) handleHostDetail(w http.ResponseWriter, r *http.Request) {
	host := r.PathValue("host")
	hosts, _, _, err := s.buildHosts()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var hv *hostView
	for i := range hosts {
		if hosts[i].Host == host {
			hv = &hosts[i]
			break
		}
	}
	if hv == nil {
		http.Error(w, "host not found", http.StatusNotFound)
		return
	}
	// 计算各代理近 24h 在线率。
	until := time.Now().Unix()
	since := until - 24*3600
	for i := range hv.Proxies {
		ratio, _ := s.store.ProxyUptimeRatio(hv.Proxies[i].Name, since, until)
		hv.Proxies[i].UptimeDay = ratio
	}
	events, err := s.store.ListEvents(host, 100)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"host": hv, "events": events})
}

// handleListLabels 返回全部业务标签。
func (s *Server) handleListLabels(w http.ResponseWriter, r *http.Request) {
	meta, err := s.store.ListProxyMeta()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	list := make([]store.ProxyMeta, 0, len(meta))
	for _, m := range meta {
		list = append(list, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"labels": list})
}

type labelReq struct {
	ProxyName    string `json:"proxy_name"`
	HostOverride string `json:"host_override"`
	Owner        string `json:"owner"`
	Usage        string `json:"usage"`
	Note         string `json:"note"`
}

// handlePutLabel 新建/更新一条业务标签。
func (s *Server) handlePutLabel(w http.ResponseWriter, r *http.Request) {
	var req labelReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.ProxyName == "" {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if err := s.store.UpsertProxyMeta(store.ProxyMeta{
		ProxyName: req.ProxyName, HostOverride: req.HostOverride,
		Owner: req.Owner, Usage: req.Usage, Note: req.Note,
	}); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
