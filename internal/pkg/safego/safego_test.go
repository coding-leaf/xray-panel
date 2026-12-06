package safego

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.String()
}

func (s *syncBuffer) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Len()
}

func captureLogs(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	orig := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() {
		slog.SetDefault(orig)
	})
	return buf
}

func TestRecover_NoPanic(t *testing.T) {
	buf := captureLogs(t)
	called := false

	func() {
		defer Recover("no-panic", func(any, []byte) {
			called = true
		})
	}()

	if called {
		t.Fatal("expected onPanic not to be called when no panic occurs")
	}
	if buf.Len() != 0 {
		t.Fatalf("expected no log output, got: %s", buf.String())
	}
}

func TestRecover_CatchesPanicAndLogs(t *testing.T) {
	buf := captureLogs(t)
	var gotVal any
	var gotStack []byte

	func() {
		defer Recover("worker-a", func(r any, stack []byte) {
			gotVal = r
			gotStack = stack
		})
		panic("boom")
	}()

	if gotVal != "boom" {
		t.Fatalf("expected recovered value %q, got %v", "boom", gotVal)
	}
	if len(gotStack) == 0 {
		t.Fatal("expected non-empty stack trace")
	}

	logged := buf.String()
	for _, want := range []string{"panic recovered", "component=worker-a", "panic=boom", "stack="} {
		if !strings.Contains(logged, want) {
			t.Fatalf("expected log to contain %q, got: %s", want, logged)
		}
	}
}

func TestGo_RecoversPanicInGoroutine(t *testing.T) {
	buf := captureLogs(t)
	done := make(chan struct{})

	Go("async-worker", func() {
		defer close(done)
		panic("async-boom")
	})

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for safego.Go goroutine")
	}

	// Wait briefly for defer Recover (outer defer) to finish logging after inner defer close(done).
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(buf.String(), "async-boom") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	logged := buf.String()
	if !strings.Contains(logged, "component=async-worker") || !strings.Contains(logged, "async-boom") {
		t.Fatalf("expected panic log from safego.Go, got: %s", logged)
	}
}

func TestGo_RunsNormalFn(t *testing.T) {
	var wg sync.WaitGroup
	wg.Add(1)
	ran := false
	Go("normal-worker", func() {
		defer wg.Done()
		ran = true
	})
	wg.Wait()
	if !ran {
		t.Fatal("expected fn to run")
	}
}

func TestRunErr_NormalAndError(t *testing.T) {
	if err := RunErr("ok-task", func() error { return nil }); err != nil {
		t.Fatalf("expected nil error, got %v", err)
	}

	sentinel := errors.New("expected error")
	err := RunErr("err-task", func() error { return sentinel })
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}

func TestRunErr_RecoversPanicAsError(t *testing.T) {
	buf := captureLogs(t)
	err := RunErr("panic-task", func() error {
		panic("kaboom")
	})
	if err == nil {
		t.Fatal("expected error when fn panics")
	}
	if !strings.Contains(err.Error(), "panic in panic-task: kaboom") {
		t.Fatalf("unexpected error string: %v", err)
	}
	if !strings.Contains(buf.String(), "component=panic-task") {
		t.Fatalf("expected panic log, got: %s", buf.String())
	}
}
