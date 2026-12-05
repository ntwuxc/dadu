package student

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
)

type interpreter struct {
	path string
	args []string
}

func pythonCommands() []interpreter {
	var commands []interpreter
	names := []string{"python3"}
	if runtime.GOOS == "windows" {
		names = []string{"python3.exe", "python.exe", "py.exe"}
	}
	for _, name := range names {
		path, err := exec.LookPath(name)
		if err != nil || (runtime.GOOS == "windows" && strings.EqualFold(filepath.Base(filepath.Dir(path)), "WindowsApps")) {
			continue
		}
		c := interpreter{path: path}
		if name == "py.exe" {
			c.args = []string{"-3"}
		}
		commands = append(commands, c)
	}
	return commands
}

func (c interpreter) command(args ...string) *exec.Cmd {
	return exec.Command(c.path, append(append([]string(nil), c.args...), args...)...)
}

func findPython(ctx context.Context) (interpreter, error) {
	for _, command := range pythonCommands() {
		p, err := startProcess(command.command("-c", "import sys; sys.exit(sys.version_info.major != 3)"))
		if err != nil {
			continue
		}
		timer := time.NewTimer(3 * time.Second)
		select {
		case <-p.done:
			timer.Stop()
			if p.err == nil {
				return command, nil
			}
		case <-ctx.Done():
			timer.Stop()
			p.stop()
			<-p.done
			return interpreter{}, ctx.Err()
		case <-timer.C:
			p.stop()
			<-p.done
		}
	}
	return interpreter{}, errors.New("未找到可用的本机 Python 3，请安装 Python 3 并将其加入 PATH")
}

type nativeRunner struct {
	mu     sync.Mutex
	active chan struct{}
}

func (n *nativeRunner) begin(ctx context.Context) (func(), bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if ctx.Err() != nil || n.active != nil {
		return nil, false
	}
	n.active = make(chan struct{})
	return func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		close(n.active)
		n.active = nil
	}, true
}

func (n *nativeRunner) wait() {
	n.mu.Lock()
	active := n.active
	n.mu.Unlock()
	if active != nil {
		<-active
	}
}

type nativeMessage struct {
	Type   string `json:"type"`
	Text   string `json:"text,omitempty"`
	Status string `json:"status,omitempty"`
}

func (n *nativeRunner) serve(clientCtx context.Context, w http.ResponseWriter, r *http.Request) {
	finish, ok := n.begin(clientCtx)
	if !ok {
		http.Error(w, "Python is already running", http.StatusConflict)
		return
	}
	defer finish()

	upgrader := websocket.Upgrader{
		HandshakeTimeout: 5 * time.Second,
		Subprotocols:     []string{r.Header.Get("Sec-WebSocket-Protocol")},
	}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ctx, cancel := context.WithCancel(clientCtx)
	defer cancel()

	var writes sync.Mutex
	send := func(message nativeMessage) {
		writes.Lock()
		defer writes.Unlock()
		_ = ws.SetWriteDeadline(time.Now().Add(3 * time.Second))
		if err := ws.WriteJSON(message); err != nil {
			cancel()
		}
	}

	ws.SetReadLimit(2 << 20)
	_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	var request nativeMessage
	if err := ws.ReadJSON(&request); err != nil || request.Type != "run" {
		return
	}
	_ = ws.SetReadDeadline(time.Time{})

	lines := make(chan string, 8)
	go func() {
		defer cancel()
		for {
			var msg nativeMessage
			if ws.ReadJSON(&msg) != nil || msg.Type == "stop" {
				return
			}
			if msg.Type == "input" {
				select {
				case lines <- msg.Text:
				default:
					send(nativeMessage{Type: "stderr", Text: "输入队列已满，请稍后提交。\n"})
				}
			}
		}
	}()

	command, err := findPython(ctx)
	if err != nil {
		if ctx.Err() != nil {
			send(nativeMessage{Type: "done", Status: "aborted"})
		} else {
			send(nativeMessage{Type: "done", Status: "error", Text: err.Error()})
		}
		return
	}
	if err := runPython(ctx, command, request.Text, lines, send); err != nil {
		send(nativeMessage{Type: "done", Status: "error", Text: err.Error()})
	}
}

func runPython(ctx context.Context, command interpreter, code string, lines <-chan string, send func(nativeMessage)) error {
	cmd := command.command("-u", "-c", code)
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer stdin.Close()

	stdout, outWrite, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	defer outWrite.Close()
	stderr, errWrite, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stderr.Close()
	defer errWrite.Close()
	cmd.Stdout, cmd.Stderr = outWrite, errWrite

	if ctx.Err() != nil {
		send(nativeMessage{Type: "done", Status: "aborted"})
		return nil
	}
	p, err := startProcess(cmd)
	if err != nil {
		return errors.New("无法启动本机 Python 3：" + err.Error())
	}
	outWrite.Close()
	errWrite.Close()
	send(nativeMessage{Type: "started"})

	var streams sync.WaitGroup
	streams.Add(2)
	go func() {
		defer streams.Done()
		streamPython(stdout, "stdout", send)
	}()
	go func() {
		defer streams.Done()
		streamPython(stderr, "stderr", send)
	}()
	inputDone := make(chan struct{})
	go func() {
		defer close(inputDone)
		for {
			select {
			case line := <-lines:
				if _, err := io.WriteString(stdin, line+"\n"); err != nil {
					return
				}
			case <-p.done:
				return
			}
		}
	}()

	finished := nativeMessage{Type: "done", Status: "ok"}
	select {
	case <-ctx.Done():
		p.stop()
		finished.Status = "aborted"
	case <-p.done:
		if p.err != nil {
			finished.Status = "error"
			finished.Text = "Python 已退出（" + p.err.Error() + "）"
		}
	}
	<-p.done
	stdin.Close()
	<-inputDone
	// Bound draining even if a child leaves the process group with an inherited pipe.
	timer := time.AfterFunc(2*time.Second, func() {
		stdout.Close()
		stderr.Close()
	})
	streams.Wait()
	timer.Stop()
	send(finished)
	return nil
}

func streamPython(reader *os.File, stream string, send func(nativeMessage)) {
	const maxOutput = 1 << 20
	var buf [8192]byte
	pending, emitted := 0, 0
	for {
		n, err := reader.Read(buf[pending:])
		size := n + pending
		if emitted >= maxOutput {
			if err != nil {
				return
			}
			continue
		}
		cut := size
		if err == nil && cut > 0 {
			last := cut - 1
			for last >= 0 && cut-last < utf8.UTFMax && !utf8.RuneStart(buf[last]) {
				last--
			}
			if last >= 0 && !utf8.FullRune(buf[last:cut]) {
				cut = last
			}
		}
		if cut > 0 {
			send(nativeMessage{Type: stream, Text: string(buf[:cut])})
			emitted += cut
			if emitted >= maxOutput {
				send(nativeMessage{Type: stream, Text: "\n[输出已截断]\n"})
			}
		}
		if err != nil {
			return
		}
		pending = copy(buf[:], buf[cut:size])
	}
}
