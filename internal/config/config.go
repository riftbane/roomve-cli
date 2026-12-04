// Package config keeps the settings and the credentials of wr in one file of the user's config folder
// (~/.config/roomve/config.json on Linux), readable only by its owner.
package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DefaultHost is the Roomve Workspace that wr talks to when nothing else is set.
const DefaultHost = "workspace.roomve.it"

// Auth is how wr proves who it is: an OAuth session (wr login in the browser) or a personal token (rmcp_…).
type Auth struct {
	Kind         string    `json:"kind"` // "oauth" or "token"
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	ClientID     string    `json:"client_id,omitempty"`
	TokenURL     string    `json:"token_url,omitempty"`
	RevokeURL    string    `json:"revoke_url,omitempty"`
	User         string    `json:"user,omitempty"`
}

// Config is the content of config.json.
type Config struct {
	Host    string `json:"host,omitempty"`
	Project string `json:"project,omitempty"` // default project, set with `wr project use`
	Auth    *Auth  `json:"auth,omitempty"`
}

// Dir is the folder of config.json; ROOMVE_CONFIG_DIR moves it.
func Dir() (string, error) {
	if d := os.Getenv("ROOMVE_CONFIG_DIR"); d != "" {
		return d, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "roomve"), nil
}

func path() (string, error) {
	d, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "config.json"), nil
}

// Load reads config.json; a missing file is an empty config.
func Load() (*Config, error) {
	p, err := path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, errors.New("config file " + p + " is not valid JSON: " + err.Error())
	}
	return &c, nil
}

// Save writes config.json atomically with mode 0600.
func (c *Config) Save() error {
	p, err := path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// HostName is the host in use: ROOMVE_HOST, then the config, then the default.
func (c *Config) HostName() string {
	h := os.Getenv("ROOMVE_HOST")
	if h == "" {
		h = c.Host
	}
	if h == "" {
		h = DefaultHost
	}
	h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
	return strings.TrimRight(h, "/")
}

// BaseURL is the origin of the host; http only for localhost, to test against a local server.
func (c *Config) BaseURL() string {
	h := c.HostName()
	if strings.HasPrefix(h, "localhost") || strings.HasPrefix(h, "127.0.0.1") {
		return "http://" + h
	}
	return "https://" + h
}

// MCPURL is the MCP endpoint of the host.
func (c *Config) MCPURL() string { return c.BaseURL() + "/mcp" }

// EnvToken is a token given in the environment, which wins over the saved one.
func EnvToken() string {
	if t := os.Getenv("ROOMVE_TOKEN"); t != "" {
		return t
	}
	return os.Getenv("WR_TOKEN")
}
