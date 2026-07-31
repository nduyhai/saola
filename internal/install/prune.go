package install

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/saola-ai/saola/internal/manifest"
)

// typeDirNames lists every known artifact-type subdirectory, in a fixed
// order so Prune's results are deterministic.
var typeDirNames = []string{"skills", "policies", "rules"}

// Prune removes any locally-installed artifact directory (under baseDir's
// known type subdirectories) that isn't declared in m. It returns the names
// of every artifact removed. A missing type directory (nothing installed
// under it yet) is treated as zero removals, not an error.
func Prune(baseDir string, m *manifest.Manifest) ([]string, error) {
	if baseDir == "" {
		baseDir = defaultBaseDir
	}

	wanted := make(map[string]map[string]bool, len(typeDirNames))
	for _, a := range m.Artifacts {
		dir, ok := typeDirs[a.Type]
		if !ok {
			dir = a.Type + "s"
		}
		if wanted[dir] == nil {
			wanted[dir] = make(map[string]bool)
		}
		wanted[dir][a.Name] = true
	}

	var removed []string
	for _, dir := range typeDirNames {
		typeDirPath := filepath.Join(baseDir, dir)
		entries, err := os.ReadDir(typeDirPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return removed, fmt.Errorf("read %s: %w", typeDirPath, err)
		}

		for _, e := range entries {
			if !e.IsDir() || wanted[dir][e.Name()] {
				continue
			}
			target := filepath.Join(typeDirPath, e.Name())
			if err := os.RemoveAll(target); err != nil {
				return removed, fmt.Errorf("remove %s: %w", target, err)
			}
			removed = append(removed, e.Name())
		}
	}
	return removed, nil
}
