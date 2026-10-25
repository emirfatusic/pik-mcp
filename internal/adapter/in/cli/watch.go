package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/alecthomas/kong"

	"github.com/mustafaGlobal/pik-mcp/internal/core/domain"
	"github.com/mustafaGlobal/pik-mcp/internal/core/port"
)

// WatchCmd manages saved searches and emits new/price-changed/removed items.
type WatchCmd struct {
	Add  WatchAddCmd  `cmd:"" help:"Save a named search."`
	Run  WatchRunCmd  `cmd:"" help:"Run a saved search and emit changes since the last run."`
	List WatchListCmd `cmd:"" help:"List saved searches."`
	Rm   WatchRmCmd   `cmd:"" aliases:"remove" help:"Remove a saved search."`
}

type WatchAddCmd struct {
	OutputFlags `embed:""`
	Name        string `arg:"" help:"Watch name."`
	Search      string `name:"search" required:"" help:"Search flags, e.g. \"-c 18 --canton 3 --price-to 9780 --fuel benzin\"."`
	Force       bool   `name:"force" help:"Overwrite an existing watch."`
}

func (c *WatchAddCmd) Run(_ context.Context, _ port.OlxGateway, out io.Writer) error {
	if _, err := parseSearchFlags(c.Search); err != nil {
		return fmt.Errorf("invalid --search: %w", err)
	}
	file, err := loadWatches()
	if err != nil {
		return err
	}
	if _, exists := file.Watches[c.Name]; exists && !c.Force {
		return fmt.Errorf("watch %q already exists (use --force to replace it)", c.Name)
	}
	entry := &watchEntry{Name: c.Name, Search: c.Search, Listings: map[string]watchSnapshot{}}
	file.Watches[c.Name] = entry
	if err := saveWatches(file); err != nil {
		return err
	}
	if inferFormat(c.OutputFlags) != "txt" {
		t, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer t.close()
		if err := rejectTabular(t, "olx watch add"); err != nil {
			return err
		}
		return writeJSONDoc(t.w, watchInfo(entry), t.format == "json")
	}
	fmt.Fprintf(out, "saved watch %s\n", c.Name)
	return nil
}

func watchInfo(e *watchEntry) map[string]any {
	return map[string]any{
		"schema_version": domain.SchemaVersion,
		"name":           e.Name,
		"search":         e.Search,
		"last_run":       e.LastRun,
		"listings":       len(e.Listings),
	}
}

type WatchRunCmd struct {
	OutputFlags `embed:""`
	HTTPFlags   `embed:""`
	Name        string `arg:"" help:"Watch name."`
	Notify      bool   `name:"notify" help:"Print one plain line per event (suitable for cron/shell hooks)."`
}

type watchEvent struct {
	SchemaVersion int     `json:"schema_version"`
	Type          string  `json:"type"` // new, price_changed, removed
	Name          string  `json:"watch"`
	ID            int     `json:"id"`
	Title         string  `json:"title,omitempty"`
	URL           string  `json:"url,omitempty"`
	Price         float64 `json:"price,omitempty"`
	OldPrice      float64 `json:"old_price,omitempty"`
	Available     bool    `json:"available"`
	At            string  `json:"at"`
}

func (c *WatchRunCmd) Run(ctx context.Context, gateway port.OlxGateway, out io.Writer) error {
	file, err := loadWatches()
	if err != nil {
		return err
	}
	entry, ok := file.Watches[c.Name]
	if !ok {
		return fmt.Errorf("watch %q not found (see 'olx watch list')", c.Name)
	}

	cmd, err := parseSearchFlags(entry.Search)
	if err != nil {
		return fmt.Errorf("watch %q has invalid search: %w", c.Name, err)
	}
	// Watch runs always fetch all pages and produce a JSON document in memory.
	cmd.OutputFlags = OutputFlags{JSON: true}
	cmd.HTTPFlags = c.HTTPFlags
	cmd.All = true
	cmd.Dedupe = true
	cmd.ShowDuplicates = false

	var buf bytes.Buffer
	if err := cmd.Run(ctx, gateway, &buf); err != nil {
		return err
	}
	var doc domain.SearchDocument
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil {
		return fmt.Errorf("watch %q: decoding search output: %w", c.Name, err)
	}

	current := map[string]watchSnapshot{}
	for _, item := range doc.Items {
		current[fmt.Sprint(item.ID)] = watchSnapshot{
			ID: item.ID, Title: item.Title, Price: item.Price.Amount,
			URL: item.URL, Available: item.Available,
		}
	}

	now := time.Now().UTC().Format(time.RFC3339)
	var events []watchEvent
	for key, snap := range current {
		prev, seen := entry.Listings[key]
		switch {
		case !seen:
			events = append(events, watchEvent{SchemaVersion: domain.SchemaVersion, Type: "new", Name: c.Name,
				ID: snap.ID, Title: snap.Title, URL: snap.URL, Price: snap.Price, Available: snap.Available, At: now})
		case prev.Price != snap.Price:
			events = append(events, watchEvent{SchemaVersion: domain.SchemaVersion, Type: "price_changed", Name: c.Name,
				ID: snap.ID, Title: snap.Title, URL: snap.URL, Price: snap.Price, OldPrice: prev.Price, Available: snap.Available, At: now})
		}
	}
	for key, prev := range entry.Listings {
		if _, still := current[key]; still {
			continue
		}
		events = append(events, watchEvent{SchemaVersion: domain.SchemaVersion, Type: "removed", Name: c.Name,
			ID: prev.ID, Title: prev.Title, URL: prev.URL, Price: prev.Price, Available: prev.Available, At: now})
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].Type != events[j].Type {
			return events[i].Type < events[j].Type
		}
		return events[i].ID < events[j].ID
	})

	entry.Listings = current
	entry.LastRun = now
	if err := saveWatches(file); err != nil {
		return err
	}

	if c.JSON || c.JSONL || c.Format == "json" || c.Format == "jsonl" || c.Out != "" {
		target, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer target.close()
		if err := rejectTabular(target, "olx watch run"); err != nil {
			return err
		}
		if len(events) == 0 {
			if target.format == "jsonl" {
				return nil
			}
			return writeJSONDoc(target.w, map[string]any{"schema_version": domain.SchemaVersion, "watch": c.Name, "events": []watchEvent{}}, true)
		}
		switch target.format {
		case "jsonl":
			for _, e := range events {
				if err := writeJSONDoc(target.w, e, false); err != nil {
					return err
				}
			}
		default:
			return writeJSONDoc(target.w, map[string]any{"schema_version": domain.SchemaVersion, "watch": c.Name, "events": events}, true)
		}
		return nil
	}

	for _, e := range events {
		if c.Notify {
			fmt.Fprintln(out, notifyLine(e))
			continue
		}
		switch e.Type {
		case "new":
			fmt.Fprintf(out, "NEW       %d  %s  %s\n", e.ID, domain.FormatMoney(e.Price, domain.CurrencyKM), e.Title)
		case "price_changed":
			fmt.Fprintf(out, "PRICE     %d  %s → %s  %s\n", e.ID,
				domain.FormatMoney(e.OldPrice, domain.CurrencyKM), domain.FormatMoney(e.Price, domain.CurrencyKM), e.Title)
		case "removed":
			fmt.Fprintf(out, "REMOVED   %d  %s\n", e.ID, e.Title)
		}
	}
	if len(events) == 0 {
		fmt.Fprintf(out, "%s: no changes\n", c.Name)
	}
	return nil
}

func notifyLine(e watchEvent) string {
	switch e.Type {
	case "new":
		return fmt.Sprintf("NEW %d %.0f %s", e.ID, e.Price, e.URL)
	case "price_changed":
		return fmt.Sprintf("PRICE %d %.0f %.0f %s", e.ID, e.OldPrice, e.Price, e.URL)
	default:
		return fmt.Sprintf("REMOVED %d %s", e.ID, e.URL)
	}
}

type WatchListCmd struct {
	OutputFlags `embed:""`
}

func (c *WatchListCmd) Run(_ context.Context, _ port.OlxGateway, out io.Writer) error {
	file, err := loadWatches()
	if err != nil {
		return err
	}
	t, err := openOutput(c.OutputFlags, out)
	if err != nil {
		return err
	}
	defer t.close()
	if err := rejectTabular(t, "olx watch list"); err != nil {
		return err
	}
	names := make([]string, 0, len(file.Watches))
	for name := range file.Watches {
		names = append(names, name)
	}
	sort.Strings(names)
	if len(t.fields) == 0 && !t.human {
		list := make([]map[string]any, 0, len(names))
		for _, name := range names {
			list = append(list, watchInfo(file.Watches[name]))
		}
		if t.format == "jsonl" {
			return writeJSONLines(t.w, list)
		}
		return writeJSONDoc(t.w, map[string]any{"schema_version": domain.SchemaVersion, "watches": list}, true)
	}
	for _, name := range names {
		e := file.Watches[name]
		fmt.Fprintf(t.w, "%-24s %d listings  last run %s\n    %s\n", e.Name, len(e.Listings), orNever(e.LastRun), e.Search)
	}
	return nil
}

type WatchRmCmd struct {
	OutputFlags `embed:""`
	Name        string `arg:"" help:"Watch name."`
}

func (c *WatchRmCmd) Run(_ context.Context, _ port.OlxGateway, out io.Writer) error {
	file, err := loadWatches()
	if err != nil {
		return err
	}
	if _, ok := file.Watches[c.Name]; !ok {
		return fmt.Errorf("watch %q not found", c.Name)
	}
	delete(file.Watches, c.Name)
	if err := saveWatches(file); err != nil {
		return err
	}
	if inferFormat(c.OutputFlags) != "txt" {
		t, err := openOutput(c.OutputFlags, out)
		if err != nil {
			return err
		}
		defer t.close()
		if err := rejectTabular(t, "olx watch rm"); err != nil {
			return err
		}
		return writeJSONDoc(t.w, map[string]any{
			"schema_version": domain.SchemaVersion,
			"removed":        c.Name,
		}, t.format == "json")
	}
	fmt.Fprintf(out, "removed watch %s\n", c.Name)
	return nil
}

type watchFile struct {
	Watches map[string]*watchEntry `json:"watches"`
}

type watchEntry struct {
	Name     string                   `json:"name"`
	Search   string                   `json:"search"`
	LastRun  string                   `json:"last_run,omitempty"`
	Listings map[string]watchSnapshot `json:"listings"`
}

type watchSnapshot struct {
	ID        int     `json:"id"`
	Title     string  `json:"title"`
	Price     float64 `json:"price"`
	URL       string  `json:"url"`
	Available bool    `json:"available"`
}

func watchPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("watch config dir: %w", err)
	}
	return filepath.Join(base, "olx-ba", "watches.json"), nil
}

func loadWatches() (*watchFile, error) {
	path, err := watchPath()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &watchFile{Watches: map[string]*watchEntry{}}, nil
		}
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var f watchFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	if f.Watches == nil {
		f.Watches = map[string]*watchEntry{}
	}
	for _, e := range f.Watches {
		if e.Listings == nil {
			e.Listings = map[string]watchSnapshot{}
		}
	}
	return &f, nil
}

func saveWatches(f *watchFile) error {
	path, err := watchPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("creating config dir: %w", err)
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".watches-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(raw); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	return nil
}

func parseSearchFlags(s string) (*SearchCmd, error) {
	args, err := splitArgs(s)
	if err != nil {
		return nil, err
	}
	var cmd SearchCmd
	parser, err := kong.New(&cmd, kong.Name("olx search"))
	if err != nil {
		return nil, err
	}
	if _, err := parser.Parse(args); err != nil {
		return nil, err
	}
	return &cmd, nil
}

// splitArgs is a small shell-like splitter that honours single/double quotes.
func splitArgs(s string) ([]string, error) {
	var (
		out   []string
		cur   strings.Builder
		quote rune
		esc   bool
	)
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range s {
		switch {
		case esc:
			cur.WriteRune(r)
			esc = false
		case r == '\\' && quote != '\'':
			esc = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t' || r == '\n':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	flush()
	return out, nil
}

func orNever(s string) string {
	if s == "" {
		return "never"
	}
	return s
}
