package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"runtime"

	"github.com/mustafaGlobal/pik-mcp/internal/version"
)

// VersionCmd prints the embedded build version, commit, and build date.
type VersionCmd struct {
	JSON bool `name:"json" help:"Output version metadata as JSON."`
}

type versionDocument struct {
	SchemaVersion int    `json:"schema_version"`
	Version       string `json:"version"`
	Commit        string `json:"commit"`
	Date          string `json:"date"`
	GoVersion     string `json:"go_version"`
	OS            string `json:"os"`
	Arch          string `json:"arch"`
}

func (c *VersionCmd) Run(out io.Writer) error {
	ver, commit, date := version.Info()
	if c.JSON {
		doc := versionDocument{
			SchemaVersion: 1,
			Version:       ver,
			Commit:        commit,
			Date:          date,
			GoVersion:     runtime.Version(),
			OS:            runtime.GOOS,
			Arch:          runtime.GOARCH,
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(doc)
	}
	_, err := fmt.Fprintln(out, version.String())
	return err
}
