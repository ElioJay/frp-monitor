package alerter

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/smtp"
	"net/url"
	"strconv"
	"strings"
	"time"

	"frp-monitor/internal/config"
)

// NotifiersFromConfig 根据配置构建启用的渠道。
func NotifiersFromConfig(c config.AlertConfig) []Notifier {
	var ns []Notifier
	if c.Channels.DingTalk.Enabled && c.Channels.DingTalk.Webhook != "" {
		ns = append(ns, &DingTalk{Webhook: c.Channels.DingTalk.Webhook, Secret: c.Channels.DingTalk.Secret, Client: http.DefaultClient})
	}
	if c.Channels.WeCom.Enabled && c.Channels.WeCom.Webhook != "" {
		ns = append(ns, &WeCom{Webhook: c.Channels.WeCom.Webhook, Client: http.DefaultClient})
	}
	if c.Channels.Email.Enabled && c.Channels.Email.SMTP != "" {
		ns = append(ns, &Email{
			Addr: c.Channels.Email.SMTP, Username: c.Channels.Email.Username,
			Password: c.Channels.Email.Password, From: c.Channels.Email.From, To: c.Channels.Email.To,
		})
	}
	return ns
}

// DingTalk 钉钉机器人渠道。
type DingTalk struct {
	Webhook string
	Secret  string
	Client  *http.Client
}

func (d *DingTalk) Name() string { return "dingtalk" }

func (d *DingTalk) Send(ctx context.Context, m Message) error {
	body, _ := json.Marshal(map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": m.Title() + "\n" + m.Text()},
	})
	u := d.Webhook
	// 若配置了加签密钥，按钉钉规则计算 timestamp + sign。
	if d.Secret != "" {
		ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
		mac := hmac.New(sha256.New, []byte(d.Secret))
		mac.Write([]byte(ts + "\n" + d.Secret))
		sign := base64.StdEncoding.EncodeToString(mac.Sum(nil))
		u += "&timestamp=" + ts + "&sign=" + url.QueryEscape(sign)
	}
	return postJSON(ctx, d.Client, u, body)
}

// WeCom 企业微信机器人渠道。
type WeCom struct {
	Webhook string
	Client  *http.Client
}

func (w *WeCom) Name() string { return "wecom" }

func (w *WeCom) Send(ctx context.Context, m Message) error {
	body, _ := json.Marshal(map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": m.Title() + "\n" + m.Text()},
	})
	return postJSON(ctx, w.Client, w.Webhook, body)
}

// Email 邮件（SMTP）渠道。
type Email struct {
	Addr     string // host:port
	Username string
	Password string
	From     string
	To       []string
}

func (e *Email) Name() string { return "email" }

func (e *Email) Send(ctx context.Context, m Message) error {
	host := e.Addr
	if i := strings.LastIndex(e.Addr, ":"); i > 0 {
		host = e.Addr[:i]
	}
	from := e.From
	if from == "" {
		from = e.Username
	}
	msg := "From: " + from + "\r\n" +
		"To: " + strings.Join(e.To, ",") + "\r\n" +
		"Subject: " + m.Title() + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"\r\n" + m.Text() + "\r\n"
	var auth smtp.Auth
	if e.Username != "" {
		auth = smtp.PlainAuth("", e.Username, e.Password, host)
	}
	return smtp.SendMail(e.Addr, auth, from, e.To, []byte(msg))
}

// postJSON 发送 JSON POST，并校验 HTTP 200。
func postJSON(ctx context.Context, client *http.Client, target string, body []byte) error {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
