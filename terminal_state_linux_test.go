//go:build linux
// +build linux

package readline

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"
)

func newTermiosPTY(tb testing.TB) *os.File {
	tb.Helper()

	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0)
	if err != nil {
		tb.Fatal(err)
	}
	masterFD := int(master.Fd())

	var unlock int32
	if _, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL, uintptr(masterFD), uintptr(syscall.TIOCSPTLCK),
		uintptr(unsafe.Pointer(&unlock)), 0, 0, 0,
	); errno != 0 {
		tb.Fatal(errno)
	}

	var ptyNumber uint32
	if _, _, errno := syscall.Syscall6(
		syscall.SYS_IOCTL, uintptr(masterFD), uintptr(syscall.TIOCGPTN),
		uintptr(unsafe.Pointer(&ptyNumber)), 0, 0, 0,
	); errno != 0 {
		tb.Fatal(errno)
	}

	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", ptyNumber), os.O_RDWR, 0)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		slave.Close()
		master.Close()
	})

	oldStdin, err := syscall.Dup(0)
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() {
		syscall.Dup2(oldStdin, 0)
		syscall.Close(oldStdin)
	})
	if _, _, errno := syscall.Syscall(syscall.SYS_DUP2, slave.Fd(), 0, 0); errno != 0 {
		tb.Fatal(errno)
	}
	return slave
}

func currentTermios(tb testing.TB) Termios {
	tb.Helper()
	state, err := getTermios(syscall.Stdin)
	if err != nil {
		tb.Fatal(err)
	}
	return *state
}

func setCurrentTermios(tb testing.TB, state Termios) {
	tb.Helper()
	if err := setTermios(syscall.Stdin, &state); err != nil {
		tb.Fatal(err)
	}
}

func TestRawModeStackPreservesResumeMomentEcho(t *testing.T) {
	newTermiosPTY(t)

	initial := currentTermios(t)
	rawMode := &RawMode{}

	if err := rawMode.Enter(); err != nil {
		t.Fatal(err)
	}
	if err := rawMode.Exit(); err != nil {
		t.Fatal(err)
	}
	if got := currentTermios(t); got != initial {
		t.Fatalf("sequential restore changed termios:\n got=%#x\nwant=%#x", got, initial)
	}

	resumeBeforeWake := initial
	resumeBeforeWake.Lflag ^= syscall.ECHO
	setCurrentTermios(t, resumeBeforeWake)

	if err := rawMode.Enter(); err != nil {
		t.Fatal(err)
	}
	if len(rawMode.stack) != 1 || rawMode.stack[0].termios != resumeBeforeWake {
		t.Fatal("resume entry did not capture the exact pre-wake termios")
	}

	if err := rawMode.Exit(); err != nil {
		t.Fatal(err)
	}
	if got := currentTermios(t); got != resumeBeforeWake {
		t.Fatalf("resume restore is not bit-identical to pre-wake state:\n got=%#x\nwant=%#x", got, resumeBeforeWake)
	}
}

func TestRawModeStackRestoresNestedEntriesLIFO(t *testing.T) {
	newTermiosPTY(t)
	base := currentTermios(t)
	rawMode := &RawMode{}

	if err := rawMode.Enter(); err != nil {
		t.Fatal(err)
	}
	outerRaw := currentTermios(t)

	if err := rawMode.Enter(); err != nil {
		t.Fatal(err)
	}
	if len(rawMode.stack) != 2 {
		t.Fatalf("stack depth = %d, want 2", len(rawMode.stack))
	}

	if err := rawMode.Exit(); err != nil {
		t.Fatal(err)
	}
	if got := currentTermios(t); got != outerRaw {
		t.Fatalf("inner exit restored %#x, want outer raw %#x", got, outerRaw)
	}

	if err := rawMode.Exit(); err != nil {
		t.Fatal(err)
	}
	if got := currentTermios(t); got != base {
		t.Fatalf("outer exit restored %#x, want base %#x", got, base)
	}
}

func TestTerminalConfigChangeExitUsesEnterLease(t *testing.T) {
	newTermiosPTY(t)
	base := currentTermios(t)

	rawA := &RawMode{}
	cfgA := &Config{FuncMakeRaw: rawA.Enter, FuncExitRaw: rawA.Exit}
	terminal := &Terminal{cfg: cfgA}

	if err := terminal.EnterRawMode(); err != nil {
		t.Fatal(err)
	}
	if got := currentTermios(t); got == base {
		t.Fatal("raw entry did not change terminal state")
	}

	rawB := &RawMode{}
	cfgB := &Config{FuncMakeRaw: rawB.Enter, FuncExitRaw: rawB.Exit}
	terminal.m.Lock()
	terminal.cfg = cfgB
	terminal.m.Unlock()

	if err := terminal.ExitRawMode(); err != nil {
		t.Fatal(err)
	}
	if got := currentTermios(t); got != base {
		t.Fatalf("config replacement exit did not restore entering snapshot:\n got=%#x\nwant=%#x", got, base)
	}
}

func TestTerminalSuspendResumeKeepsPreWakeTermios(t *testing.T) {
	newTermiosPTY(t)
	base := currentTermios(t)

	rawMode := &RawMode{}
	cfg := &Config{FuncMakeRaw: rawMode.Enter, FuncExitRaw: rawMode.Exit}
	terminal := &Terminal{cfg: cfg}

	if err := terminal.EnterRawMode(); err != nil {
		t.Fatal(err)
	}
	if err := terminal.ExitRawMode(); err != nil {
		t.Fatal(err)
	}

	preWake := base
	preWake.Lflag &^= syscall.ECHO
	setCurrentTermios(t, preWake)

	if err := terminal.EnterRawMode(); err != nil {
		t.Fatal(err)
	}
	if err := terminal.ExitRawMode(); err != nil {
		t.Fatal(err)
	}

	if got := currentTermios(t); got != preWake {
		t.Fatalf("suspend/resume final state differs from pre-wake:\n got=%#x\nwant=%#x", got, preWake)
	}
}

func BenchmarkRawModePTYPair(b *testing.B) {
	slave := newTermiosPTY(b)
	_ = slave
	rawMode := &RawMode{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := rawMode.Enter(); err != nil {
			b.Fatal(err)
		}
		if err := rawMode.Exit(); err != nil {
			b.Fatal(err)
		}
	}
}
