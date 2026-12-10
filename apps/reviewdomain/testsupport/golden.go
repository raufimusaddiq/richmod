package testsupport

import (
	"fmt"
	"os"
	"path/filepath"
)

func RepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.work not found above working directory")
		}
		dir = parent
	}
}

func GoldenPath(model, file string) (string, error) {
	root, err := RepoRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "verify", "tear", "golden", model, file), nil
}

func ReadGolden(model, file string) ([]byte, error) {
	path, err := GoldenPath(model, file)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
