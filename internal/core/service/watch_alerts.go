package service

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
)

const (
	WebhookFormatAuto     = "auto"
	WebhookFormatJSON     = "json"
	WebhookFormatNtfy     = "ntfy"
	WebhookFormatDiscord  = "discord"
	WebhookFormatTelegram = "telegram"
)

// AlertSinkConfig configures buyer alert delivery for new and price_drop watch events.
type AlertSinkConfig struct {
	Webhooks        []string
	WebhookFormat   string
	ExecCmd         string
	Desktop         bool
	HTTPClient      *http.Client
	ExecRunner      func(ctx context.Context, cmd string, env []string, stdin []byte) error
	DesktopNotifier func(ctx context.Context, title, body string) error
}

// HasSinks reports whether at least one alert sink is enabled.
func (c AlertSinkConfig) HasSinks() bool {
	return len(c.Webhooks) > 0 || strings.TrimSpace(c.ExecCmd) != "" || c.Desktop
}

// FilterAlertEvents keeps only events that should trigger buyer alerts:
// new listings and strict price drops.
func FilterAlertEvents(events []domain.WatchEvent) []domain.WatchEvent {
	var out []domain.WatchEvent
	for _, ev := range events {
		if ev.IsAlertable() {
			out = append(out, ev)
		}
	}
	return out
}

// DispatchWatchAlerts delivers alertable events (new and price_drop) to all
// configured sinks (webhooks, exec hook, desktop notify-send). Sink failures are
// collected and returned without aborting remaining sinks.
func DispatchWatchAlerts(ctx context.Context, watchName string, events []domain.WatchEvent, cfg AlertSinkConfig) []error {
	if !cfg.HasSinks() {
		return nil
	}
	alertable := FilterAlertEvents(events)
	if len(alertable) == 0 {
		return nil
	}

	var errs []error
	for _, rawURL := range cfg.Webhooks {
		rawURL = strings.TrimSpace(rawURL)
		if rawURL == "" {
			continue
		}
		if err := sendWebhookAlert(ctx, rawURL, cfg.WebhookFormat, watchName, alertable, cfg.HTTPClient); err != nil {
			errs = append(errs, fmt.Errorf("webhook %s: %w", rawURL, err))
		}
	}

	if cmd := strings.TrimSpace(cfg.ExecCmd); cmd != "" {
		runner := cfg.ExecRunner
		if runner == nil {
			runner = defaultExecRunner
		}
		for _, ev := range alertable {
			payload, _ := json.Marshal(ev)
			env := eventEnvVars(ev)
			if err := runner(ctx, cmd, env, payload); err != nil {
				errs = append(errs, fmt.Errorf("exec %q for #%d: %w", cmd, ev.ID, err))
			}
		}
	}

	if cfg.Desktop {
		notifier := cfg.DesktopNotifier
		if notifier == nil {
			notifier = defaultDesktopNotifier
		}
		title := fmt.Sprintf("OLX Watch: %s (%d)", watchName, len(alertable))
		if watchName == "" {
			title = fmt.Sprintf("OLX Watch (%d alerts)", len(alertable))
		}
		body := FormatWatchAlertText(watchName, alertable)
		if err := notifier(ctx, title, body); err != nil {
			errs = append(errs, fmt.Errorf("desktop notification: %w", err))
		}
	}

	return errs
}

// FormatWatchAlertText formats alertable watch events into concise human-readable lines.
func FormatWatchAlertText(watchName string, events []domain.WatchEvent) string {
	var lines []string
	for _, ev := range events {
		prefix := "NEW"
		pricePart := domain.FormatMoney(ev.Price, domain.CurrencyKM)
		if ev.IsPriceDrop() {
			prefix = "DROP"
			pricePart = fmt.Sprintf("%s -> %s",
				domain.FormatMoney(ev.OldPrice, domain.CurrencyKM),
				domain.FormatMoney(ev.Price, domain.CurrencyKM))
		}
		dealTag := ""
		if ev.IsDeal && ev.Deal != nil {
			dealTag = fmt.Sprintf(" [DEAL -%.0f%%]", ev.Deal.DiscountPct)
		}
		watchPrefix := ""
		if ev.Name != "" && (watchName == "" || ev.Name != watchName) {
			watchPrefix = "[" + ev.Name + "] "
		}
		line := fmt.Sprintf("%s%s: %s (%s)%s %s", watchPrefix, prefix, ev.Title, pricePart, dealTag, ev.URL)
		lines = append(lines, strings.TrimSpace(line))
	}
	return strings.Join(lines, "\n")
}

// DetectWebhookFormat determines the webhook payload format from explicit override or URL.
func DetectWebhookFormat(rawURL, format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case WebhookFormatJSON, WebhookFormatNtfy, WebhookFormatDiscord, WebhookFormatTelegram:
		return strings.ToLower(strings.TrimSpace(format))
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return WebhookFormatJSON
	}
	host := strings.ToLower(u.Host)
	path := strings.ToLower(u.Path)
	switch {
	case strings.Contains(host, "discord.com") || strings.Contains(host, "discordapp.com"):
		return WebhookFormatDiscord
	case strings.Contains(host, "api.telegram.org"):
		return WebhookFormatTelegram
	case strings.Contains(host, "ntfy.sh") || strings.HasPrefix(host, "ntfy.") || strings.Contains(path, "/ntfy/"):
		return WebhookFormatNtfy
	default:
		return WebhookFormatJSON
	}
}

func sendWebhookAlert(ctx context.Context, rawURL, format, watchName string, events []domain.WatchEvent, client *http.Client) error {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resolvedFormat := DetectWebhookFormat(rawURL, format)
	summary := FormatWatchAlertText(watchName, events)
	if watchName != "" && resolvedFormat != WebhookFormatNtfy {
		summary = fmt.Sprintf("OLX Watch [%s]: %d update(s)\n%s", watchName, len(events), summary)
	}

	var (
		body        []byte
		contentType = "application/json"
		headers     = map[string]string{}
		targetURL   = rawURL
	)

	switch resolvedFormat {
	case WebhookFormatDiscord:
		// Discord rejects content > 2000 chars.
		content := summary
		if len(content) > 1950 {
			content = content[:1947] + "..."
		}
		var err error
		body, err = json.Marshal(map[string]any{"content": content})
		if err != nil {
			return err
		}

	case WebhookFormatTelegram:
		u, err := url.Parse(rawURL)
		if err != nil {
			return err
		}
		q := u.Query()
		chatID := q.Get("chat_id")
		payload := map[string]any{
			"text":                     summary,
			"disable_web_page_preview": false,
		}
		if chatID != "" {
			payload["chat_id"] = chatID
			q.Del("chat_id")
			u.RawQuery = q.Encode()
			targetURL = u.String()
		}
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}

	case WebhookFormatNtfy:
		contentType = "text/plain; charset=utf-8"
		body = []byte(summary)
		title := fmt.Sprintf("OLX Watch: %s (%d)", watchName, len(events))
		if watchName == "" {
			title = fmt.Sprintf("OLX Watch (%d alerts)", len(events))
		}
		headers["Title"] = title
		if events[0].URL != "" {
			headers["Click"] = events[0].URL
		}

	default: // json
		var err error
		body, err = json.Marshal(map[string]any{
			"schema_version": domain.SchemaVersion,
			"watch":          watchName,
			"event_count":    len(events),
			"events":         events,
			"text":           summary,
		})
		if err != nil {
			return err
		}
	}

	return postWebhookPayload(ctx, client, targetURL, contentType, headers, body)
}

func postWebhookPayload(ctx context.Context, client *http.Client, targetURL, contentType string, headers map[string]string, body []byte) error {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	return nil
}

func eventEnvVars(ev domain.WatchEvent) []string {
	kind := ev.Type
	if ev.IsPriceDrop() {
		kind = "price_drop"
	}
	isDeal := "0"
	discountPct := ""
	if ev.IsDeal && ev.Deal != nil {
		isDeal = "1"
		discountPct = fmt.Sprintf("%.2f", ev.Deal.DiscountPct)
	}
	return append(os.Environ(),
		"OLX_WATCH_NAME="+ev.Name,
		"OLX_EVENT_TYPE="+ev.Type,
		"OLX_EVENT_KIND="+kind,
		fmt.Sprintf("OLX_LISTING_ID=%d", ev.ID),
		"OLX_LISTING_TITLE="+ev.Title,
		"OLX_LISTING_URL="+ev.URL,
		fmt.Sprintf("OLX_LISTING_PRICE=%.2f", ev.Price),
		fmt.Sprintf("OLX_OLD_PRICE=%.2f", ev.OldPrice),
		"OLX_IS_DEAL="+isDeal,
		"OLX_DISCOUNT_PCT="+discountPct,
	)
}

func defaultExecRunner(ctx context.Context, cmdStr string, env []string, stdin []byte) error {
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "sh", "-c", cmdStr)
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return fmt.Errorf("%w (%s)", err, msg)
		}
		return err
	}
	return nil
}

func defaultDesktopNotifier(ctx context.Context, title, body string) error {
	bin, err := exec.LookPath("notify-send")
	if err != nil {
		return fmt.Errorf("notify-send not found in PATH: %w", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, bin, title, body)
	return cmd.Run()
}
