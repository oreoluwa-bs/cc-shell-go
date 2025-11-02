package main

import (
	"bufio"
	"fmt"
	"os"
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

var BUILTINS = []string{"echo", "exit", "type"}
var CMDs = map[string]func(input []string) error{
	"echo": echo,
	"exit": exit,
	"type": stype,
}

func handleCommands(command string) error {
	spl := strings.Split(strings.TrimSpace(command), " ")
	cmd := spl[0]
	args := spl[1:]

	fn, ok := CMDs[cmd]
	if !ok {
		return fmt.Errorf("%s: command not found", cmd)
	}
	return fn(args)
}

func stype(args []string) error {
	for _, v := range args {
		found := false
		for _, d := range BUILTINS {
			if d == v {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s: command not found", v)
		}

		fmt.Fprintf(os.Stdin, "%s is a shell builtin\n", v)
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
