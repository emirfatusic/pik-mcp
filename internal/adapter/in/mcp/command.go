package mcp

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// McpCmd serves the MCP protocol. Default transport is stdio (takes over
// stdin/stdout — nothing else may write to stdout while it runs). With
// --http it serves streamable HTTP, e.g. behind a tunnel for web clients.
type McpCmd struct {
	HTTP   string `name:"http" help:"Serve streamable HTTP on this address (e.g. :8080) instead of stdio."`
	Tunnel bool   `name:"tunnel" help:"Expose --http via a cloudflared quick tunnel (requires cloudflared in PATH)."`
	Token  string `name:"token" help:"Require this token on HTTP requests via Authorization: Bearer <token> or X-MCP-Token."`
}

func (c *McpCmd) Run(ctx context.Context, gateway port.OlxGateway) error {
	server := NewServer(gateway)

	if c.HTTP == "" {
		if c.Tunnel {
			return errors.New("--tunnel requires --http")
		}
		if c.Token != "" {
			return errors.New("--token requires --http")
		}
		return server.Run(ctx, &mcpsdk.StdioTransport{})
	}

	// A public tunnel without a token lets anyone with the URL invoke the
	// tools. Auto-generate one when the user asked for a tunnel but did not
	// set --token.
	token := c.Token
	if c.Tunnel && token == "" {
		var err error
		token, err = randomToken()
		if err != nil {
			return fmt.Errorf("generating auth token: %w", err)
		}
		fmt.Fprintf(os.Stderr, "mcp: generated auth token: %s\n", token)
	}

	// Stateless: no Mcp-Session-Id bookkeeping; the gateway holds no
	// per-session state anyway.
	var handler http.Handler = mcpsdk.NewStreamableHTTPHandler(
		func(*http.Request) *mcpsdk.Server { return server },
		&mcpsdk.StreamableHTTPOptions{
			Stateless: true,
			// Tunneled requests arrive via loopback with the tunnel's public
			// Host header, which the SDK's DNS rebinding protection would 403.
			// The token check is the access control instead.
			DisableLocalhostProtection: c.Tunnel,
		},
	)
	if token != "" {
		handler = requireToken(handler, token)
	}

	srv := &http.Server{
		Addr:              c.HTTP,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	if c.Tunnel {
		target, err := localTarget(c.HTTP)
		if err != nil {
			return fmt.Errorf("--http %q is not a listen address: %w", c.HTTP, err)
		}
		url, err := startQuickTunnel(ctx, target)
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "mcp: tunnel URL: %s\n", url)
		fmt.Fprintln(os.Stderr, "mcp: authorize with header: Authorization: Bearer <token>")
	}

	go func() {
		<-ctx.Done()
		srv.Shutdown(context.Background()) //nolint:errcheck // shutdown on cancellation
	}()

	fmt.Fprintf(os.Stderr, "mcp: listening on %s\n", c.HTTP)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// requireToken wraps h and rejects requests that do not carry the token via
// Authorization: Bearer <token> or the X-MCP-Token header.
func requireToken(h http.Handler, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !tokenOK(r, token) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="pik-mcp"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func tokenOK(r *http.Request, want string) bool {
	var got string
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		got = strings.TrimSpace(auth[len("Bearer "):])
	} else {
		got = r.Header.Get("X-MCP-Token")
	}
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

func randomToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// localTarget turns a listen address like ":8080" into the loopback URL a
// tunnel should forward to.
func localTarget(addr string) (string, error) {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	return "http://127.0.0.1:" + port, nil
}

var quickTunnelURL = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

// startQuickTunnel launches `cloudflared tunnel --url <target>` and waits for
// the ephemeral trycloudflare.com URL. The process is killed when ctx is
// cancelled. cloudflared's output is only surfaced on failure.
func startQuickTunnel(ctx context.Context, target string) (string, error) {
	path, err := exec.LookPath("cloudflared")
	if err != nil {
		return "", errors.New("cloudflared not found in PATH; install it from https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/")
	}

	var out syncBuffer
	cmd := exec.CommandContext(ctx, path, "tunnel", "--url", target, "--no-autoupdate")
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("starting cloudflared: %w", err)
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait() //nolint:errcheck // exit reason is not needed here
		close(exited)
	}()

	deadline := time.Now().Add(30 * time.Second)
	for {
		if m := quickTunnelURL.FindString(out.String()); m != "" {
			return m, nil
		}
		select {
		case <-exited:
			return "", fmt.Errorf("cloudflared exited before reporting a tunnel URL; output:\n%s", out.String())
		case <-time.After(200 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			return "", fmt.Errorf("cloudflared did not report a tunnel URL within 30s; output:\n%s", out.String())
		}
	}
}

// syncBuffer is a concurrency-safe buffer: exec writes a command's stdout and
// stderr from separate goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
