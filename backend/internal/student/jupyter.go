package student

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type executorStatus struct {
	Engine   string   `json:"engine"`
	State    string   `json:"state"`
	Detail   string   `json:"detail,omitempty"`
	KernelID string   `json:"kernelId,omitempty"`
	Kernels  []string `json:"kernels,omitempty"`
}

type JupyterConfig struct {
	Server string
	Token  string
}

var jupyterHTTP = &http.Client{
	Timeout:   2 * time.Second,
	Transport: loopbackTransport,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

type jupyter struct {
	mu     sync.RWMutex
	status executorStatus
	url    *url.URL
	token  string
}

func (j *jupyter) ready(target *url.URL, token, name string, kernels []string, kernelID string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.url, j.token = target, token
	j.status = executorStatus{Engine: "jupyter", State: "ready", Detail: name, KernelID: kernelID, Kernels: kernels}
}

func (j *jupyter) connect(ctx context.Context, timeout time.Duration, target *url.URL, token string) error {
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	name, kernels, kernelID, err := readyKernel(probeCtx, target, token)
	cancel()
	if err != nil {
		return err
	}
	j.ready(target, token, name, kernels, kernelID)
	<-ctx.Done()
	deleteJupyterKernel(target, token, kernelID)
	return nil
}

func (j *jupyter) snapshot() (executorStatus, *url.URL, string) {
	j.mu.RLock()
	defer j.mu.RUnlock()
	return j.status, j.url, j.token
}

func (j *jupyter) fallback(state, detail string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.status = executorStatus{Engine: "python", State: state, Detail: detail}
	j.url = nil
	j.token = ""
}

var errNoPythonKernel = errors.New("no usable Python kernel")

func readyKernel(ctx context.Context, target *url.URL, token string) (string, []string, string, error) {
	var specs struct {
		Kernels map[string]struct {
			Spec struct{ Language string } `json:"spec"`
		} `json:"kernelspecs"`
	}
	if err := jupyterJSON(ctx, jupyterHTTP, target, token, "GET", "/api/kernelspecs", nil, &specs); err != nil {
		return "", nil, "", err
	}

	var candidates []string
	if spec, ok := specs.Kernels["python3"]; ok && strings.EqualFold(spec.Spec.Language, "python") {
		candidates = append(candidates, "python3")
	}
	for name, spec := range specs.Kernels {
		if name != "python3" && strings.EqualFold(spec.Spec.Language, "python") {
			candidates = append(candidates, name)
		}
	}
	for _, name := range candidates {
		var kernel struct{ ID string }
		body, _ := json.Marshal(map[string]string{"name": name})
		if err := jupyterJSON(ctx, jupyterHTTP, target, token, "POST", "/api/kernels", body, &kernel); err != nil || kernel.ID == "" {
			continue
		}
		verifyCtx, cancel := ctx, func() {}
		if len(candidates) > 1 {
			verifyCtx, cancel = context.WithTimeout(ctx, 6*time.Second)
		}
		err := verifyPythonKernel(verifyCtx, target, token, kernel.ID)
		cancel()
		if err == nil {
			return name, candidates, kernel.ID, nil
		}
		deleteJupyterKernel(target, token, kernel.ID)
	}
	if err := ctx.Err(); err != nil {
		return "", nil, "", err
	}
	return "", nil, "", errNoPythonKernel
}

func deleteJupyterKernel(target *url.URL, token, id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = jupyterJSON(ctx, jupyterHTTP, target, token, "DELETE", "/api/kernels/"+url.PathEscape(id), nil, nil)
}

func setJupyterToken(headers http.Header, token string) {
	if token != "" {
		headers.Set("Authorization", "token "+token)
	}
}

func jupyterJSON(ctx context.Context, client *http.Client, target *url.URL, token, method, path string, body []byte, data any) error {
	req, err := http.NewRequestWithContext(ctx, method, target.String()+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	setJupyterToken(req.Header, token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Jupyter returned HTTP %d", resp.StatusCode)
	}
	if data == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(data)
}

func verifyPythonKernel(ctx context.Context, target *url.URL, token, id string) error {
	channel := "ws://" + target.Host + "/api/kernels/" + url.PathEscape(id) + "/channels"
	headers := make(http.Header)
	setJupyterToken(headers, token)
	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	ws, resp, err := dialer.DialContext(ctx, channel, headers)
	if err != nil {
		if resp != nil {
			resp.Body.Close()
		}
		return err
	}
	defer ws.Close()
	go func() {
		<-ctx.Done()
		_ = ws.Close()
	}()
	msgID, err := randomToken()
	if err != nil {
		return err
	}
	header := map[string]string{"msg_id": msgID, "msg_type": "kernel_info_request", "version": "5.3",
		"session": msgID, "username": "dadu", "date": time.Now().UTC().Format(time.RFC3339)}
	err = ws.WriteJSON(map[string]any{
		"header": header, "channel": "shell", "parent_header": map[string]any{},
		"metadata": map[string]any{}, "content": map[string]any{},
	})
	if err != nil {
		return err
	}
	ws.SetReadLimit(1 << 20)
	for {
		var msg struct {
			Header struct {
				Type string `json:"msg_type"`
			} `json:"header"`
			Parent struct {
				ID string `json:"msg_id"`
			} `json:"parent_header"`
			Content struct {
				Language struct{ Name string } `json:"language_info"`
			} `json:"content"`
		}
		if err := ws.ReadJSON(&msg); err != nil {
			return err
		}
		if msg.Header.Type == "kernel_info_reply" && msg.Parent.ID == msgID {
			if strings.EqualFold(msg.Content.Language.Name, "python") {
				return nil
			}
			return errNoPythonKernel
		}
	}
}
