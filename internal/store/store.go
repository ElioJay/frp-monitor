// Package store 用 SQLite（纯 Go 驱动 modernc.org/sqlite）持久化代理状态与上下线事件。
package store

import (
	"database/sql"
	"fmt"

	"frp-monitor/internal/model"

	_ "modernc.org/sqlite" // 注册 "sqlite" 驱动
)

// schema 建表语句。M1 仅用到 proxies/events，proxy_meta/alert_log 一并建好以稳定结构。
const schema = `
CREATE TABLE IF NOT EXISTS proxies (
	name             TEXT PRIMARY KEY,
	host             TEXT,
	type             TEXT,
	endpoint         TEXT,
	status           TEXT,
	traffic_in       INTEGER,
	traffic_out      INTEGER,
	cur_conns        INTEGER,
	last_start_time  TEXT,
	last_close_time  TEXT,
	updated_at       INTEGER
);
CREATE TABLE IF NOT EXISTS events (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	host        TEXT,
	proxy_name  TEXT,
	event_type  TEXT,
	detail      TEXT,
	created_at  INTEGER
);
CREATE TABLE IF NOT EXISTS proxy_meta (
	proxy_name     TEXT PRIMARY KEY,
	host_override  TEXT,
	owner          TEXT,
	usage          TEXT,
	note           TEXT
);
CREATE TABLE IF NOT EXISTS alert_log (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	event_id    INTEGER,
	channel     TEXT,
	target      TEXT,
	status      TEXT,
	error       TEXT,
	sent_at     INTEGER
);
`

// Store 封装数据库句柄。
type Store struct {
	db *sql.DB
}

// Open 打开（或新建）数据库并建表。
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("init schema: %w", err)
	}
	return &Store{db: db}, nil
}

// Close 关闭数据库。
func (s *Store) Close() error { return s.db.Close() }

// UpsertProxies 把一次快照中的所有代理写入/更新到 proxies 表。
// 使用 ON CONFLICT(name) DO UPDATE 保证幂等性：同名代理只保留最新状态。
func (s *Store) UpsertProxies(snap model.Snapshot) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	const q = `
INSERT INTO proxies (name, host, type, endpoint, status, traffic_in, traffic_out, cur_conns, last_start_time, last_close_time, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(name) DO UPDATE SET
	host=excluded.host, type=excluded.type, endpoint=excluded.endpoint, status=excluded.status,
	traffic_in=excluded.traffic_in, traffic_out=excluded.traffic_out, cur_conns=excluded.cur_conns,
	last_start_time=excluded.last_start_time, last_close_time=excluded.last_close_time, updated_at=excluded.updated_at;`

	ts := snap.Time.Unix()
	for _, p := range snap.Proxies {
		if _, err := tx.Exec(q, p.Name, p.Host, p.Type, p.Endpoint, string(p.Status),
			p.TrafficIn, p.TrafficOut, p.CurConns, p.LastStart, p.LastClose, ts); err != nil {
			return fmt.Errorf("upsert %s: %w", p.Name, err)
		}
	}
	return tx.Commit()
}

// InsertEvents 批量追加事件到 events 表。空切片为 no-op，不开启事务。
func (s *Store) InsertEvents(events []model.Event) error {
	if len(events) == 0 {
		// 空切片直接返回，不操作数据库
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	const q = `INSERT INTO events (host, proxy_name, event_type, detail, created_at) VALUES (?, ?, ?, ?, ?);`
	for _, e := range events {
		if _, err := tx.Exec(q, e.Host, e.ProxyName, string(e.Type), e.Detail, e.At.Unix()); err != nil {
			return fmt.Errorf("insert event: %w", err)
		}
	}
	return tx.Commit()
}

// CountProxies 返回 proxies 表行数（供测试与健康检查）。
func (s *Store) CountProxies() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM proxies`).Scan(&n)
	return n, err
}

// CountEvents 返回 events 表行数（供测试与健康检查）。
func (s *Store) CountEvents() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM events`).Scan(&n)
	return n, err
}
