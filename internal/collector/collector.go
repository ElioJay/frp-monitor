// Package collector 负责从 frps 0.37.1 Admin API 采集代理状态，归一成 model.Snapshot。
package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"frp-monitor/internal/config"
	"frp-monitor/internal/model"
)

// 需要轮询的代理类型（0.37.1 支持的几类）。
var proxyTypes = []string{"tcp", "udp", "http", "https", "stcp"}

// Collector 采集器。
type Collector struct {
	frps   config.FrpsConfig
	rule   config.GroupRule
	client *http.Client
}

// New 构造采集器。
func New(frps config.FrpsConfig, rule config.GroupRule) *Collector {
	return &Collector{
		frps:   frps,
		rule:   rule,
		client: &http.Client{Timeout: 5 * time.Second},
	}
}

// apiProxyList 对应 /api/proxy/<type> 的响应。
type apiProxyList struct {
	Proxies []apiProxy `json:"proxies"`
}

// apiProxy 对应单个代理（字段以 0.37.1 实测为准，O2 校对）。
type apiProxy struct {
	Name            string       `json:"name"`
	Status          string       `json:"status"`
	Conf            apiProxyConf `json:"conf"`
	TodayTrafficIn  int64        `json:"today_traffic_in"`
	TodayTrafficOut int64        `json:"today_traffic_out"`
	CurConns        int          `json:"cur_conns"`
	LastStartTime   string       `json:"last_start_time"`
	LastCloseTime   string       `json:"last_close_time"`
}

// apiProxyConf 只取归一端点需要的字段。
type apiProxyConf struct {
	RemotePort    int      `json:"remote_port"`
	CustomDomains []string `json:"custom_domains"`
	Subdomain     string   `json:"subdomain"`
}

// Collect 执行一次采集。frps 不可达视为正常业务状态（返回 FrpsReachable=false，不报错）。
func (c *Collector) Collect(ctx context.Context) (model.Snapshot, error) {
	snap := model.Snapshot{
		Time:    time.Now(),
		Proxies: make(map[string]model.ProxyState),
	}

	// 先探活 serverinfo，决定可达性。
	if err := c.getJSON(ctx, "/api/serverinfo", &struct{}{}); err != nil {
		snap.FrpsReachable = false
		return snap, nil
	}
	snap.FrpsReachable = true

	// 逐类型拉取代理列表。
	for _, t := range proxyTypes {
		var list apiProxyList
		if err := c.getJSON(ctx, "/api/proxy/"+t, &list); err != nil {
			// 单类型失败不致命，跳过该类型。
			continue
		}
		for _, ap := range list.Proxies {
			snap.Proxies[ap.Name] = c.toState(ap, t)
		}
	}
	return snap, nil
}

// toState 把 API 代理对象归一成 model.ProxyState。
func (c *Collector) toState(ap apiProxy, typ string) model.ProxyState {
	status := model.StatusOffline
	if ap.Status == "online" {
		status = model.StatusOnline
	}
	return model.ProxyState{
		Name:       ap.Name,
		Host:       c.rule.Host(ap.Name),
		Type:       typ,
		Endpoint:   endpoint(ap.Conf),
		Status:     status,
		TrafficIn:  ap.TodayTrafficIn,
		TrafficOut: ap.TodayTrafficOut,
		CurConns:   ap.CurConns,
		LastStart:  ap.LastStartTime,
		LastClose:  ap.LastCloseTime,
	}
}

// endpoint 从 conf 推导对外端点。
func endpoint(conf apiProxyConf) string {
	if conf.RemotePort > 0 {
		return fmt.Sprintf(":%d", conf.RemotePort)
	}
	if len(conf.CustomDomains) > 0 {
		return conf.CustomDomains[0]
	}
	return conf.Subdomain
}

// getJSON 发起带 Basic Auth 的 GET 并解析 JSON。
func (c *Collector) getJSON(ctx context.Context, path string, out interface{}) error {
	url := "http://" + c.frps.APIAddr + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.frps.APIUser, c.frps.APIPassword)
	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: status %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
