package mcpproxy

import (
	"fmt"
	"io"
	"log"
	"os"
	"strings"
	"time"

	"central-memory/internal/diagnostics"
)

// LogPrefix names the proxy's log files: <logs dir>/mcp-YYYYMMDD.log, in
// the same folder and line format as the desktop (nexus-*.log) and core
// (core-*.log) logs, so "Report a problem" can include them.
const LogPrefix = "mcp"

// OpenLog returns the proxy's file logger and a close function.
//
// Never stdout: stdout is the JSON-RPC channel, and one stray line there
// makes the host drop the MCP connection. Lines are redacted (tokens,
// emails, home paths) by diagnostics.LogWriter before they reach disk, and
// files rotate at 2 MiB / new UTC day, keeping 5.
//
// NEXUS_MCP_LOG=off disables logging; NEXUS_MCP_LOG_DIR overrides the
// folder (default: %LOCALAPPDATA%\Nexus\logs, ~/.nexus/logs elsewhere).
func OpenLog(version string) (*log.Logger, func()) {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("NEXUS_MCP_LOG"))); v == "off" || v == "0" || v == "false" {
		return log.New(io.Discard, "", 0), func() {}
	}
	dir := strings.TrimSpace(os.Getenv("NEXUS_MCP_LOG_DIR"))
	if dir == "" {
		dir = diagnostics.LogsDir(diagnostics.DefaultDir())
	}
	return openLogIn(dir, version)
}

func openLogIn(dir, version string) (*log.Logger, func()) {
	header := func() string {
		return diagnostics.FormatLogLine(time.Now(), "INFO", LogPrefix,
			fmt.Sprintf("log: nexus-mcp-proxy %s, %s, pid %d", orUnknown(version), diagnostics.OSString(), os.Getpid()))
	}
	file := diagnostics.NewRollingFile(dir, LogPrefix, diagnostics.MaxLogFileBytes, diagnostics.MaxLogFiles, header)
	w := &diagnostics.LogWriter{Out: file, Source: LogPrefix}
	return log.New(w, "", 0), func() { _ = file.Close() }
}

func orUnknown(s string) string {
	if strings.TrimSpace(s) == "" {
		return "dev"
	}
	return s
}
