package config

import (
	"os"

	"gopkg.in/yaml.v3"
)

type ServerConfig struct {
	Listen         string   `yaml:"listen" json:"listen"`
	TrustedProxies []string `yaml:"trusted_proxies" json:"trusted_proxies"`
	DataDir        string   `yaml:"data_dir" json:"data_dir"`
}

type NodeConfig struct {
	Name         string `yaml:"name" json:"name"`
	Location     string `yaml:"location" json:"location"`
	Provider     string `yaml:"provider" json:"provider"`
	IPv4Endpoint string `yaml:"ipv4_endpoint" json:"ipv4_endpoint"`
	IPv6Endpoint string `yaml:"ipv6_endpoint" json:"ipv6_endpoint"`
	H3Endpoint   string `yaml:"h3_endpoint" json:"h3_endpoint"`
}

type SecurityConfig struct {
	DailyTrafficGB     int64  `yaml:"daily_traffic_gb" json:"daily_traffic_gb"`
	PerIPHourlyGB      int64  `yaml:"per_ip_hourly_gb" json:"per_ip_hourly_gb"`
	MaxConcurrentPerIP int    `yaml:"max_concurrent_per_ip" json:"max_concurrent_per_ip"`
	MTRPerHour         int    `yaml:"mtr_per_hour" json:"mtr_per_hour"`
	AllowCustomTarget  bool   `yaml:"allow_custom_target" json:"allow_custom_target"`
	EnableGeoIP        bool   `yaml:"enable_geoip" json:"enable_geoip"`
	PrivateTokenOnly   bool   `yaml:"private_token_only" json:"private_token_only"`
	AdminSecret        string `yaml:"admin_secret" json:"-"`
}

type Config struct {
	Server   ServerConfig   `yaml:"server" json:"server"`
	Node     NodeConfig     `yaml:"node" json:"node"`
	Security SecurityConfig `yaml:"security" json:"security"`
}

func Default() *Config {
	return &Config{
		Server: ServerConfig{
			Listen:         "127.0.0.1:8080",
			TrustedProxies: []string{"127.0.0.1", "::1"},
			DataDir:        "./data",
		},
		Node: NodeConfig{
			Name:     "Sun VPS Node",
			Location: "Local Dev / San Jose, US",
			Provider: "Sun Cloud",
		},
		Security: SecurityConfig{
			DailyTrafficGB:     100,
			PerIPHourlyGB:      5,
			MaxConcurrentPerIP: 16,
			MTRPerHour:         10,
			AllowCustomTarget:  true,
			EnableGeoIP:        true,
			PrivateTokenOnly:   false,
			AdminSecret:        "sun-admin-secret-change-me",
		},
	}
}

func Load(path string) (*Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return nil, err
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	if cfg.Server.Listen == "" {
		cfg.Server.Listen = "127.0.0.1:8080"
	}
	if cfg.Server.DataDir == "" {
		cfg.Server.DataDir = "./data"
	}
	if cfg.Security.MaxConcurrentPerIP <= 0 {
		cfg.Security.MaxConcurrentPerIP = 16
	}
	return cfg, nil
}
