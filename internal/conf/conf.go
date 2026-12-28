// Package conf loads the server configuration: defaults, then the YAML file, then SMARTIOT_* environment variables.
package conf

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Data   string `yaml:"data"`   // writable data directory
	Listen string `yaml:"listen"` // web + API + device HTTP
	HTTPS  string `yaml:"https"`  // the same with TLS, e.g. ":8443"; needs cert_file and key_file
	URL    string `yaml:"url"`    // public base URL used in links sent to devices, phones and third parties
	Debug  bool   `yaml:"debug"`

	CertFile string `yaml:"cert_file"` // PEM, read again when it changes; also for MQTT unless that has its own
	KeyFile  string `yaml:"key_file"`

	DB   DB     `yaml:"db"`
	TSDB TSDB   `yaml:"tsdb"`
	MQTT MQTT   `yaml:"mqtt"`
	Node string `yaml:"node"` // name of this server in the records

	Secret string `yaml:"secret"` // encrypts stored credentials; generated into <data>/secret.key when empty
}

type DB struct {
	Driver  string `yaml:"driver"` // sqlite | postgres
	DSN     string `yaml:"dsn"`
	MaxOpen int    `yaml:"max_open"`
}

type TSDB struct {
	KeepDays int `yaml:"keep_days"`
}

type MQTT struct {
	Enabled  bool   `yaml:"enabled"`
	Listen   string `yaml:"listen"`
	TLS      string `yaml:"tls"`
	WS       string `yaml:"ws"`
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
	CAFile   string `yaml:"ca_file"` // set to require client certificates on the TLS listener
}

func Default() *Config {
	return &Config{
		Data: "data", Listen: ":8080",
		DB:   DB{Driver: "sqlite", MaxOpen: 40},
		TSDB: TSDB{KeepDays: 365},
		MQTT: MQTT{Enabled: true, Listen: ":1883", WS: ":8083"},
	}
}

// Load reads path (optional) and the environment. SMARTIOT_DB_DSN overrides db.dsn, and so on.
func Load(path string) (*Config, error) {
	c := Default()
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err := yaml.Unmarshal(b, c); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	}
	if err := env(c); err != nil {
		return nil, err
	}
	if c.MQTT.CertFile == "" {
		c.MQTT.CertFile, c.MQTT.KeyFile = c.CertFile, c.KeyFile
	}
	if c.HTTPS != "" && c.CertFile == "" {
		return nil, errors.New("https needs cert_file and key_file")
	}
	if c.Node == "" {
		c.Node, _ = os.Hostname()
	}
	abs, err := filepath.Abs(c.Data)
	if err != nil {
		return nil, err
	}
	c.Data = abs
	if err := os.MkdirAll(c.Data, 0o755); err != nil {
		return nil, err
	}
	if c.DB.Driver == "sqlite" && c.DB.DSN == "" {
		c.DB.DSN = filepath.Join(c.Data, "smartiot.db")
	}
	if c.DB.DSN == "" {
		return nil, errors.New("db.dsn is empty")
	}
	if c.Secret == "" {
		if c.Secret, err = secretFile(filepath.Join(c.Data, "secret.key")); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func secretFile(p string) (string, error) {
	b, err := os.ReadFile(p)
	if err == nil {
		if s := strings.TrimSpace(string(b)); len(s) >= 32 {
			return s, nil
		}
		// Replacing a damaged key would make every stored credential unreadable, so stop instead.
		return "", fmt.Errorf("%s is damaged: restore it from a backup", p)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		return "", err
	}
	s := hex.EncodeToString(k)
	return s, os.WriteFile(p, []byte(s), 0o600)
}

func env(c *Config) error {
	str := map[string]*string{
		"DATA": &c.Data, "LISTEN": &c.Listen, "HTTPS": &c.HTTPS, "CERT_FILE": &c.CertFile, "KEY_FILE": &c.KeyFile, "URL": &c.URL, "SECRET": &c.Secret,
		"DB_DRIVER": &c.DB.Driver, "DB_DSN": &c.DB.DSN, "NODE": &c.Node,
		"MQTT_LISTEN": &c.MQTT.Listen, "MQTT_TLS": &c.MQTT.TLS, "MQTT_WS": &c.MQTT.WS, "MQTT_CERT": &c.MQTT.CertFile, "MQTT_KEY": &c.MQTT.KeyFile,
		"MQTT_CA": &c.MQTT.CAFile,
	}
	for k, p := range str {
		if v, ok := os.LookupEnv("SMARTIOT_" + k); ok {
			*p = v
		}
	}
	bools := map[string]*bool{
		"DEBUG": &c.Debug, "MQTT_ENABLED": &c.MQTT.Enabled,
	}
	for k, p := range bools {
		if v, ok := os.LookupEnv("SMARTIOT_" + k); ok {
			b, err := strconv.ParseBool(v)
			if err != nil {
				return fmt.Errorf("SMARTIOT_%s: %w", k, err)
			}
			*p = b
		}
	}
	return nil
}
