package main

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	maxArguments     = 32
	maxArgumentBytes = 4096
)

// command is a validated tool invocation. path is always one of the literals in
// parseCommand and args is passed as a vector, so no shell ever sees the request.
type command struct {
	path string
	args []string
}

var (
	echoArgument = regexp.MustCompile(`^[A-Za-z0-9._,:=@/+-]+$`)
	unameFlag    = regexp.MustCompile(`^-[asnrvm]+$`)
)

// parseCommand maps a request onto the allow-list of tools. Anything that is not
// listed, and any argument a listed tool does not expect, is rejected.
func parseCommand(toolName, arguments string) (command, error) {
	if len(arguments) > maxArgumentBytes {
		return command{}, fmt.Errorf("arguments exceed %d bytes", maxArgumentBytes)
	}
	args := strings.Fields(arguments)
	if len(args) > maxArguments {
		return command{}, fmt.Errorf("more than %d arguments", maxArguments)
	}

	var path string
	var allowed *regexp.Regexp // nil: the tool takes no arguments
	switch toolName {
	case "echo":
		path, allowed = "echo", echoArgument
	case "uname":
		path, allowed = "uname", unameFlag
	case "date":
		path = "date"
	case "id":
		path = "id"
	case "whoami":
		path = "whoami"
	default:
		return command{}, fmt.Errorf("tool %q is not allowed", toolName)
	}

	for _, arg := range args {
		if allowed == nil || !allowed.MatchString(arg) {
			return command{}, fmt.Errorf("argument %q is not allowed for tool %q", arg, toolName)
		}
	}
	return command{path: path, args: args}, nil
}
