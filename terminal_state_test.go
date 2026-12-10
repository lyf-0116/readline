package readline

import (
	"io"
	"strings"
	"testing"
)

func TestTerminalRawLeasePairsEnterWithItsConfigExit(t *testing.T) {
	var events []string

	cfgA := &Config{
		FuncMakeRaw: func() error {
			events = append(events, "enter-a")
			return nil
		},
		FuncExitRaw: func() error {
			events = append(events, "exit-a")
			return nil
		},
	}
	cfgB := &Config{
		Stdin: io.NopCloser(strings.NewReader("")),
		FuncMakeRaw: func() error {
			events = append(events, "enter-b")
			return nil
		},
		FuncExitRaw: func() error {
			events = append(events, "exit-b")
			return nil
		},
	}

	terminal := &Terminal{cfg: cfgA}
	if err := terminal.EnterRawMode(); err != nil {
		t.Fatal(err)
	}
	if err := terminal.SetConfig(cfgB); err != nil {
		t.Fatal(err)
	}
	defer cfgB.Stdin.Close()

	if err := terminal.ExitRawMode(); err != nil {
		t.Fatal(err)
	}

	want := []string{"enter-a", "exit-a"}
	if got := strings.Join(events, ","); got != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", events, want)
	}
}

func TestTerminalRawLeaseReusesLeaseForSequentialEntries(t *testing.T) {
	enters, exits := 0, 0
	cfg := &Config{
		FuncMakeRaw: func() error {
			enters++
			return nil
		},
		FuncExitRaw: func() error {
			exits++
			return nil
		},
	}
	terminal := &Terminal{cfg: cfg}

	for i := 0; i < 4; i++ {
		if err := terminal.EnterRawMode(); err != nil {
			t.Fatal(err)
		}
		if err := terminal.ExitRawMode(); err != nil {
			t.Fatal(err)
		}
	}

	if enters != 4 || exits != 4 {
		t.Fatalf("calls = enters:%d exits:%d, want 4/4", enters, exits)
	}
	if len(terminal.rawLeases) != 0 {
		t.Fatalf("raw leases left behind: %d", len(terminal.rawLeases))
	}
}

func TestTerminalRawLeaseRestoresNestedEntriesLIFO(t *testing.T) {
	var events []string
	cfgA := &Config{
		FuncMakeRaw: func() error {
			events = append(events, "enter-a")
			return nil
		},
		FuncExitRaw: func() error {
			events = append(events, "exit-a")
			return nil
		},
	}
	cfgB := &Config{
		FuncMakeRaw: func() error {
			events = append(events, "enter-b")
			return nil
		},
		FuncExitRaw: func() error {
			events = append(events, "exit-b")
			return nil
		},
	}
	terminal := &Terminal{cfg: cfgA}

	if err := terminal.EnterRawMode(); err != nil {
		t.Fatal(err)
	}
	terminal.m.Lock()
	terminal.cfg = cfgB
	terminal.m.Unlock()
	if err := terminal.EnterRawMode(); err != nil {
		t.Fatal(err)
	}

	if err := terminal.ExitRawMode(); err != nil {
		t.Fatal(err)
	}
	if err := terminal.ExitRawMode(); err != nil {
		t.Fatal(err)
	}

	want := []string{"enter-a", "enter-b", "exit-b", "exit-a"}
	if got := strings.Join(events, ","); got != strings.Join(want, ",") {
		t.Fatalf("events = %v, want %v", events, want)
	}
}

func TestTerminalExitRawWithoutLeaseUsesCurrentConfig(t *testing.T) {
	called := false
	cfg := &Config{FuncExitRaw: func() error {
		called = true
		return nil
	}}
	terminal := &Terminal{cfg: cfg}

	if err := terminal.ExitRawMode(); err != nil {
		t.Fatal(err)
	}
	if !called {
		t.Fatal("process-exit style ExitRawMode did not call current config exit")
	}
}

func BenchmarkTerminalRawLeasePair(b *testing.B) {
	terminal := &Terminal{cfg: &Config{
		FuncMakeRaw: func() error { return nil },
		FuncExitRaw: func() error { return nil },
	}}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := terminal.EnterRawMode(); err != nil {
			b.Fatal(err)
		}
		if err := terminal.ExitRawMode(); err != nil {
			b.Fatal(err)
		}
	}
}
