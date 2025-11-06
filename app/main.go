package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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

		command = strings.TrimSpace(command)
		if command == "" {
			continue
		}
		if err = handleCommands(command); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
		}
	}
}

var BUILTINS = []string{"echo", "exit", "type", "pwd", "cd"}
var CMDs = map[string]func(out io.Writer, input []string) error{
	"echo": echo,
	"exit": exit,
	"type": stype,
	"pwd":  pwd,
	"cd":   cd,
}

func handleCommands(command string) error {
	spl := parseInput(command)
	cmd, args := spl[0], spl[1:]
	// fmt.Println(strings.Join(spl, ","))

	var output io.Writer = os.Stdout

	rdrIndex := getRedirectionIndex(spl)

	if rdrIndex != -1 {
		targetFile := spl[rdrIndex+1]
		args = spl[1:rdrIndex]

		out, err := getRedirectOut(spl[rdrIndex], targetFile)
		if err != nil {
			return err
		}
		output = out
		if file, ok := output.(*os.File); ok {
			defer file.Close()
		}
	}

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
		procAttr.Files = []*os.File{os.Stdin, output.(*os.File), os.Stderr}

		a := []string{cmd}
		a = append(a, args...)
		proc, err := os.StartProcess(path, a, &procAttr)
		if err != nil {
			return err
		}
		_, err = proc.Wait()
		return err
	}

	return fn(output, args)
}

func stype(w io.Writer, args []string) error {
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
			fmt.Fprintf(w, "%s is %s\n", arg, path)
			return nil
		}

		fmt.Fprintf(w, "%s is a shell builtin\n", arg)
		return nil
	}
	return nil
}

func echo(w io.Writer, args []string) error {
	str := strings.Join(args, " ")
	fmt.Fprint(w, str+"\n")
	return nil
}

func exit(w io.Writer, args []string) error {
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

func pwd(w io.Writer, _ []string) error {
	dir, err := os.Getwd()
	if err != nil {
		return err
	}

	fmt.Fprintf(w, dir+"\n")
	return nil
}

func cd(w io.Writer, args []string) error {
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

func parseInput(input string) []string {
	var result []string
	var current string
	inSingleQuotes, inDoubleQuotes, escaped := false, false, false
	for i := 0; i < len(input); i++ {
		var curChar = input[i]
		if escaped && inDoubleQuotes {
			if curChar == '$' || curChar == '"' || curChar == '\\' {
				current += string(curChar)
			} else {
				current += "\\"
				current += string(curChar)
			}
			escaped = false
		} else if escaped {
			escaped = false
			current += string(curChar)
		} else if curChar == '\'' && !inDoubleQuotes {
			inSingleQuotes = !inSingleQuotes
		} else if curChar == '"' && !inSingleQuotes {
			inDoubleQuotes = !inDoubleQuotes
		} else if curChar == '\\' && !inSingleQuotes {
			escaped = true
		} else if curChar == ' ' && !inSingleQuotes && !inDoubleQuotes {
			if current != "" {
				result = append(result, current)
				current = ""
			}
		} else {
			current += string(curChar)
		}
	}
	if current != "" {
		result = append(result, current)
	}

	return result
}

func getRedirectionIndex(toks []string) int {
	redirectionToks := []string{">>", ">", "1>"}

	for _, v := range redirectionToks {
		if found := slices.Index(toks, v); found != -1 {
			return found
		}
	}

	return -1
}

func getRedirectOut(tok string, targetFile string) (io.Writer, error) {
	var output io.Writer

	if tok == ">>" {
		ro, err := os.OpenFile(targetFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		if err != nil {
			return nil, err
		}
		output = ro
	} else if tok == ">" || tok == "1>" {
		ro, err := os.Create(targetFile)
		if err != nil {
			return nil, err
		}
		output = ro
	}

	return output, nil
}
