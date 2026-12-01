package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	processadapter "github.com/addressanup/level7-dev-loop/internal/l7/adapter/process"
	cliapp "github.com/addressanup/level7-dev-loop/internal/l7/app"
	"github.com/addressanup/level7-dev-loop/internal/l7/domain"
	"github.com/addressanup/level7-dev-loop/internal/l7/presentation"
)

var version = "1.0.0-dev"

const (
	maxArguments     = 1024
	maxArgumentBytes = 4096
	maxInputBytes    = 1 << 20
)

func main() {
	ctx, cancel := processadapter.NotifyContext(context.Background())
	defer cancel()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, arguments []string, stdout, stderr io.Writer) int {
	return runWithInput(ctx, arguments, os.Stdin, stdout, stderr)
}

func runWithInput(ctx context.Context, arguments []string, input io.Reader, stdout, stderr io.Writer) int {
	workingDirectory, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "FAILED code=L7-CLI-004 message=%q\n", "cannot determine working directory")
		return 1
	}
	return runAtWithInput(ctx, arguments, workingDirectory, stdout, stderr, input)
}

func runAt(ctx context.Context, arguments []string, workingDirectory string, stdout, stderr io.Writer) int {
	return runAtWithInput(ctx, arguments, workingDirectory, stdout, stderr, nil)
}

func runAtWithInput(ctx context.Context, arguments []string, workingDirectory string, stdout, stderr io.Writer, input io.Reader) int {
	if handled, exitCode := runOrchestrationCommand(ctx, arguments, workingDirectory, input, stdout, stderr); handled {
		return exitCode
	}
	application := cliapp.New(version)
	request, jsonOutput, invalid := parseArguments(arguments, application)
	var result domain.Result
	if invalid != nil {
		result = *invalid
	} else {
		result = application.ExecuteRequest(ctx, request)
	}

	var output []byte
	if jsonOutput {
		var err error
		output, err = presentation.JSON(result)
		if err != nil {
			fmt.Fprintf(stderr, "FAILED code=L7-CLI-002 message=%q\n", "cannot render JSON output")
			return 1
		}
	} else {
		output = presentation.Text(result)
	}
	if written, err := stdout.Write(output); err != nil || written != len(output) {
		fmt.Fprintf(stderr, "FAILED code=L7-CLI-002 message=%q\n", "cannot write command output")
		return 1
	}
	return result.ExitCode()
}

func parseArguments(arguments []string, application cliapp.Application) (domain.Request, bool, *domain.Result) {
	invalid := func(subject, message string, jsonOutput bool) (domain.Request, bool, *domain.Result) {
		result := application.Invalid(subject, message)
		return domain.Request{}, jsonOutput, &result
	}
	if len(arguments) > maxArguments {
		return invalid("", "too many arguments", false)
	}
	total := 0
	jsonCount := 0
	filtered := make([]string, 0, len(arguments))
	for _, argument := range arguments {
		if len(argument) > maxArgumentBytes {
			return invalid("", "argument exceeds size limit", jsonCount > 0)
		}
		total += len(argument)
		if total > maxInputBytes {
			return invalid("", "argument input exceeds total size limit", jsonCount > 0)
		}
		if argument == "--json" {
			jsonCount++
			continue
		}
		filtered = append(filtered, argument)
	}
	jsonOutput := jsonCount > 0
	if jsonCount > 1 {
		return invalid("--json", "duplicate --json flag", true)
	}
	if len(filtered) == 0 {
		return domain.Request{Command: domain.CommandHelp}, jsonOutput, nil
	}
	if filtered[0] == "--help" || filtered[0] == "-h" {
		if len(filtered) != 1 {
			return invalid(strings.Join(filtered, " "), "help flag does not accept command arguments", jsonOutput)
		}
		return domain.Request{Command: domain.CommandHelp}, jsonOutput, nil
	}
	if filtered[0] == "--version" {
		if len(filtered) != 1 {
			return invalid(strings.Join(filtered, " "), "version flag does not accept command arguments", jsonOutput)
		}
		return domain.Request{Command: domain.CommandVersion}, jsonOutput, nil
	}
	if strings.HasPrefix(filtered[0], "-") {
		return invalid(filtered[0], "unknown flag", jsonOutput)
	}
	request := domain.Request{Command: domain.Command(filtered[0])}
	options := filtered[1:]
	switch request.Command {
	case domain.CommandHelp, domain.CommandVersion:
		if len(options) != 0 {
			if strings.HasPrefix(options[0], "-") {
				return invalid(options[0], "unknown flag", jsonOutput)
			}
			return invalid(strings.Join(options, " "), "command does not accept options", jsonOutput)
		}
	default:
		if len(options) != 0 {
			return invalid(strings.Join(filtered, " "), "unknown command", jsonOutput)
		}
	}
	return request, jsonOutput, nil
}

func terminalAvailable(value any) bool {
	file, ok := value.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
