package store

import (
	"errors"
	"path/filepath"
	"runtime"
)

// DataDirEnv overrides the data directory.
const DataDirEnv = "HRTH_DATA_DIR"

// DataDir returns the directory that holds the database. Every process that
// takes part in a conversation must resolve the same directory.
func DataDir(getenv func(string) string) (string, error) {
	return dataDir(runtime.GOOS, getenv)
}

func dataDir(goos string, getenv func(string) string) (string, error) {
	if d := getenv(DataDirEnv); d != "" {
		return filepath.Abs(d)
	}
	switch goos {
	case "windows":
		if d := getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "hrth"), nil
		}
		return "", errors.New("cannot find a data directory: LOCALAPPDATA is not set (set " + DataDirEnv + ")")
	case "darwin":
		if h := getenv("HOME"); h != "" {
			return filepath.Join(h, "Library", "Application Support", "hrth"), nil
		}
	default:
		// XDG requires an absolute path; relative values are ignored.
		if d := getenv("XDG_DATA_HOME"); d != "" && filepath.IsAbs(d) {
			return filepath.Join(d, "hrth"), nil
		}
		if h := getenv("HOME"); h != "" {
			return filepath.Join(h, ".local", "share", "hrth"), nil
		}
	}
	return "", errors.New("cannot find a data directory: HOME is not set (set " + DataDirEnv + ")")
}
