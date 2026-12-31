package service

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
	"github.com/zeromicro/go-zero/core/collection"
)

func TestProvideTimingWheelService_ReturnsError(t *testing.T) {
	original := newTimingWheel
	t.Cleanup(func() { newTimingWheel = original })

	newTimingWheel = func(_ time.Duration, _ int, _ collection.Execute) (*collection.TimingWheel, error) {
		return nil, errors.New("boom")
	}

	svc, err := ProvideTimingWheelService()
	if err == nil {
		t.Fatalf("期望返回 error，但得到 nil")
	}
	if svc != nil {
		t.Fatalf("期望返回 nil svc，但得到非空")
	}
}

func TestProvideTimingWheelService_Success(t *testing.T) {
	svc, err := ProvideTimingWheelService()
	if err != nil {
		t.Fatalf("期望 err 为 nil，但得到: %v", err)
	}
	if svc == nil {
		t.Fatalf("期望 svc 非空，但得到 nil")
	}
	svc.Stop()
}

type startupSettingRepoStub struct{}

func (startupSettingRepoStub) Get(context.Context, string) (*Setting, error) {
	return nil, ErrSettingNotFound
}
func (startupSettingRepoStub) GetValue(context.Context, string) (string, error) {
	return "", ErrSettingNotFound
}
func (startupSettingRepoStub) Set(context.Context, string, string) error { return nil }
func (startupSettingRepoStub) GetMultiple(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}
func (startupSettingRepoStub) SetMultiple(context.Context, map[string]string) error { return nil }
func (startupSettingRepoStub) GetAll(context.Context) (map[string]string, error) {
	return map[string]string{}, nil
}
func (startupSettingRepoStub) Delete(context.Context, string) error { return nil }

type wireTestSlogCapture struct {
	mu      *sync.Mutex
	records *[]slog.Record
}

func (h *wireTestSlogCapture) Enabled(context.Context, slog.Level) bool { return true }
func (h *wireTestSlogCapture) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	*h.records = append(*h.records, r.Clone())
	h.mu.Unlock()
	return nil
}
func (h *wireTestSlogCapture) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *wireTestSlogCapture) WithGroup(string) slog.Handler      { return h }

func TestProvideSettingService_LogsStartupChecksCompleted(t *testing.T) {
	mu := &sync.Mutex{}
	var records []slog.Record
	prevLogger := slog.Default()
	slog.SetDefault(slog.New(&wireTestSlogCapture{mu: mu, records: &records}))
	t.Cleanup(func() {
		slog.SetDefault(prevLogger)
	})

	svc := ProvideSettingService(nil, startupSettingRepoStub{}, nil, nil, &config.Config{})
	require.NotNil(t, svc)

	mu.Lock()
	defer mu.Unlock()
	var found bool
	var hasDuration bool
	for _, r := range records {
		if r.Message == "setting service startup checks completed" {
			found = r.Level == slog.LevelInfo
			r.Attrs(func(a slog.Attr) bool {
				if a.Key == "duration_ms" {
					hasDuration = true
				}
				return true
			})
		}
	}
	require.True(t, found, "expected INFO milestone log from ProvideSettingService")
	require.True(t, hasDuration, "expected duration_ms attr on milestone log")
}
