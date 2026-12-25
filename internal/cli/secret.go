package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// readAPIKey reads a key that must not appear in the command line, where other
// users of the machine and the shell history can see it. arg is "-" for a key
// piped to stdin, or "" to ask for it on the terminal.
func readAPIKey(ctx context.Context, arg string, stdin io.Reader, stderr io.Writer) (string, error) {
	var line string
	var err error
	if arg == "-" {
		if stdin == nil {
			return "", errors.New("no API key on stdin")
		}
		var raw []byte
		raw, err = io.ReadAll(io.LimitReader(stdin, 4096))
		line = string(raw)
	} else {
		f, ok := stdin.(*os.File)
		if !ok || !isTerminal(f) {
			return "", errors.New("no terminal to ask for the API key; pipe it in: cutspec auth set-key - < key.txt")
		}
		line, err = askHidden(ctx, f, "API key: ", stderr)
	}
	if err != nil {
		return "", err
	}
	key := strings.TrimSpace(line)
	if key == "" {
		return "", errors.New("no API key given")
	}
	if strings.ContainsAny(key, " \t\r\n") {
		return "", errors.New("the API key must be a single word")
	}
	return key, nil
}

func isTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// askHidden asks for one line on the terminal f, without showing what is typed
// where stty is available.
func askHidden(ctx context.Context, f *os.File, prompt string, stderr io.Writer) (string, error) {
	stty := func(arg string) error {
		cmd := exec.Command("stty", arg)
		cmd.Stdin = f
		return cmd.Run()
	}
	hidden := stty("-echo") == nil
	defer func() {
		if hidden {
			_ = stty("echo")
			fmt.Fprintln(stderr) // the Enter key was not shown either
		}
	}()
	fmt.Fprint(stderr, prompt)

	type result struct {
		line string
		err  error
	}
	done := make(chan result, 1)
	go func() {
		line, err := bufio.NewReader(f).ReadString('\n')
		if errors.Is(err, io.EOF) {
			err = nil
		}
		done <- result{line, err}
	}()
	select {
	case r := <-done:
		return r.line, r.err
	case <-ctx.Done(): // Ctrl+C: show input again before the process ends
		return "", ctx.Err()
	}
}
