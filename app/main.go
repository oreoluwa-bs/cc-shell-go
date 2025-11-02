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

func handleCommands(command string) error {
	spl := strings.Split(strings.TrimSpace(command), " ")
	cmd := spl[0]
	args := spl[1:]

	switch cmd {
	case "echo":
		str := strings.Join(args, " ")
		fmt.Fprint(os.Stdout, str+"\n")
		return nil

	case "exit":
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

	return fmt.Errorf("%s: command not found", cmd)
}
