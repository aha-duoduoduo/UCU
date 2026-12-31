package platform

import (
	"runtime"
	"strings"
)

// A script file and an interactive shell each own their approvals. Only a shell
// started to execute a command string borrows its caller's session.
func CommandWrapper(pid int) bool {
	name := commandName(pid)
	switch name {
	case "env", "timeout", "gtimeout", "sudo":
		return true
	case "sh", "bash", "zsh", "dash", "fish", "ksh", "cmd", "pwsh", "powershell":
	default:
		return false
	}
	args := processArgs(pid)
	if runtime.GOOS == "darwin" && len(args) > 0 {
		args = args[1:] // kern.procargs2 includes argv[0].
	}
	for i, arg := range args {
		switch name {
		case "cmd":
			switch strings.ToLower(arg) {
			case "/d", "/s", "/q", "/a", "/u", "/v:on", "/v:off", "/e:on", "/e:off":
				continue
			case "/c":
				if i+1 == len(args) {
					return false
				}
				first := strings.ToLower(strings.Trim(args[i+1], `"`))
				return first != "call" && !strings.HasSuffix(first, ".cmd") && !strings.HasSuffix(first, ".bat") &&
					!strings.Contains(first, ".cmd ") && !strings.Contains(first, ".bat ")
			}
			return false
		case "pwsh", "powershell":
			switch strings.ToLower(arg) {
			case "-command", "-c":
				return true
			case "-file", "-f", "-noexit", "-noe":
				return false
			}
			if !strings.HasPrefix(arg, "-") {
				return false
			}
		default:
			if !strings.HasPrefix(arg, "-") || arg == "-" || arg == "--" {
				return false
			}
			if strings.HasPrefix(arg, "--") {
				if arg == "--command" {
					return true
				}
				continue
			}
			if strings.Contains(arg, "i") {
				return false
			}
			if strings.Contains(arg, "c") {
				return true
			}
		}
	}
	return false
}
