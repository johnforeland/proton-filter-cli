package ui

import (
	"fmt"
	"os"
	"sync"
	"time"

	"golang.org/x/term"
)

// Spinner shows a message with a spinner on stderr while something runs.
// Nothing is shown when stderr isn't a terminal. The zero value is ready.
type Spinner struct {
	mu   sync.Mutex
	stop func()
}

// Start shows msg until Stop is called, or the next Start replaces it.
func (s *Spinner) Start(msg string) {
	s.Stop()
	if !term.IsTerminal(int(os.Stderr.Fd())) {
		return
	}
	done, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
		t := time.NewTicker(80 * time.Millisecond)
		defer t.Stop()
		for i := 0; ; i++ {
			fmt.Fprintf(os.Stderr, "\r\x1b[K\x1b[36m%s\x1b[0m %s", frames[i%len(frames)], msg)
			select {
			case <-done:
				fmt.Fprint(os.Stderr, "\r\x1b[K")
				return
			case <-t.C:
			}
		}
	}()
	s.mu.Lock()
	s.stop = func() { close(done); <-finished }
	s.mu.Unlock()
}

// Stop clears the spinner, if one is showing.
func (s *Spinner) Stop() {
	s.mu.Lock()
	stop := s.stop
	s.stop = nil
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}
