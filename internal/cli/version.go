package cli

import "runtime/debug"

// version is set at build time with
// -ldflags "-X github.com/hrth-app/hrth/internal/cli.version=v0.1.0".
var version = "dev"

// Version returns the build version. Builds made with "go install
// module@version" carry the module version in their build info.
func Version() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return version
}
