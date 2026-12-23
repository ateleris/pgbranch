package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

var stdin = bufio.NewReader(os.Stdin)

// readLine reads a line from stdin, giving up when ctx is cancelled so that
// Ctrl-C works at a prompt.
func readLine(ctx context.Context) (string, error) {
	type result struct {
		line string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := stdin.ReadString('\n')
		ch <- result{line, err}
	}()

	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-ch:
		if r.err != nil && (!errors.Is(r.err, io.EOF) || r.line == "") {
			return "", r.err
		}
		return strings.TrimSpace(r.line), nil
	}
}

func confirm(ctx context.Context, question string) bool {
	fmt.Printf("%s [y/N]: ", question)
	answer, err := readLine(ctx)
	if err != nil {
		fmt.Println()
		return false
	}
	answer = strings.ToLower(answer)
	return answer == "y" || answer == "yes"
}
