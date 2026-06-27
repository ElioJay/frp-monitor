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

// Config 是 frp-monitor 的总配置。
type Config struct {
	Frps         FrpsConfig     `yaml:"frps"`
	PollInterval Duration       `yaml:"poll_interval"`
	GroupRule    GroupRule      `yaml:"group_rule"`
	Database     DatabaseConfig `yaml:"database"`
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
	return &cfg, nil
}
