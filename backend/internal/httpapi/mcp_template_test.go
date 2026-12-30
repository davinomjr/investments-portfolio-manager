package httpapi

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"investments-portfolio-manager/backend/internal/cashflowfake"
)

// mcpFakes holds one build per day: the rows depend on the date, and a run can cross midnight.
var mcpFakes sync.Map

type mcpFake struct {
	env  []cashflowfake.EnvVar
	data []byte
}

func mcpNewFake(today time.Time) (mcpFake, error) {
	dir, err := os.MkdirTemp("", "mcpfake")
	if err != nil {
		return mcpFake{}, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "fake.db")
	built, err := cashflowfake.Build(context.Background(), cashflowfake.Options{DBPath: path, Today: today})
	if err != nil {
		return mcpFake{}, err
	}
	// Only the main file is copied, so rows left in a write-ahead log would be lost.
	if _, err := os.Stat(path + "-wal"); !errors.Is(err, fs.ErrNotExist) {
		return mcpFake{}, errors.New("fake database closed with a write-ahead log left")
	}
	data, err := os.ReadFile(path)
	return mcpFake{built.Env, data}, err
}

// mcpBuildFake puts a private copy of that day's fake database at path.
func mcpBuildFake(t *testing.T, path string, today time.Time) cashflowfake.Result {
	t.Helper()
	once, _ := mcpFakes.LoadOrStore(today.Format(time.DateOnly), sync.OnceValues(func() (mcpFake, error) {
		return mcpNewFake(today)
	}))
	fake, err := once.(func() (mcpFake, error))()
	if err != nil {
		t.Fatalf("build fake database: %v", err)
	}
	if err := os.WriteFile(path, fake.data, 0o600); err != nil {
		t.Fatalf("copy fake database: %v", err)
	}
	res := cashflowfake.Result{DBPath: path, Env: slices.Clone(fake.env)}
	for i := range res.Env {
		if res.Env[i].Name == "DATABASE_URL" {
			res.Env[i].Value = path
		}
	}
	return res
}
