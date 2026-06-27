// 查询方法：供 Web 看板与告警审计使用。
package store

import (
	"database/sql"
)

// ProxyRow 是 proxies 表的一行（当前状态）。
type ProxyRow struct {
	Name       string
	Host       string
	Type       string
	Endpoint   string
	Status     string
	TrafficIn  int64
	TrafficOut int64
	CurConns   int
	LastStart  string
	LastClose  string
	UpdatedAt  int64
}

// ProxyMeta 是 proxy_meta 表的一行（业务标签 / 手工映射）。
type ProxyMeta struct {
	ProxyName    string
	HostOverride string
	Owner        string
	Usage        string
	Note         string
}

// EventRow 是 events 表的一行（上下线历史）。
type EventRow struct {
	ID        int64
	Host      string
	ProxyName string
	EventType string
	Detail    string
	CreatedAt int64
}

// ListProxies 返回 proxies 表所有行，按 host、name 排序。
func (s *Store) ListProxies() ([]ProxyRow, error) {
	rows, err := s.db.Query(`SELECT name, host, type, endpoint, status, traffic_in, traffic_out, cur_conns, last_start_time, last_close_time, updated_at FROM proxies ORDER BY host, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProxyRow
	for rows.Next() {
		var p ProxyRow
		if err := rows.Scan(&p.Name, &p.Host, &p.Type, &p.Endpoint, &p.Status,
			&p.TrafficIn, &p.TrafficOut, &p.CurConns, &p.LastStart, &p.LastClose, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ListProxyMeta 返回所有业务标签，key = proxy_name。
func (s *Store) ListProxyMeta() (map[string]ProxyMeta, error) {
	rows, err := s.db.Query(`SELECT proxy_name, host_override, owner, usage, note FROM proxy_meta`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]ProxyMeta)
	for rows.Next() {
		var m ProxyMeta
		if err := rows.Scan(&m.ProxyName, &m.HostOverride, &m.Owner, &m.Usage, &m.Note); err != nil {
			return nil, err
		}
		out[m.ProxyName] = m
	}
	return out, rows.Err()
}

// UpsertProxyMeta 写入/更新一条业务标签。
func (s *Store) UpsertProxyMeta(m ProxyMeta) error {
	const q = `
INSERT INTO proxy_meta (proxy_name, host_override, owner, usage, note)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(proxy_name) DO UPDATE SET
	host_override=excluded.host_override, owner=excluded.owner, usage=excluded.usage, note=excluded.note;`
	_, err := s.db.Exec(q, m.ProxyName, m.HostOverride, m.Owner, m.Usage, m.Note)
	return err
}

// ListEvents 返回事件历史。host 非空时按 host 过滤，按时间倒序；limit<=0 时默认取 200。
func (s *Store) ListEvents(host string, limit int) ([]EventRow, error) {
	if limit <= 0 {
		limit = 200
	}
	var rows *sql.Rows
	var err error
	if host == "" {
		rows, err = s.db.Query(`SELECT id, host, proxy_name, event_type, detail, created_at FROM events ORDER BY created_at DESC, id DESC LIMIT ?`, limit)
	} else {
		rows, err = s.db.Query(`SELECT id, host, proxy_name, event_type, detail, created_at FROM events WHERE host = ? ORDER BY created_at DESC, id DESC LIMIT ?`, host, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var e EventRow
		if err := rows.Scan(&e.ID, &e.Host, &e.ProxyName, &e.EventType, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ProxyUptimeRatio 计算某代理在 [since, until] 窗口内的在线时长占比（0~1）。
// 思路：窗口起点状态由 since 之前最近一条 up/down 事件决定，再重放窗口内事件积分在线时长。
func (s *Store) ProxyUptimeRatio(proxyName string, since, until int64) (float64, error) {
	if until <= since {
		return 0, nil
	}
	// 窗口起点状态：取 since 之前（含）最近一条 up/down 事件。
	online := false
	var lastType string
	err := s.db.QueryRow(
		`SELECT event_type FROM events WHERE proxy_name = ? AND created_at <= ? AND event_type IN ('up','down') ORDER BY created_at DESC, id DESC LIMIT 1`,
		proxyName, since).Scan(&lastType)
	if err == nil {
		online = lastType == "up"
	} else if err != sql.ErrNoRows {
		return 0, err
	}

	// 窗口内事件，按时间正序重放。
	rows, err := s.db.Query(
		`SELECT event_type, created_at FROM events WHERE proxy_name = ? AND created_at > ? AND created_at <= ? AND event_type IN ('up','down') ORDER BY created_at ASC, id ASC`,
		proxyName, since, until)
	if err != nil {
		return 0, err
	}
	defer rows.Close()

	var onlineDur int64
	cursor := since
	for rows.Next() {
		var et string
		var at int64
		if err := rows.Scan(&et, &at); err != nil {
			return 0, err
		}
		if online {
			onlineDur += at - cursor
		}
		online = et == "up"
		cursor = at
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if online {
		onlineDur += until - cursor
	}
	return float64(onlineDur) / float64(until-since), nil
}

// InsertAlertLog 记录一次告警发送审计。
func (s *Store) InsertAlertLog(channel, target, status, errMsg string, sentAt int64) error {
	const q = `INSERT INTO alert_log (event_id, channel, target, status, error, sent_at) VALUES (0, ?, ?, ?, ?, ?);`
	_, err := s.db.Exec(q, channel, target, status, errMsg, sentAt)
	return err
}
