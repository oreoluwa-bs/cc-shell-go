package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	for {
		fmt.Fprint(os.Stdout, "$ ")
		command, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil {
			fmt.Fprintln(os.Stderr, "Error reading input:", err)
			break
		}

		if err = handleCommands(command); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
		}
	}
}

var BUILTINS = []string{"echo", "exit", "type", "pwd", "cd"}
var CMDs = map[string]func(input []string) error{
	"echo": echo,
	"exit": exit,
	"type": stype,
	"pwd":  pwd,
	"cd":   cd,
}

func handleCommands(command string) error {
	spl, err := parseInput(command)
	if err != nil {
		return err
	}
	cmd := spl[0]
	args := spl[1:]

	fn, ok := CMDs[cmd]
	if !ok {
		path, err := getExecutablePath(cmd)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("%s: command not found", cmd)
			}
			return err
		}

		var procAttr os.ProcAttr
		procAttr.Files = []*os.File{os.Stdin, os.Stdout, os.Stderr}

		proc, err := os.StartProcess(path, spl, &procAttr)
		if err != nil {
			return err
		}
		_, err = proc.Wait()
		return err
	}

	return fn(args)
}

func stype(args []string) error {
	for _, arg := range args {
		found := false
		for _, d := range BUILTINS {
			if d == arg {
				found = true
				break
			}
		}
		if !found {
			path, err := getExecutablePath(arg)
			if err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("%s: not found", arg)
				}
				return err
			}
			fmt.Fprintf(os.Stdin, "%s is %s\n", arg, path)
			return nil
		}

		fmt.Fprintf(os.Stdin, "%s is a shell builtin\n", arg)
		return nil
	}
	return nil
}

func echo(args []string) error {
	str := strings.Join(args, " ")
	fmt.Fprint(os.Stdout, str+"\n")
	return nil
}

func exit(args []string) error {
	if len(args) == 0 {
		os.Exit(0)
		return nil
	}
	codestr := args[0]
	code, err := strconv.Atoi(codestr)
	if err != nil {
		os.Exit(1)
	}
	if code == 0 {
		os.Exit(code)
	}
	os.Exit(1)

	return nil
}

func pwd(_ []string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}

	fmt.Fprintf(os.Stdin, dir+"\n")
	return nil
}

func cd(args []string) error {
	pth := args[0]

	if strings.HasPrefix(pth, "~") {
		homedir, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		pth = strings.Replace(pth, "~", homedir, 1)
	}

	err := os.Chdir(pth)
	if err != nil {
		return fmt.Errorf("cd: %s: No such file or directory", pth)
	}
	return err
}

func getExecutablePath(cmd string) (string, error) {
	dirs := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))

	for _, dir := range dirs {
		p := filepath.Join(dir, cmd)
		info, err := os.Stat(p)
		if err != nil {
			continue
		}

		mode := info.Mode()
		// can execute
		if mode.IsRegular() && mode&0111 != 0 {
			// File exists and is executable
			return p, nil
		}
	}

	return "", os.ErrNotExist
}

func parseInput(input string) ([]string, error) {
	var args []string
	var buf strings.Builder
	inQuote := rune(0)
	escaped := false

	for _, chr := range strings.TrimSpace(input) {

		switch {
		case escaped:
			buf.WriteRune(chr)
			escaped = false
		case chr == '\\':
			if inQuote == '\'' {
				buf.WriteRune('\\')
			} else {
				escaped = true
			}
		case chr == '"':
			if inQuote == 0 {
				inQuote = chr
			} else if inQuote == '"' {
				inQuote = 0
			} else {
				buf.WriteRune(chr) // literal inside single quotes
			}
		case chr == '\'':
			if inQuote == 0 {
				inQuote = chr
			} else if inQuote == '\'' {
				inQuote = 0
			} else if inQuote == '"' {
				buf.WriteRune(chr) // literal inside double quotes
			}

		case (chr == ' ' || chr == '\t') && inQuote == 0:
			if buf.Len() > 0 {
				args = append(args, buf.String())
				buf.Reset()
			}
		default:
			buf.WriteRune(chr)
		}
	}

	if escaped {
		buf.WriteRune('\\')
	}

	if buf.Len() > 0 {
		args = append(args, buf.String())
	}

	if inQuote != 0 {
		fmt.Fprint(os.Stdout, "qoute> ")
		rest, err := bufio.NewReader(os.Stdin).ReadString('\'')
		if err != nil {
			return []string{}, fmt.Errorf("Error reading input (unclosed quote): %v", err)
		}
		return parseInput(input + rest)
	}

	return args, nil
}
