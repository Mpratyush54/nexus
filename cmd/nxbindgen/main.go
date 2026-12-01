// Command nxbindgen writes the desktop method-name constants
// (bindings/csharp/NxMethods.g.cs and bindings/swift/NxMethods.swift) from
// internal/core.Methods. Run from the repo root: go run ./cmd/nxbindgen
package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"central-memory/internal/core"
)

const header = "// Generated from internal/core.Methods. Do not edit by hand.\n"

func main() {
	root := "."
	if len(os.Args) > 1 {
		root = os.Args[1]
	}
	if err := write(root); err != nil {
		fmt.Fprintln(os.Stderr, "nxbindgen:", err)
		os.Exit(1)
	}
}

func write(root string) error {
	methods := core.Methods()
	var cs, sw strings.Builder
	cs.WriteString(header + "namespace Nexus.Core\n{\n    public static class NxMethods\n    {\n")
	sw.WriteString(header + "public enum NxMethods {\n")
	seen := map[string]bool{}
	for _, m := range methods {
		if seen[m] {
			continue
		}
		seen[m] = true
		name := pascal(m)
		fmt.Fprintf(&cs, "        public const string %s = %q;\n", name, m)
		fmt.Fprintf(&sw, "    public static let %s = %q\n", lowerFirst(name), m)
	}
	cs.WriteString("    }\n}\n")
	sw.WriteString("}\n")
	if err := os.WriteFile(filepath.Join(root, "bindings", "csharp", "NxMethods.g.cs"), []byte(cs.String()), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "bindings", "swift", "NxMethods.swift"), []byte(sw.String()), 0o644)
}

// pascal turns "auth.tokens.list" / "sessions.restore_ide_history" into
// AuthTokensList / SessionsRestoreIdeHistory.
func pascal(method string) string {
	var b strings.Builder
	for _, part := range strings.FieldsFunc(method, func(r rune) bool { return r == '.' || r == '_' || r == '-' }) {
		r := []rune(part)
		r[0] = unicode.ToUpper(r[0])
		b.WriteString(string(r))
	}
	return b.String()
}

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) > 0 {
		r[0] = unicode.ToLower(r[0])
	}
	return string(r)
}
