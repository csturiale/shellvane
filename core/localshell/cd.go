package localshell

import (
	"path/filepath"
	"strings"
)

// CdCommand is what to type into the program's shell to change folder to
// dir: the shell's own quoting, a leading space (bash and zsh can keep it
// out of the history) and Enter.
func CdCommand(p Program, dir string) string {
	name := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.ReplaceAll(p.Path, `\`, "/")), ".exe"))
	switch name {
	case "pwsh", "powershell":
		return " Set-Location -LiteralPath '" + strings.ReplaceAll(dir, "'", "''") + "'\r"
	case "cmd":
		return `cd /d "` + dir + "\"\r"
	case "fish":
		return " cd '" + strings.NewReplacer(`\`, `\\`, "'", `\'`).Replace(dir) + "'\r"
	default:
		return " cd -- '" + strings.ReplaceAll(dir, "'", `'\''`) + "'\r"
	}
}
