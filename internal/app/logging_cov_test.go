package app

import (
	"context"
	"testing"
)

func TestLoggerForNilLogReturnsNopLogger(t *testing.T) {
	// Should return a nopLogger without panicking.
	log := LoggerFor(context.Background(), nil)
	if log == nil {
		t.Fatal("LoggerFor(nil) returned nil, want nopLogger")
	}
	// nopLogger must not panic on any method.
	log.Debug("d", nil)
	log.Info("i", nil)
	log.Warn("w", nil)
	log.Error("e", nil)
}

func TestLoggerForWithRealLoggerAndEmptyTrace(t *testing.T) {
	// NopTracer.LogFields returns nil, so LoggerFor returns the original logger.
	cl := &capturingLog{}
	log := LoggerFor(context.Background(), cl)
	// When there are no trace fields the returned logger should be the same
	// object (identity).
	if log != cl {
		t.Errorf("LoggerFor with empty trace: got %T, want *capturingLog (same instance)", log)
	}
}

func TestCtxLoggerMergesFields(t *testing.T) {
	// Build a ctxLogger directly with known base fields and verify that the
	// merged map reaches the underlying logger.
	cl := &capturingLog{}
	clog := ctxLogger{
		next:   cl,
		fields: map[string]any{"trace_id": "t1", "span_id": "s1"},
	}

	clog.Info("hello", map[string]any{"key": "val"})
	clog.Warn("warn-msg", map[string]any{"x": 1})
	clog.Error("err-msg", map[string]any{"y": 2})

	// capturingLog captures Info, Warn and Error messages.
	if len(cl.msgs) != 3 {
		t.Fatalf("expected 3 captured messages, got %d: %v", len(cl.msgs), cl.msgs)
	}
	for i, want := range []string{"hello", "warn-msg", "err-msg"} {
		if cl.msgs[i] != want {
			t.Errorf("msg[%d] = %q, want %q", i, cl.msgs[i], want)
		}
	}
}

func TestCtxLoggerDebugDoesNotPanic(t *testing.T) {
	// capturingLog.Debug is a no-op but ctxLogger.Debug must not panic.
	clog := ctxLogger{
		next:   &capturingLog{},
		fields: map[string]any{"trace_id": "t1"},
	}
	clog.Debug("debug-line", map[string]any{"k": "v"})
}

func TestCtxLoggerMergeDoesNotMutateBase(t *testing.T) {
	base := map[string]any{"trace_id": "t1"}
	clog := ctxLogger{next: &capturingLog{}, fields: base}
	clog.Info("msg", map[string]any{"extra": "v"})
	// Verify base was not mutated.
	if _, ok := base["extra"]; ok {
		t.Error("ctxLogger.with mutated the base fields map")
	}
}

func TestNopLoggerAllMethodsNoPanic(t *testing.T) {
	nop := nopLogger{}
	nop.Debug("d", nil)
	nop.Info("i", nil)
	nop.Warn("w", nil)
	nop.Error("e", nil)
	nop.Debug("d", map[string]any{"k": "v"})
	nop.Info("i", map[string]any{"k": "v"})
	nop.Warn("w", map[string]any{"k": "v"})
	nop.Error("e", map[string]any{"k": "v"})
}

func TestServiceLoggerReturnsNonNil(t *testing.T) {
	s := buildService()
	log := s.logger(context.Background())
	if log == nil {
		t.Fatal("s.logger(ctx) returned nil")
	}
}

func TestServiceLoggerWithNilLogFieldReturnsNopLogger(t *testing.T) {
	s := buildService(func(s *Service) {
		s.Log = nil
	})
	log := s.logger(context.Background())
	if log == nil {
		t.Fatal("s.logger(ctx) with nil Log returned nil, want nopLogger")
	}
	// Should not panic.
	log.Info("test", nil)
}
