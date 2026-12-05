package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"dadu/internal/clientconfig"
	"dadu/internal/host"
	"dadu/internal/lesson"
	"dadu/internal/roster"
	"dadu/internal/server"
	"dadu/internal/student"
	"dadu/internal/webui"
)

func main() {
	os.Exit(run())
}

func run() int {
	port := flag.Int("port", 18280, "HTTP listen port")
	lessonPath := flag.String("lesson", "", "open this .dadu file on startup")
	headless := flag.Bool("headless", false, "run the HTTP service only; open the teacher UI in a local browser")
	rosterPath := flag.String("roster", "", "path to student-list.py (default: next to the executable)")
	flag.Parse()

	logger := log.New(os.Stdout, "[dadu-teacher] ", log.LstdFlags)

	var les *lesson.Lesson
	if *lessonPath != "" {
		opened, err := lesson.Open(*lessonPath)
		if err != nil {
			logger.Printf("open lesson: %v", err)
			return 2
		}
		les = opened
	} else {
		les = lesson.NewDefault()
	}

	var ros *roster.Roster
	resolvedRoster := *rosterPath
	if resolvedRoster == "" {
		dir := exeDir()
		resolvedRoster = filepath.Join(dir, "student-list.py")
		if !fileExists(resolvedRoster) {
			resolvedRoster = filepath.Join(dir, "roster.json")
		}
	}
	if fileExists(resolvedRoster) {
		if r, err := roster.Load(resolvedRoster); err != nil {
			logger.Printf("roster: %v", err)
		} else {
			ros = r
			logger.Printf("loaded roster from %s", resolvedRoster)
		}
	}
	if ros == nil {
		ros = roster.LoadEmpty()
	}

	addr := fmt.Sprintf("0.0.0.0:%d", *port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		logger.Printf("cannot listen on %s (another teacher instance running?): %v", addr, err)
		return 1
	}
	defer listener.Close()

	var browserJupyterURL string
	cfg, err := clientconfig.Read(exeDir())
	if err != nil {
		logger.Printf("read Python execution configuration: %v", err)
	} else if target, err := clientconfig.LocalJupyterURL(cfg.JupyterServer); err != nil {
		logger.Printf("browser student Jupyter: %v", err)
	} else if target != nil {
		browserJupyterURL = target.String()
	}
	teacherJupyter := cfg.JupyterServer
	if strings.TrimSpace(teacherJupyter) == "" {
		teacherJupyter = "http://127.0.0.1:7655"
	}
	executor := student.StartExecutor(logger, student.JupyterConfig{Server: teacherJupyter, Token: cfg.JupyterToken})
	defer executor.Close()
	srv := server.New(server.Config{
		Logger: logger, WebFS: webui.FS(), Roster: ros, Lesson: les,
		BrowserJupyterURL: browserJupyterURL, TeacherExecutor: executor,
	})

	url := fmt.Sprintf("http://127.0.0.1:%d/teacher", *port)
	serveErr := make(chan error, 1)
	go func() {
		err := http.Serve(listener, srv.Handler())
		logger.Printf("http server: %v", err)
		serveErr <- err
	}()
	if *headless {
		logger.Printf("teacher UI (this machine): %s", url)
		logger.Printf("student UI (LAN):          http://<本机局域网IP>:%d/student", *port)
		termination, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		select {
		case <-serveErr:
			return 1
		case <-termination.Done():
			return 0
		}
	}

	logger.Printf("opening teacher UI at %s", url)
	return host.Run(host.Options{
		URL:         url,
		Title:       "dadu 老师端",
		Width:       1280,
		Height:      800,
		Fullscreen:  true,
		TeacherMode: true,
	})
}

func exeDir() string {
	executable, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(executable)
}

func fileExists(name string) bool {
	info, err := os.Stat(name)
	return err == nil && !info.IsDir()
}
