package store

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestDataDir(t *testing.T) {
	override, _ := filepath.Abs("custom")
	absOverride, _ := filepath.Abs("/srv/hrth")
	tests := []struct {
		name string
		goos string
		env  map[string]string
		want string // empty means an error is expected
	}{
		{"override wins", "linux", map[string]string{"HRTH_DATA_DIR": "/srv/hrth", "XDG_DATA_HOME": "/x", "HOME": "/home/u"}, absOverride},
		{"relative override made absolute", "linux", map[string]string{"HRTH_DATA_DIR": "custom"}, override},
		{"linux xdg", "linux", map[string]string{"XDG_DATA_HOME": "/x/data", "HOME": "/home/u"}, filepath.Join("/x/data", "hrth")},
		{"linux relative xdg ignored", "linux", map[string]string{"XDG_DATA_HOME": "rel", "HOME": "/home/u"}, filepath.Join("/home/u", ".local", "share", "hrth")},
		{"linux home fallback", "linux", map[string]string{"HOME": "/home/u"}, filepath.Join("/home/u", ".local", "share", "hrth")},
		{"freebsd like linux", "freebsd", map[string]string{"HOME": "/home/u"}, filepath.Join("/home/u", ".local", "share", "hrth")},
		{"macos", "darwin", map[string]string{"HOME": "/Users/u", "XDG_DATA_HOME": "/x"}, filepath.Join("/Users/u", "Library", "Application Support", "hrth")},
		{"windows", "windows", map[string]string{"LOCALAPPDATA": `C:\Users\u\AppData\Local`}, filepath.Join(`C:\Users\u\AppData\Local`, "hrth")},
		{"windows without LOCALAPPDATA", "windows", map[string]string{"HOME": "/home/u"}, ""},
		{"no home", "linux", map[string]string{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if runtime.GOOS == "windows" && tt.goos != "windows" {
				t.Skip("Unix paths are not absolute on Windows")
			}
			got, err := dataDir(tt.goos, func(k string) string { return tt.env[k] })
			if tt.want == "" {
				if err == nil {
					t.Fatalf("dataDir = %q, want error", got)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("dataDir = %q, %v; want %q", got, err, tt.want)
			}
		})
	}
}
