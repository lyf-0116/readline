package readline

import (
	"bytes"
	"errors"
	"io"
	"sync"
	"testing"
	"time"
)

type testOutputBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *testOutputBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *testOutputBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *testOutputBuffer) Contains(text string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return bytes.Contains(b.buf.Bytes(), []byte(text))
}

type passwordCancelLineResult struct {
	line string
	err  error
}

func TestPasswordCancelThenImmediateReadlineEcho(t *testing.T) {
	stdinReader, stdinWriter := io.Pipe()
	output := &testOutputBuffer{}
	cfg := &Config{
		Prompt:              "NORMAL> ",
		HistoryLimit:        -1,
		ForceUseInteractive: true,
		Stdin:               stdinReader,
		Stdout:              output,
		Stderr:              output,
		FuncGetWidth:        func() int { return 80 },
		FuncIsTerminal:      func() bool { return true },
		FuncMakeRaw:         func() error { return nil },
		FuncExitRaw:         func() error { return nil },
	}

	rl, err := NewEx(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdinWriter.Close()
		_ = rl.Close()
	})

	passwordErr := make(chan error, 1)
	go func() {
		_, err := rl.ReadPassword("PASS> ")
		passwordErr <- err
	}()
	go func() {
		_, _ = stdinWriter.Write([]byte{byte(CharInterrupt)})
	}()

	select {
	case err := <-passwordErr:
		if !errors.Is(err, ErrInterrupt) {
			t.Fatalf("password cancel error = %v, want %v", err, ErrInterrupt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("password prompt did not return after cancel")
	}

	lineResult := make(chan passwordCancelLineResult, 1)
	go func() {
		line, err := rl.Readline()
		lineResult <- passwordCancelLineResult{line: line, err: err}
	}()
	go func() {
		_, _ = stdinWriter.Write([]byte("a"))
	}()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if output.Contains("NORMAL> a") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !output.Contains("NORMAL> a") {
		t.Fatalf("typed character was not echoed after password cancel: %q", output.String())
	}

	go func() {
		_, _ = stdinWriter.Write([]byte{'\r'})
	}()
	select {
	case result := <-lineResult:
		if result.err != nil || result.line != "a" {
			t.Fatalf("next line = %q, %v; want %q, nil", result.line, result.err, "a")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("next read line did not return after Enter")
	}
}
