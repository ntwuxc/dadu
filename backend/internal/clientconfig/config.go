package clientconfig

import (
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Config struct {
	Server        string `json:"server"`
	JupyterServer string `json:"jupyter server"`
	JupyterToken  string `json:"jupyter token"`
}

func Read(dir string) (Config, error) {
	path := filepath.Join(dir, "dadu-client-config.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		path = filepath.Join(dir, "dadu-student.json")
		data, err = os.ReadFile(path)
	}
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, err
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, errors.New("无法解析 " + filepath.Base(path) + "，请检查 JSON 格式")
	}
	return cfg, nil
}

func LocalJupyterURL(address string) (*url.URL, error) {
	address = strings.TrimSpace(address)
	if address == "" {
		return nil, nil
	}
	target, err := url.Parse(address)
	if err == nil && target.Scheme == "http" && target.User == nil &&
		target.RawQuery == "" && !target.ForceQuery && target.Fragment == "" &&
		(target.Path == "" || target.Path == "/") {
		host := target.Hostname()
		if strings.EqualFold(host, "localhost") {
			host = "127.0.0.1"
		}
		port, portErr := strconv.Atoi(target.Port())
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() && portErr == nil && port > 0 && port <= 65535 {
			return &url.URL{Scheme: "http", Host: net.JoinHostPort(ip.String(), strconv.Itoa(port))}, nil
		}
	}
	return nil, errors.New("jupyter server 应为带端口的本机 HTTP 地址，例如 http://127.0.0.1:7655")
}
