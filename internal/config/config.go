// Package config 负责加载与校验 frp-monitor 的 YAML 配置。
package config

import (
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Duration 是 time.Duration 的包装，支持从 yaml 字符串（如 "15s"）解析。
type Duration time.Duration

// UnmarshalYAML 实现把 "15s" 这类字符串解析为 Duration。
func (d *Duration) UnmarshalYAML(value *yaml.Node) error {
	var s string
	if err := value.Decode(&s); err != nil {
		return err
	}
	parsed, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", s, err)
	}
	*d = Duration(parsed)
	return nil
}

// Std 返回标准库 time.Duration。
func (d Duration) Std() time.Duration { return time.Duration(d) }

// GroupRule 描述如何从代理名提取 host。
type GroupRule struct {
	Separators []string `yaml:"separators"` // 分隔符，按顺序优先匹配
	Segment    int      `yaml:"segment"`    // 取切分后的第几段
}

// Host 按规则从代理名计算 host：优先用第一个命中的分隔符切分，取 segment 段；无分隔符返回原名。
func (g GroupRule) Host(name string) string {
	for _, sep := range g.Separators {
		if sep != "" && strings.Contains(name, sep) {
			parts := strings.Split(name, sep)
			if g.Segment >= 0 && g.Segment < len(parts) {
				return parts[g.Segment]
			}
			return parts[0]
		}
	}
	return name
}

// FrpsConfig 是 frps Admin API 的连接配置。
type FrpsConfig struct {
	APIAddr     string `yaml:"api_addr"`
	APIUser     string `yaml:"api_user"`
	APIPassword string `yaml:"api_password"`
}

// DatabaseConfig 是存储配置。
type DatabaseConfig struct {
	Path string `yaml:"path"`
}

// WebUser 是一个 Web 登录账号（密码以 bcrypt 哈希存储）。
type WebUser struct {
	Name         string `yaml:"name"`
	PasswordHash string `yaml:"password_hash"`
}

// WebConfig 是 Web 服务配置。
type WebConfig struct {
	Listen string    `yaml:"listen"` // 监听地址，如 0.0.0.0:8080
	Users  []WebUser `yaml:"users"`  // 登录账号列表
}

// DingTalkConfig 钉钉机器人配置。
type DingTalkConfig struct {
	Enabled bool   `yaml:"enabled"`
	Webhook string `yaml:"webhook"`
	Secret  string `yaml:"secret"` // 可选：加签密钥
}

// WeComConfig 企业微信机器人配置。
type WeComConfig struct {
	Enabled bool   `yaml:"enabled"`
	Webhook string `yaml:"webhook"`
}

// EmailConfig 邮件（SMTP）配置。
type EmailConfig struct {
	Enabled  bool     `yaml:"enabled"`
	SMTP     string   `yaml:"smtp"` // host:port
	Username string   `yaml:"username"`
	Password string   `yaml:"password"`
	From     string   `yaml:"from"`
	To       []string `yaml:"to"`
}

// ChannelsConfig 告警渠道集合。
type ChannelsConfig struct {
	DingTalk DingTalkConfig `yaml:"dingtalk"`
	WeCom    WeComConfig    `yaml:"wecom"`
	Email    EmailConfig    `yaml:"email"`
}

// AlertConfig 告警配置。
type AlertConfig struct {
	OfflineThreshold int            `yaml:"offline_threshold"` // 连续 N 次 offline 才确认下线
	Cooldown         Duration       `yaml:"cooldown"`          // 同代理告警冷却
	Channels         ChannelsConfig `yaml:"channels"`
}

// Config 是 frp-monitor 的总配置。
type Config struct {
	Frps         FrpsConfig     `yaml:"frps"`
	PollInterval Duration       `yaml:"poll_interval"`
	GroupRule    GroupRule      `yaml:"group_rule"`
	Database     DatabaseConfig `yaml:"database"`
	Web          WebConfig      `yaml:"web"`
	Alert        AlertConfig    `yaml:"alert"`
}

// Load 读取并解析配置文件。
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.PollInterval.Std() <= 0 {
		return nil, fmt.Errorf("poll_interval must be > 0")
	}
	if cfg.Database.Path == "" {
		return nil, fmt.Errorf("database.path is required")
	}

	// 合理默认值：未配置时给出可用缺省。
	if cfg.Web.Listen == "" {
		cfg.Web.Listen = "0.0.0.0:8080"
	}
	if cfg.Alert.OfflineThreshold <= 0 {
		cfg.Alert.OfflineThreshold = 1
	}
	if cfg.Alert.Cooldown.Std() <= 0 {
		cfg.Alert.Cooldown = Duration(5 * time.Minute)
	}
	return &cfg, nil
}
