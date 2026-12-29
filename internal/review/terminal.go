package review

import (
	"errors"
	"os"
	"os/signal"
	"syscall"

	"golang.org/x/term"
)

// ErrInterrupted is returned after Ctrl+C, Ctrl+D or a signal to stop.
var ErrInterrupted = errors.New("interrupted")

const (
	ctrlC     = 3
	ctrlD     = 4
	backspace = 8
	escape    = 27
	del       = 127
)

const (
	defaultWidth = 80
	readSize     = 64 // Bytes. A key sends a few, and typing ahead more
)

// Terminal reads single keys from a terminal.
type Terminal struct {
	in      *os.File
	signals chan os.Signal
	typed   []byte // Read, but not returned yet
}

// NewTerminal prepares reading from in. Until Close, signals to stop only end
// what Terminal waits for.
func NewTerminal(in *os.File) *Terminal {
	t := &Terminal{in: in, signals: make(chan os.Signal, 1)}
	signal.Notify(t.signals, os.Interrupt, syscall.SIGTERM)
	return t
}

// Close gives signals their normal effect again.
func (t *Terminal) Close() { signal.Stop(t.signals) }

// ReadKey waits for a key. Keys that send several bytes, such as arrows, are
// skipped. The terminal is in raw mode only while it waits.
func (t *Terminal) ReadKey() (byte, error) {
	for len(t.typed) == 0 {
		typed, err := t.read()
		if err != nil {
			return 0, err
		}
		t.typed = withoutSequences(typed)
	}
	key := t.typed[0]
	t.typed = t.typed[1:]
	if key == ctrlC || key == ctrlD {
		return 0, ErrInterrupted
	}
	return key, nil
}

// withoutSequences removes what arrows, function keys and Alt send: an escape
// character with more after it.
func withoutSequences(typed []byte) []byte {
	if len(typed) == 1 {
		return typed // The Esc key itself
	}
	var keys []byte
	for i := 0; i < len(typed); i++ {
		if typed[i] != escape {
			keys = append(keys, typed[i])
			continue
		}
		i++
		if i < len(typed) && (typed[i] == '[' || typed[i] == 'O') {
			for i++; i < len(typed) && (typed[i] < '@' || typed[i] > '~'); {
				i++
			}
		}
	}
	return keys
}

func (t *Terminal) read() ([]byte, error) {
	state, err := term.MakeRaw(int(t.in.Fd()))
	if err != nil {
		return nil, err
	}
	defer term.Restore(int(t.in.Fd()), state)

	buffer := make([]byte, readSize)
	var n int
	if waitErr := t.Wait(func() { n, err = t.in.Read(buffer) }); waitErr != nil {
		return nil, waitErr
	}
	if err != nil || n == 0 {
		return nil, ErrInterrupted // The terminal is gone
	}
	return buffer[:n], nil
}

// Wait runs work, and returns ErrInterrupted without waiting for its end if a
// signal to stop comes first.
func (t *Terminal) Wait(work func()) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		work()
	}()
	select {
	case <-done:
		return nil
	case <-t.signals:
		return ErrInterrupted
	}
}

// Lend runs a program that uses the terminal itself. Ctrl+C is for the program.
func (t *Terminal) Lend(program func() error) error {
	err := program()
	select {
	case s := <-t.signals:
		if s != os.Interrupt {
			return ErrInterrupted
		}
	default:
	}
	return err
}

// widthOf returns the columns of the terminal that f is.
func widthOf(f *os.File) int {
	if width, _, err := term.GetSize(int(f.Fd())); err == nil && width > 0 {
		return width
	}
	return defaultWidth
}
