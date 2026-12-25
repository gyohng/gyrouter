package admin

import (
	"context"
	"encoding/json/v2"
	"net/http"
	"os"
	"time"

	"github.com/coder/websocket"
	"github.com/creack/pty"

	"github.com/gyohng/gyrouter/internal/upstream"
)

// terminal is a shell in a credential's sandbox on a WebSocket, for signing its CLI in.
// Binary messages are what is typed and what is shown. A text message is the size of the
// window, and the first one back tells whether the CLI is installed, and how to install it.
func (s *Server) terminal(w http.ResponseWriter, r *http.Request) {
	cr := s.Config.Snapshot().Credential(r.PathValue("id"))
	if cr == nil || cr.Method == "http" {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	install := upstream.Installer(cr)
	if cr.Sandbox == "docker" && install != "" { // its image may have it
		install = "command -v " + upstream.Program(cr) + " || " + install
	}

	said, _ := json.Marshal(map[string]any{
		"isInstalled": s.Proxy.Local.IsInstalled(cr), "install": install,
	})
	if conn.Write(r.Context(), websocket.MessageText, said) != nil {
		return
	}

	var tty *os.File

	shell, tidy, err := s.Proxy.Local.Shell(cr)
	if err == nil {
		defer tidy()
		tty, err = pty.Start(shell)
	}
	if err != nil {
		conn.Write(r.Context(), websocket.MessageBinary, []byte(err.Error()))
		conn.Close(websocket.StatusInternalError, "")

		return
	}

	ended := make(chan struct{})

	go func() {
		shell.Wait()
		s.Proxy.Local.LetGo(cr.ID) // it may have signed in
		close(ended)
	}()

	// Closing the terminal hangs up on whatever still runs in it, which docker has to pass on.
	defer func() {
		tty.Close()

		select {
		case <-ended:
		case <-time.After(2 * time.Second):
			shell.Process.Kill()
			<-ended
		}
	}()

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	go func() {
		defer cancel()

		shown := make([]byte, 32<<10)

		for {
			n, err := tty.Read(shown)
			if err != nil {
				// Only a shell whose last command went well closes the socket as it should be.
				if <-ended; shell.ProcessState.Success() {
					conn.Close(websocket.StatusNormalClosure, "")
				}

				return
			}

			if !s.signedIn(r) || conn.Write(ctx, websocket.MessageBinary, shown[:n]) != nil {
				return
			}
		}
	}()

	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			conn.Close(websocket.StatusNormalClosure, "")
			return
		}

		if !s.signedIn(r) {
			return
		}

		if kind == websocket.MessageBinary {
			tty.Write(data)
			continue
		}

		var size struct {
			Cols uint16 `json:"cols"`
			Rows uint16 `json:"rows"`
		}

		if json.Unmarshal(data, &size) == nil && size.Cols > 0 && size.Rows > 0 {
			pty.Setsize(tty, &pty.Winsize{Cols: size.Cols, Rows: size.Rows})
		}
	}
}

// version answers with which version of its CLI a credential runs; POST installs the latest first.
func (s *Server) version(w http.ResponseWriter, r *http.Request) {
	cr := s.Config.Snapshot().Credential(r.PathValue("id"))
	if cr == nil || upstream.Installer(cr) == "" {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	// Half an installation is worse than none, so it goes on when the page is left.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 10*time.Minute)
	defer cancel()

	if r.Method == http.MethodPost {
		if err := s.Proxy.Local.Update(ctx, cr); err != nil {
			refuse(w, http.StatusBadGateway, err)
			return
		}

		s.Router.Reset(cr.ID) // it may have failed for want of it
	}

	reply(w, http.StatusOK, s.Proxy.Local.Version(ctx, cr))
}
