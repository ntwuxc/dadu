package student

import (
	"context"
	"log"
	"net/http"
	"net/http/httputil"
	"strings"
	"time"

	"dadu/internal/clientconfig"
)

// Executor owns the execution environment and the lifetime of its processes.
// Its HTTP handler must be mounted behind the caller's local access checks.
type Executor struct {
	ctx     context.Context
	cancel  context.CancelFunc
	logger  *log.Logger
	done    chan struct{}
	jupyter jupyter
	native  nativeRunner
}

func StartExecutor(logger *log.Logger, config JupyterConfig) *Executor {
	return startExecutor(logger, defaultStartupTimeout, config)
}

func startExecutor(logger *log.Logger, timeout time.Duration, config JupyterConfig) *Executor {
	ctx, cancel := context.WithCancel(context.Background())
	e := &Executor{ctx: ctx, cancel: cancel, logger: logger, done: make(chan struct{})}
	e.jupyter.status = executorStatus{Engine: "jupyter", State: "starting"}
	go func() {
		defer close(e.done)
		target, err := clientconfig.LocalJupyterURL(config.Server)
		var detail string
		switch {
		case err != nil:
			logger.Printf("configured Jupyter unavailable: %v", err)
			detail = "本机 Jupyter 地址配置无效"
		case target != nil:
			err := e.jupyter.connect(ctx, timeout, target, config.Token)
			if err == nil || ctx.Err() != nil {
				return
			}
			logger.Printf("configured Jupyter unavailable: %v", err)
			detail = "配置的本机 Jupyter 不可用"
		}
		e.jupyter.fallback("starting", detail)
		if _, err := findPython(ctx); err != nil {
			if ctx.Err() == nil {
				e.jupyter.fallback("unavailable", err.Error())
			}
			return
		}
		e.jupyter.fallback("ready", detail)
	}()
	return e
}

func (e *Executor) Close() {
	e.cancel()
	e.native.wait()
	<-e.done
}

func (e *Executor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case r.URL.Path == "/desktop/status" && r.Method == http.MethodGet:
		status, _, _ := e.jupyter.snapshot()
		sendJSON(w, status)
	case r.URL.Path == "/desktop/python" && r.Method == http.MethodGet:
		e.native.serve(e.ctx, w, r)
	case strings.HasPrefix(r.URL.Path, "/desktop/jupyter/"):
		e.serveJupyter(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (e *Executor) serveJupyter(w http.ResponseWriter, r *http.Request) {
	status, target, token := e.jupyter.snapshot()
	if target == nil {
		http.Error(w, "Jupyter unavailable", http.StatusServiceUnavailable)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/desktop/jupyter")
	kernel := "/api/kernels/" + status.KernelID
	switch {
	case (path == kernel || path == kernel+"/channels") && r.Method == http.MethodGet:
	case (path == kernel+"/interrupt" || path == kernel+"/restart") && r.Method == http.MethodPost:
	default:
		http.NotFound(w, r)
		return
	}
	proxy := newProxy(target, e.logger)
	proxy.Rewrite = func(pr *httputil.ProxyRequest) {
		pr.SetURL(target)
		pr.Out.URL.Path, pr.Out.URL.RawPath, pr.Out.URL.RawQuery = path, "", ""
		removeClientHeaders(pr.Out)
		setJupyterToken(pr.Out.Header, token)
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		clearResponseHeaders(resp)
		if resp.StatusCode == http.StatusSwitchingProtocols {
			resp.Header.Set("Sec-WebSocket-Protocol", r.Header.Get("Sec-WebSocket-Protocol"))
		} else {
			resp.Header.Set("Content-Type", "application/json; charset=utf-8")
		}
		return nil
	}
	proxy.ServeHTTP(w, r)
}
