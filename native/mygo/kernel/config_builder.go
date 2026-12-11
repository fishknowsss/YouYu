package kernel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
)

// Existing Windows config generation remains the behavioral source of truth.
// Its stdin/stdout transport stays on the Go side and contains no browser API.
func TypeScriptConfigBuilder(experimentDir string) func(context.Context, Settings, Ports, string) ([]byte, error) {
	return func(ctx context.Context, s Settings, p Ports, secret string) ([]byte, error) {
		input, err := json.Marshal(struct {
			Settings
			Ports
			Secret string `json:"secret"`
		}{s, p, secret})
		if err != nil {
			return nil, err
		}
		cmd := exec.CommandContext(ctx, "node", "--import", "tsx", filepath.Join(experimentDir, "core-config.ts"))
		cmd.Dir = experimentDir
		cmd.Stdin = bytes.NewReader(input)
		config, err := cmd.Output()
		if err != nil {
			return nil, errors.New("canonical config builder rejected local input")
		}
		if len(config) > 8*1024*1024 {
			return nil, errors.New("generated config exceeds 8 MiB")
		}
		return config, nil
	}
}
