package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type Config struct {
	AutoConvert     bool `json:"autoConvert"`
	ReplaceOriginal bool `json:"replaceOriginal"`
	KeepLTC         bool `json:"keepLTC"`
}

func configPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "TCStamper", "config.json")
}

func loadConfig() Config {
	cfg := Config{KeepLTC: true}
	data, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(data, &cfg)
	return cfg
}

func saveConfig(cfg Config) {
	p := configPath()
	_ = os.MkdirAll(filepath.Dir(p), 0755)
	if data, err := json.MarshalIndent(cfg, "", "  "); err == nil {
		_ = os.WriteFile(p, data, 0644)
	}
}
