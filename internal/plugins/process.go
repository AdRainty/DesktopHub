package plugins

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
)

type launcher func(context.Context, Boot, <-chan string, func(Event)) (func() error, error)

// The child always runs this executable. Paths, scripts and saved data never
// appear in its command line. EOF on the inherited pipe closes the window.
func startProcess(ctx context.Context, b Boot, commands <-chan string, emit func(Event)) (func() error, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return runHost(ctx, exe, b, commands, emit)
}

func runHost(ctx context.Context, exe string, b Boot, commands <-chan string, emit func(Event)) (func() error, error) {
	cmd := exec.CommandContext(ctx, exe, "--plugin-host")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, err
	}
	go func() {
		defer in.Close()
		enc := json.NewEncoder(in)
		if enc.Encode(b) != nil {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case action := <-commands:
				if action == "close" || enc.Encode(action) != nil {
					return
				}
			}
		}
	}()
	return func() error {
		scan := bufio.NewScanner(out)
		scan.Buffer(nil, 256<<10)
		for scan.Scan() {
			var e Event
			if json.Unmarshal(scan.Bytes(), &e) == nil {
				emit(e)
			}
		}
		if scan.Err() != nil {
			_ = cmd.Process.Kill()
		}
		return errors.Join(scan.Err(), cmd.Wait())
	}, nil
}
