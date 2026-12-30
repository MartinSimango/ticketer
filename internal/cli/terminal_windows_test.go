//go:build unit

package cli

import (
	"os"
	"testing"
	"unsafe"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

// keyEvent is an INPUT_RECORD with a KEY_EVENT_RECORD.
type keyEvent struct {
	kind    uint16
	_       uint16
	down    int32
	repeat  uint16
	key     uint16
	scan    uint16
	char    uint16
	control uint32
}

func TestReadHidden(t *testing.T) {
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	if ok, _, _ := kernel.NewProc("AllocConsole").Call(); ok != 0 {
		defer func() { _, _, _ = kernel.NewProc("FreeConsole").Call() }()
	}
	console, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	require.NoError(t, err)
	defer func() { _ = console.Close() }()
	mode := func() (m uint32) {
		require.NoError(t, windows.GetConsoleMode(windows.Handle(console.Fd()), &m))
		return m
	}
	before := mode()

	var keys []keyEvent
	for _, c := range "s3cret\r" {
		e := keyEvent{kind: 1, down: 1, repeat: 1, char: uint16(c)}
		if c == '\r' {
			e.key = windows.VK_RETURN
		}
		keys = append(keys, e)
	}
	var written uint32
	ok, _, err := kernel.NewProc("WriteConsoleInputW").Call(console.Fd(), uintptr(unsafe.Pointer(&keys[0])), uintptr(len(keys)), uintptr(unsafe.Pointer(&written)))
	require.NotZero(t, ok, err)

	got, err := readHidden(console)
	require.NoError(t, err)
	assert.Equal(t, "s3cret", got)
	assert.Equal(t, before, mode())
}
