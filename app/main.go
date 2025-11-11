package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/chzyer/readline"
)

var tmphistory = []string{}
var history_file_path string
var lastAppended = 0
var BUILTINS = []string{"echo", "exit", "type", "pwd", "cd", "history"}
var CMDs = map[string]func(out, err io.Writer, input []string){
	"echo":    echo,
	"exit":    exit,
	"type":    stype,
	"pwd":     pwd,
	"cd":      cd,
	"history": history,
}
var allExecutables []string // Cache for all unique executable names from PATH
var lastTabTime time.Time

var completer = readline.NewPrefixCompleter(
	readline.PcItem("echo"),
	readline.PcItem("exit"),
	readline.PcItem("type"),
	readline.PcItem("pwd"),
	readline.PcItem("cd"),
	readline.PcItemDynamic(listExecutables),
)

func listFiles(path string) func(string) []string {
	return func(line string) []string {
		names := make([]string, 0)
		files, _ := os.ReadDir(path)
		for _, f := range files {
			names = append(names, f.Name())
		}
		return names
	}
}

func readLineListner(rl *readline.Instance, executables []string) func(line []rune, pos int, key rune) (newLine []rune, newPos int, ok bool) {
	return func(line []rune, pos int, key rune) (newLine []rune, newPos int, ok bool) {
		if key == readline.CharTab {
			now := time.Now()
			word := getCurrentWord(line, pos)

			var matches []string
			for _, cmd := range executables {
				if strings.HasPrefix(cmd, word) {
					matches = append(matches, cmd)
				}
			}

			if len(matches) == 0 {
				fmt.Print("\x07") // bell - no matches
				lastTabTime = now
				return line, pos, true
			}

			if len(matches) == 1 {
				suffix := matches[0][len(word):]
				// Add trailing space after completion if suffix is empty or cursor is at the end
				if suffix == "" {
					suffix = " "
				} else {
					// You may want to add a space if the cursor is at the end of the word
					// but generally adding space after completion is safe
					suffix += " "
				}
				// Insert suffix at cursor position
				newLine := make([]rune, 0, len(line)+len(suffix))
				newLine = append(newLine, line[:pos]...)
				newLine = append(newLine, []rune(suffix)...)
				newLine = append(newLine, line[pos:]...)
				newPos := pos + len(suffix)
				lastTabTime = now

				return newLine, newPos, true
			}

			lcp := longestCommonPrefix(matches)
			if len(lcp) > len(word) {
				suffix := lcp[len(word):]
				newLine := make([]rune, 0, len(line)+len(suffix))
				newLine = append(newLine, line[:pos]...)
				newLine = append(newLine, []rune(suffix)...)
				newLine = append(newLine, line[pos:]...)
				newPos := pos + len(suffix)
				lastTabTime = now

				return newLine, newPos, true
			}
			// Multiple matches
			if now.Sub(lastTabTime) < 500*time.Millisecond {
				fmt.Print("\n")
				for _, m := range matches {
					fmt.Print(m, "  ")
				}
				fmt.Print("\n")
				rl.Refresh()
			} else {
				// First tab — bell
				fmt.Print("\x07")
			}
			lastTabTime = now
			return line, pos, true
		}

		return line, pos, false
	}
}

func main() {
	allExecutables = getAllExecutables()

	hist, ok := os.LookupEnv("HISTFILE")
	if !ok {
		hist = "./tmp/cc-shell-history.txt"
	}
	appendHistoryFile(hist)
	history_file_path = hist

	rl, err := readline.NewEx(
		&readline.Config{
			Prompt: "$ ",
			AutoComplete: readline.PcItemDynamic(func(s string) []string {
				return nil
			}),
			InterruptPrompt: "^C",
			// EOFPrompt:       "exit",
			// HistoryFile:     history_file_path,
			// DisableAutoSaveHistory: true,
		},
	)
	if err != nil {
		panic(err)
	}
	defer rl.Close()
	rl.CaptureExitSignal()

	com := append(slices.Clone(BUILTINS), allExecutables...)
	slices.Sort(com)
	com = slices.Compact(com)
	rl.Config.SetListener(readLineListner(rl, com))

	for {
		line, err := rl.Readline()
		if err == readline.ErrInterrupt {
			if len(line) == 0 {
				break
			} else {
				continue
			}
		} else if err == io.EOF {
			break
		}

		// fmt.Fprint(os.Stdout, "$ ")
		// command, err := bufio.NewReader(os.Stdin).ReadString('\n')
		// if err != nil {
		// 	fmt.Fprintln(os.Stderr, "Error reading input:", err)
		// 	break
		// }

		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}

		// append to history
		tmphistory = append(tmphistory, line)

		if err = handleCommands(os.Stdin, os.Stdout, os.Stderr, line); err != nil {
			fmt.Fprintln(os.Stderr, err.Error())
		}
	}

	writeHistoryFile(history_file_path)
}

func handleCommands(writeIn io.Reader, writeOut, writeErr io.Writer, command string) error {
	if strings.Contains(command, "|") {
		return handlePipeline(writeIn, writeOut, writeErr, command)
		// return nil
	}

	spl := parseInput(command)
	cmd := spl[0]
	// fmt.Println(strings.Join(spl, ","))

	redirections := getRedirections(spl)

	argsEnd := len(spl)

	for _, r := range redirections {
		if r.Index < argsEnd {
			argsEnd = r.Index
		}
	}
	args := spl[1:argsEnd]

	for _, r := range redirections {
		targetFile := spl[r.Index+1]
		args = spl[1:r.Index]
		w, err := getRedirectOut(r.Operator, targetFile)
		if err != nil {
			return err
		}
		if file, ok := w.(*os.File); ok {
			if r.Operator == ">" || r.Operator == ">>" || r.Operator == "1>" || r.Operator == "1>>" {
				writeOut = w
			} else if r.Operator == "2>" || r.Operator == "2>>" {
				writeErr = w
			}
			defer file.Close()
		}
	}

	fn, ok := CMDs[cmd]
	if !ok {
		_, err := getExecutablePath(cmd)
		if err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("%s: command not found", cmd)
			}
			return err
		}

		return handleExternalCommand(writeIn, writeOut, writeErr, cmd, args)
	}

	fn(writeOut, writeErr, args)
	return nil
}

func stype(w, werr io.Writer, args []string) {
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
					fmt.Fprintf(werr, "%s: not found\n", arg)
					return
				}
				fmt.Fprintf(werr, "%s: not found\n", arg)
				return
			}
			fmt.Fprintf(w, "%s is %s\n", arg, path)
			return
		}

		fmt.Fprintf(w, "%s is a shell builtin\n", arg)
	}
}

func echo(w, werr io.Writer, args []string) {
	str := strings.Join(args, " ")
	fmt.Fprint(w, str+"\n")
}

func exit(w, werr io.Writer, args []string) {
	writeHistoryFile(history_file_path)
	if len(args) == 0 {
		os.Exit(0)
		return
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
}

func pwd(w, werr io.Writer, _ []string) {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(werr, "pwd: %v\n", err)
		return
	}

	fmt.Fprintf(w, dir+"\n")
}

func cd(w, werr io.Writer, args []string) {
	pth := args[0]

	if strings.HasPrefix(pth, "~") {
		homedir, err := os.UserHomeDir()
		if err != nil {
			fmt.Fprintf(werr, err.Error()+"\n")
			return
		}
		pth = strings.Replace(pth, "~", homedir, 1)
	}

	err := os.Chdir(pth)
	if err != nil {
		fmt.Fprintf(werr, "cd: %s: No such file or directory\n", pth)
		return
	}
}

func history(w, werr io.Writer, args []string) {
	if len(args) < 1 {
		for i, line := range tmphistory {
			if strings.TrimSpace(line) != "" {
				fmt.Fprintf(w, "%d  %s\n", i+1, line)
			}
		}

	} else if slices.Contains(args, "-r") {
		rIdx := slices.Index(args, "-r")
		if rIdx+1 > len(args) {
			fmt.Fprint(werr, "missing history file path")
			return
		}
		path := args[rIdx+1]

		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprint(werr, err.Error())
			return
		}
		lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
		for _, line := range lines {
			if strings.TrimSpace(line) != "" {
				tmphistory = append(tmphistory, line)
			}
		}
	} else if slices.Contains(args, "-w") {
		wIdx := slices.Index(args, "-w")
		if wIdx+1 > len(args) {
			fmt.Fprint(werr, "missing history file path")
			return
		}
		path := args[wIdx+1]

		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0755); err != nil {
			fmt.Fprint(werr, err.Error())
			return
		}

		var out bytes.Buffer

		for _, line := range tmphistory {
			if strings.TrimSpace(line) != "" {
				out.WriteString(line + "\n")
			}
		}

		err := os.WriteFile(path, out.Bytes(), 0644)
		if err != nil {
			fmt.Fprint(werr, err.Error())
			return
		}

	} else if slices.Contains(args, "-a") {
		aIdx := slices.Index(args, "-a")
		if aIdx+1 > len(args) {
			fmt.Fprint(werr, "missing history file path")
			return
		}
		path := args[aIdx+1]

		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0755); err != nil {
			fmt.Fprint(werr, err.Error())
			return
		}

		var out bytes.Buffer

		for _, line := range tmphistory[lastAppended:] {
			if strings.TrimSpace(line) != "" {
				out.WriteString(line + "\n")
			}
		}

		file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
		defer file.Close()
		if err != nil {
			fmt.Fprint(werr, err.Error())
			return
		}

		file.Write(out.Bytes())
		lastAppended = len(tmphistory)
	} else {
		n, err := strconv.Atoi(args[0])
		if err != nil {
			fmt.Fprintf(werr, "history: %s: Invalid argument", args[0])
			return
		}
		total := len(tmphistory)
		if total == 0 {
			return
		}
		start := 0
		if n < total {
			start = total - n
		}
		for i := start; i < total; i++ {
			fmt.Fprintf(w, "%d  %s\n", i+1, tmphistory[i])
		}
	}
}

func getExecutablePath(cmd string) (string, error) {
	for dir := range strings.SplitSeq(os.Getenv("PATH"), string(os.PathListSeparator)) {
		p := filepath.Join(dir, cmd)
		info, err := os.Stat(p)
		if err != nil {
			continue
		}

		mode := info.Mode()
		// can execute
		if mode&0111 != 0 {
			// File exists and is executable
			return p, nil
		}
	}

	return "", os.ErrNotExist
}

func getAllExecutables() []string {
	dirs := strings.Split(os.Getenv("PATH"), string(os.PathListSeparator))
	seen := make(map[string]bool)
	var names []string

	for _, dir := range dirs {
		files, err := os.ReadDir(dir)
		if err != nil {
			continue // Skip invalid directories
		}

		for _, f := range files {
			info, err := f.Info()
			if err != nil {
				continue
			}

			mode := info.Mode()
			name := info.Name()
			if mode&0111 != 0 && !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return names

}

func listExecutables(line string) []string {
	var matches []string
	for _, exe := range allExecutables {
		if strings.HasPrefix(exe, line) {
			matches = append(matches, exe)
		}
	}
	return matches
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

type Redirection struct {
	Index    int
	Operator string
}

func getRedirections(toks []string) []Redirection {
	redirectionToks := []string{">>", ">", "1>", "1>>", "2>", "2>>"}
	var redirections []Redirection

	for _, v := range redirectionToks {
		if found := slices.Index(toks, v); found != -1 {
			redirections = append(redirections, Redirection{
				Index:    found,
				Operator: v,
			})
		}
	}

	return redirections
}

func getRedirectOut(tok string, targetFile string) (io.Writer, error) {
	dir := filepath.Dir(targetFile)
	if dir != "." && dir != "/" {
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			return nil, fmt.Errorf("no such file or directory: %s", targetFile)
		}
	}

	var output io.Writer
	var err error

	switch tok {
	case ">>", "1>>", "2>>":
		output, err = os.OpenFile(targetFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	case ">", "1>", "2>":
		output, err = os.Create(targetFile)
	default:
		return nil, fmt.Errorf("unsupported redirection operator: %s", tok)
	}

	if err != nil {
		return nil, err
	}

	return output, nil
}

func getCurrentWord(line []rune, pos int) string {
	start := pos

	for start > 0 && line[start-1] != ' ' {
		start--
	}
	end := pos

	for end < len(line) && line[end] != ' ' {
		end++
	}

	return string(line[start:end])
}

func longestCommonPrefix(strs []string) string {
	if len(strs) == 0 {
		return ""
	}
	prefix := strs[0]
	for _, str := range strs[1:] {
		i := 0
		for i < len(prefix) && i < len(str) && prefix[i] == str[i] {
			i++
		}
		prefix = prefix[:i]
		if prefix == "" {
			break
		}
	}
	return prefix
}

func handleExternalCommand(stdIn io.Reader, stdOut, stdErr io.Writer, command string, args []string) error {
	cmd := exec.Command(command, args...)

	cmd.Stdin = stdIn
	cmd.Stdout = stdOut
	cmd.Stderr = stdErr

	err := cmd.Run()
	if err != nil {
		if _, ok := err.(*exec.ExitError); ok {
			return nil
		}
		return err
	}
	return nil
}

func handlePipeline(stdIn io.Reader, stdOut, stdErr io.Writer, input string) error {
	parts := strings.SplitN(input, "|", 2)
	left := strings.TrimSpace(parts[0])
	right := strings.TrimSpace(parts[1])

	pipeReader, pipeWriter := io.Pipe()

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		// fmt.Println("[DEBUG] Left goroutine started")

		defer pipeWriter.Close()

		handleCommands(stdIn, pipeWriter, stdErr, left)
		// fmt.Println("[DEBUG] Left goroutine finished")
	}()

	go func() {
		defer wg.Done()
		// fmt.Println("[DEBUG] Right goroutine started")
		defer pipeReader.Close()

		handleCommands(pipeReader, stdOut, stdErr, right)
		// fmt.Println("[DEBUG] Right goroutine finished")
	}()

	wg.Wait()

	return nil
}

func appendHistoryFile(path string) {
	dir := filepath.Dir(path)
	os.MkdirAll(dir, 0755)
	if _, err := os.Stat(path); os.IsNotExist(err) {
		os.WriteFile(path, []byte{}, 0644)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return
	}

	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			tmphistory = append(tmphistory, line)
		}
	}
	lastAppended = len(tmphistory)
}

func writeHistoryFile(path string) {
	if len(tmphistory) > 0 {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0755); err != nil {
			// ignore or log
		}
		data := strings.Join(tmphistory, "\n") + "\n"
		os.WriteFile(path, []byte(data), 0644)
	}
}
