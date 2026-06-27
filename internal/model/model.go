// Package model 定义被采集、判定、存储等模块共用的核心数据类型。
package model

import "time"

// ProxyStatus 表示代理的在线状态。
type ProxyStatus string

const (
	StatusOnline  ProxyStatus = "online"  // 在线
	StatusOffline ProxyStatus = "offline" // 离线
)

// ProxyState 表示某个代理在一次采集快照中的状态。
type ProxyState struct {
	Name       string      // 代理名（frps 中唯一）
	Host       string      // 归组后的主机名（由分组规则计算）
	Type       string      // tcp/udp/http/https/stcp
	Endpoint   string      // 对外端点：tcp/udp 为 ":port"，http/https 为域名
	Status     ProxyStatus // 在线状态
	TrafficIn  int64       // 当日入流量（字节）
	TrafficOut int64       // 当日出流量（字节）
	CurConns   int         // 当前连接数
	LastStart  string      // frps 返回的上次启动时间（原样保留）
	LastClose  string      // frps 返回的上次关闭时间（原样保留）
}

// Snapshot 表示一次采集得到的全部代理状态。
type Snapshot struct {
	Time          time.Time             // 采集时刻
	FrpsReachable bool                  // 本次采集 frps 是否可达（serverinfo 成功）
	Proxies       map[string]ProxyState // key = 代理名
}

// EventType 表示状态变更事件的类型。
type EventType string

const (
	EventUp       EventType = "up"        // 上线/恢复
	EventDown     EventType = "down"      // 下线
	EventFrpsDown EventType = "frps_down" // frps 整体不可达
)

// Event 表示一次状态变更，由 detector 产出。
type Event struct {
	Type      EventType // 事件类型
	Host      string    // 所属主机
	ProxyName string    // 代理名（frps_down 时为空）
	Detail    string    // 补充说明
	At        time.Time // 发生时刻
}
