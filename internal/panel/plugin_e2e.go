//go:build e2e

package panel

import (
	"context"
	"os"
	"path/filepath"
)

// Substitute only the native picker. Use the same parent-side import,
// confirmation, storage and subprocess execution as a normal installation.
func init() {
	choosePlugin = func(_ context.Context, folder bool) (string, error) {
		exe, err := os.Executable()
		if err != nil {
			return "", err
		}
		path := filepath.Join(filepath.Dir(exe), "weekday")
		if !folder {
			path += ".dhplugin"
		}
		return path, nil
	}
}
