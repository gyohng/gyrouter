package admin

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"net/http"

	"github.com/coder/websocket"
	"github.com/creack/pty"
)

// terminal is a shell in a credential's home on a WebSocket, for signing its CLI in.
// Binary messages are what is typed and what is shown. A text message is the size of the
// window, and the first one back tells whether the CLI is installed.
func (s *Server) terminal(w http.ResponseWriter, r *http.Request) {
	cr := s.Config.Snapshot().Credential(r.PathValue("id"))
	if cr == nil || cr.Method == "http" {
		refuse(w, http.StatusNotFound, errMissing)
		return
	}

	shell, err := s.Proxy.Local.Shell(cr)
	if err != nil {
		refuse(w, http.StatusInternalServerError, err)
		return
	}

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	defer conn.CloseNow()

	said := fmt.Appendf(nil, `{"isInstalled":%t}`, s.Proxy.Local.IsInstalled(cr))
	if conn.Write(r.Context(), websocket.MessageText, said) != nil {
		return
	}

	tty, err := pty.Start(shell)
	if err != nil {
		conn.Close(websocket.StatusInternalError, err.Error())
		return
	}

	ended := make(chan struct{})

	go func() {
		shell.Wait()
		s.Proxy.Local.LetGo(cr.ID) // it may have signed in
		close(ended)
	}()

	// Closing the terminal hangs up on whatever still runs in it.
	defer func() {
		tty.Close()
		shell.Process.Kill()
		<-ended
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
