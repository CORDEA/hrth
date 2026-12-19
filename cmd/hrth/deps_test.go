package main

import (
	"os/exec"
	"strings"
	"testing"
)

// TestNoNetworkClients guards the promise that hrth works offline and never
// sends data anywhere. Transitive dependencies may link "net" (the SQLite
// driver's UUID dependency reads local interface addresses with it), but no
// client protocol package may be linked, and hrth's own packages may not use
// the network or start other programs at all.
func TestNoNetworkClients(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}} {{join .Imports \",\"}}", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	forbidden := map[string]bool{
		"net/http": true, "crypto/tls": true, "net/smtp": true, "net/rpc": true, "net/mail": true,
	}
	ownForbidden := map[string]bool{"net": true, "os/exec": true}

	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, imports, _ := strings.Cut(line, " ")
		if forbidden[pkg] {
			t.Errorf("binary links %s", pkg)
		}
		if !strings.HasPrefix(pkg, "github.com/CORDEA/hrth") || imports == "" {
			continue
		}
		for _, imp := range strings.Split(imports, ",") {
			if ownForbidden[imp] {
				t.Errorf("%s imports %s", pkg, imp)
			}
		}
	}
}
