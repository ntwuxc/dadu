package main

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"dadu/internal/clientconfig"
	"dadu/internal/host"
	"dadu/internal/student"
	"dadu/internal/webui"
)

func main() {
	os.Exit(run())
}

func run() int {
	serverURL := flag.String("server", "", "teacher server URL, e.g. http://192.168.1.100:18280")
	flag.Parse()

	logger := log.New(os.Stdout, "[dadu-student] ", log.LstdFlags)
	executable, err := os.Executable()
	if err != nil {
		logger.Printf("locate executable: %v", err)
		return 2
	}
	cfg, err := clientconfig.Read(filepath.Dir(executable))
	if err != nil {
		logger.Printf("read client configuration: %v", err)
		host.ShowError("dadu 学生端配置错误", err.Error())
		return 2
	}
	if *serverURL == "" {
		*serverURL = cfg.Server
	}
	if *serverURL == "" {
		logger.Printf("no teacher server configured; pass -server or provide dadu-client-config.json")
		host.ShowError(
			"dadu 学生端未配置",
			"没有找到老师端地址。\n\n"+
				"请编辑学生端同目录下的 dadu-client-config.json，例如：\n"+
				"{\"server\":\"http://192.168.1.100:18280\"}\n\n"+
				"也可以从终端运行：\n"+
				"./DADU-Student -server http://老师机IP:18280",
		)
		return 2
	}

	desktop, err := student.Start(*serverURL, webui.FS(), logger, student.JupyterConfig{
		Server: cfg.JupyterServer,
		Token:  cfg.JupyterToken,
	})
	if err != nil {
		logger.Printf("cannot start embedded student UI: %v", err)
		host.ShowError("dadu 学生端", err.Error())
		return 1
	}
	defer desktop.Close()

	termination := make(chan os.Signal, 1)
	signal.Notify(termination, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(termination)
	closed := make(chan struct{})
	defer close(closed)
	go func() {
		select {
		case <-termination:
			desktop.Close()
			os.Exit(0)
		case <-closed:
		}
	}()

	return host.Run(host.Options{
		URL:       desktop.URL,
		Title:     "dadu 学生端",
		Maximized: true,
	})
}
