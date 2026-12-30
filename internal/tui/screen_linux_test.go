//go:build linux

package tui

import (
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/term"
)

// openPty returns both ends of a terminal of 100 columns by 30 lines
func openPty(t *testing.T) (keyboard, tty *os.File) {
	t.Helper()
	keyboard, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		t.Skipf("no terminal to open: %v", err)
	}
	t.Cleanup(func() { _ = keyboard.Close() })
	ioctl := func(request uintptr, arg unsafe.Pointer) {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, keyboard.Fd(), request, uintptr(arg))
		require.Zero(t, errno)
	}
	var unlock, number int32
	ioctl(syscall.TIOCSPTLCK, unsafe.Pointer(&unlock))
	ioctl(syscall.TIOCGPTN, unsafe.Pointer(&number))
	size := [4]uint16{30, 100}
	ioctl(syscall.TIOCSWINSZ, unsafe.Pointer(&size))

	tty, err = os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|syscall.O_NOCTTY, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tty.Close() })
	return keyboard, tty
}

// rawApp notes whether the terminal was raw while it ran
type rawApp struct {
	countingApp
	tty    *os.File
	during *term.State
}

func (a *rawApp) Key(key string) bool {
	a.during, _ = term.GetState(int(a.tty.Fd()))
	return a.countingApp.Key(key)
}

// A terminal left raw echoes nothing and ignores ctrl+c: the shell the view
// was run from would be lost
func TestRun_LeavesTheTerminalAsItFoundIt(t *testing.T) {
	keyboard, tty := openPty(t)
	before, err := term.GetState(int(tty.Fd()))
	require.NoError(t, err)

	// Without a newline: only a raw terminal hands it over
	_, err = keyboard.WriteString("q")
	require.NoError(t, err)
	app := &rawApp{tty: tty}
	require.NoError(t, Run(app, tty, &strings.Builder{}))

	assert.Equal(t, []string{"q"}, app.keys)
	assert.NotEqual(t, before, app.during)
	after, err := term.GetState(int(tty.Fd()))
	require.NoError(t, err)
	assert.Equal(t, before, after)
	assert.Equal(t, []int{100, 30}, []int{app.width, app.height}, "the view fills the terminal")
}

func TestColorEnabledFor_OnATerminal(t *testing.T) {
	_, tty := openPty(t)
	t.Setenv("TERM", "xterm")
	t.Setenv("NO_COLOR", "")
	assert.False(t, ColorEnabledFor(tty))
	require.NoError(t, os.Unsetenv("NO_COLOR"))
	assert.True(t, ColorEnabledFor(tty))
	t.Setenv("TERM", "dumb")
	assert.False(t, ColorEnabledFor(tty))
}
