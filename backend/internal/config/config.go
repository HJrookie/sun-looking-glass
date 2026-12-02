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
	// 一键开关：设为 false 则进入“纯安全 Looking Glass 模式”，彻底关闭下载/上传大流量测速，仅保留 Ping 与 MTR/Traceroute
	EnableSpeedtest    bool  `yaml:"enable_speedtest" json:"enable_speedtest"`
	EnableStaticFiles  bool  `yaml:"enable_static_files" json:"enable_static_files"`
	DailyTrafficGB     int64 `yaml:"daily_traffic_gb" json:"daily_traffic_gb"`
	MonthlyTrafficGB   int64 `yaml:"monthly_traffic_gb" json:"monthly_traffic_gb"`
	PerIPHourlyGB      int64 `yaml:"per_ip_hourly_gb" json:"per_ip_hourly_gb"`
	MaxConcurrentPerIP int   `yaml:"max_concurrent_per_ip" json:"max_concurrent_per_ip"`
	MaxGlobalConcurrent int  `yaml:"max_global_concurrent" json:"max_global_concurrent"`
	IPRequestsPerMinute int  `yaml:"ip_requests_per_minute" json:"ip_requests_per_minute"`
	MaxDownloadMBPerReq int64 `yaml:"max_download_mb_per_req" json:"max_download_mb_per_req"`
	MaxUploadMBPerReq   int64 `yaml:"max_upload_mb_per_req" json:"max_upload_mb_per_req"`
	MaxEgressMbps       int64 `yaml:"max_egress_mbps" json:"max_egress_mbps"`
	EnduranceSeconds    int   `yaml:"endurance_seconds" json:"endurance_seconds"`
	RequireSessionTicket bool `yaml:"require_session_ticket" json:"require_session_ticket"`

	MTRPerHour        int    `yaml:"mtr_per_hour" json:"mtr_per_hour"`
	AllowCustomTarget bool   `yaml:"allow_custom_target" json:"allow_custom_target"`
	EnableGeoIP       bool   `yaml:"enable_geoip" json:"enable_geoip"`
	PrivateTokenOnly  bool   `yaml:"private_token_only" json:"private_token_only"`
	AdminSecret       string `yaml:"admin_secret" json:"-"`

	TurnstileSiteKey   string   `yaml:"turnstile_site_key" json:"turnstile_site_key"`
	TurnstileSecretKey string   `yaml:"turnstile_secret_key" json:"-"`
	TurnstileHostnames []string `yaml:"turnstile_hostnames" json:"-"`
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
			Location: "",
			Provider: "",
		},
		Security: SecurityConfig{
			EnableSpeedtest:      true,
			EnableStaticFiles:    false,
			DailyTrafficGB:       50,
			MonthlyTrafficGB:     300,
			PerIPHourlyGB:        2,
			MaxConcurrentPerIP:   8,
			MaxGlobalConcurrent:  24,
			IPRequestsPerMinute:  60,
			MaxDownloadMBPerReq:  64,
			MaxUploadMBPerReq:    32,
			MaxEgressMbps:        0,
			EnduranceSeconds:     10,
			RequireSessionTicket: true,
			MTRPerHour:           10,
			AllowCustomTarget:    true,
			EnableGeoIP:          true,
			PrivateTokenOnly:     false,
			AdminSecret:          "sun-admin-secret-change-me",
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
		cfg.Security.MaxConcurrentPerIP = 8
	}
	if cfg.Security.MaxGlobalConcurrent <= 0 {
		cfg.Security.MaxGlobalConcurrent = 24
	}
	if cfg.Security.MaxDownloadMBPerReq <= 0 {
		cfg.Security.MaxDownloadMBPerReq = 64
	}
	if cfg.Security.MaxUploadMBPerReq <= 0 {
		cfg.Security.MaxUploadMBPerReq = 32
	}
	if cfg.Security.EnduranceSeconds <= 0 || cfg.Security.EnduranceSeconds > 30 {
		cfg.Security.EnduranceSeconds = 10
	}
	return cfg, nil
}
