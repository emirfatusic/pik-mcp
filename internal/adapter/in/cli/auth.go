package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// Injectable terminal hooks so CLI auth tests do not require a real PTY.
var (
	authStdin   io.Reader = os.Stdin
	authStderr  io.Writer = os.Stderr
	isTermFn              = func() bool { return term.IsTerminal(os.Stdin.Fd()) }
	readPassFn            = func() ([]byte, error) { return term.ReadPassword(os.Stdin.Fd()) }
)

// LoginCmd authenticates interactively with OLX.ba and saves the bearer token
// to auth.json (0600). Passwords are never accepted as CLI flags.
type LoginCmd struct {
	HTTPFlags  `embed:""`
	Username   string `name:"username" short:"u" help:"OLX.ba username or email (prompted if omitted)."`
	DeviceName string `name:"device-name" default:"pik-mcp" help:"Device name recorded with OLX."`
	JSON       bool   `name:"json" help:"Emit JSON output."`
}

func (c *LoginCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAuthGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support authentication")
	}
	if !isTermFn() {
		return errors.New("olx login requires an interactive terminal (TTY); for non-interactive use, set OLX_TOKEN or OLX_USERNAME + OLX_PASSWORD")
	}

	username := strings.TrimSpace(c.Username)
	if username == "" {
		fmt.Fprint(authStderr, "OLX.ba username or email: ")
		reader := bufio.NewReader(authStdin)
		line, err := reader.ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return fmt.Errorf("reading username: %w", err)
		}
		username = strings.TrimSpace(line)
	}
	if username == "" {
		return errors.New("username is required")
	}

	fmt.Fprint(authStderr, "Password: ")
	passBytes, err := readPassFn()
	fmt.Fprintln(authStderr)
	if err != nil {
		return fmt.Errorf("reading password: %w", err)
	}
	password := string(passBytes)
	if password == "" {
		return errors.New("password is required")
	}

	status, err := ag.Login(ctx, username, password, c.DeviceName)
	if err != nil {
		return err
	}

	if c.JSON {
		return writeJSONLine(out, status)
	}
	if status.ActiveProfile != "" && status.ActiveProfile != "default" {
		fmt.Fprintf(out, "Logged in as %s (profile: %s)\n", status.Username, status.ActiveProfile)
	} else {
		fmt.Fprintf(out, "Logged in as %s\n", status.Username)
	}
	if status.ConfigPath != "" {
		fmt.Fprintf(out, "Token saved to %s (mode 0600)\n", status.ConfigPath)
	}
	return nil
}

// LogoutCmd removes saved credentials from auth.json and memory.
type LogoutCmd struct {
	JSON bool `name:"json" help:"Emit JSON output."`
}

func (c *LogoutCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	ag, ok := port.AsAuthGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support authentication")
	}
	var activeProfile string
	if st, err := ag.AuthStatus(ctx, false); err == nil {
		activeProfile = st.ActiveProfile
	}
	if err := ag.Logout(ctx); err != nil {
		return err
	}
	if c.JSON {
		payload := map[string]any{
			"logged_out": true,
			"note":       "Local token cleared. Revoke server-side sessions in OLX.ba account settings if needed.",
		}
		if activeProfile != "" {
			payload["profile"] = activeProfile
		}
		return writeJSONLine(out, payload)
	}
	if activeProfile != "" && activeProfile != "default" {
		fmt.Fprintf(out, "Logged out (profile %q cleared).\n", activeProfile)
	} else {
		fmt.Fprintln(out, "Logged out (local auth.json cleared).")
	}
	fmt.Fprintln(out, "Note: OLX server-side token revocation must be done in your OLX account settings.")
	return nil
}

// AuthCmd groups authentication inspection subcommands.
type AuthCmd struct {
	Status   AuthStatusCmd   `cmd:"" help:"Show active credential source and verify live against GET /me."`
	Profiles AuthProfilesCmd `cmd:"" aliases:"list" help:"List configured authentication profiles."`
}

// AuthProfilesCmd lists saved authentication profiles and highlights the active one.
type AuthProfilesCmd struct {
	JSON bool `name:"json" help:"Emit JSON output."`
}

func (c *AuthProfilesCmd) Run(_ context.Context, gateway port.OlxGateway, out io.Writer) error {
	pg, ok := port.AsProfileGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support listing profiles")
	}
	profiles, err := pg.ListProfiles()
	if err != nil {
		return err
	}
	if c.JSON {
		if profiles == nil {
			profiles = []domain.AuthProfileInfo{}
		}
		return writeJSONLine(out, map[string]any{
			"profiles": profiles,
		})
	}
	if len(profiles) == 0 {
		fmt.Fprintln(out, "No saved authentication profiles.")
		fmt.Fprintln(out, "Run `pik login` or `pik login --profile <name>` to sign in.")
		return nil
	}
	for _, p := range profiles {
		marker := " "
		if p.Active {
			marker = "*"
		}
		user := p.Username
		if user == "" {
			user = "(unknown)"
		}
		saved := ""
		if p.SavedAt != nil && !p.SavedAt.IsZero() {
			saved = "  saved=" + p.SavedAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(out, "%s %-16s @%-20s%s  %s\n", marker, p.Name, user, saved, p.ConfigPath)
	}
	return nil
}

// AuthStatusCmd prints the active credential source, config path, saved
// timestamp, and live verification against GET /me.
type AuthStatusCmd struct {
	HTTPFlags `embed:""`
	NoVerify  bool `name:"no-verify" help:"Inspect local credentials without calling GET /me."`
	JSON      bool `name:"json" help:"Emit JSON output."`
}

func (c *AuthStatusCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	port.Configure(gateway, c.HTTPFlags.options())
	ag, ok := port.AsAuthGateway(gateway)
	if !ok {
		return fmt.Errorf("gateway does not support authentication")
	}

	status, verifyErr := ag.AuthStatus(ctx, !c.NoVerify)
	if c.JSON {
		if err := writeJSONLine(out, status); err != nil {
			return err
		}
		return verifyErr
	}

	if status.Source == domain.AuthSourceNone {
		if status.ActiveProfile != "" {
			fmt.Fprintf(out, "Not logged in (profile: %s, source: none)\n", status.ActiveProfile)
		} else {
			fmt.Fprintln(out, "Not logged in (source: none)")
		}
		if status.ConfigPath != "" {
			fmt.Fprintf(out, "Config path: %s\n", status.ConfigPath)
		}
		fmt.Fprintln(out, "Run `pik login` or set OLX_TOKEN / OLX_USERNAME + OLX_PASSWORD.")
		return nil
	}

	stateLabel := "authenticated"
	if !status.Authenticated {
		stateLabel = "unverified / rejected"
	}
	fmt.Fprintf(out, "Status:      %s\n", stateLabel)
	if status.ActiveProfile != "" {
		fmt.Fprintf(out, "Profile:     %s\n", status.ActiveProfile)
	}
	fmt.Fprintf(out, "Source:      %s\n", status.Source)
	if status.Username != "" {
		fmt.Fprintf(out, "Username:    %s\n", status.Username)
	}
	if status.ConfigPath != "" {
		fmt.Fprintf(out, "Config path: %s\n", status.ConfigPath)
	}
	if status.SavedAt != nil {
		fmt.Fprintf(out, "Saved at:    %s\n", status.SavedAt.UTC().Format(time.RFC3339))
	}
	if status.Profile != nil {
		p := status.Profile
		if p.Type != "" {
			fmt.Fprintf(out, "Account:     %s (ID %d)\n", p.Type, p.ID)
		}
		if p.Email != "" {
			fmt.Fprintf(out, "Email:       %s\n", p.Email)
		}
		if p.Credit != nil {
			fmt.Fprintf(out, "OLX Credit:  %.2f KM\n", *p.Credit)
		}
		var flags []string
		if p.Verified != nil && *p.Verified {
			flags = append(flags, "verified")
		}
		if p.PhoneVerified != nil && *p.PhoneVerified {
			flags = append(flags, "phone")
		}
		if p.EmailVerified != nil && *p.EmailVerified {
			flags = append(flags, "email")
		}
		if len(flags) > 0 {
			fmt.Fprintf(out, "Verified:    %s\n", strings.Join(flags, ", "))
		}
	}
	if verifyErr != nil {
		return verifyErr
	}
	return nil
}

func writeJSONLine(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
