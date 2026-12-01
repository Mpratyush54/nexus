package main

import (
	"os"
	"testing"
)

// TestMain keeps the proxy's log files out of the developer's real Nexus
// logs folder.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "nexus-mcp-proxy-logs-")
	if err == nil {
		os.Setenv("NEXUS_MCP_LOG_DIR", dir)
	}
	code := m.Run()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	os.Exit(code)
}
