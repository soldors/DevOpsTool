//go:build !windows

package ocihook

import (
	"context"
	"errors"
	"time"

	"opstool/internal/adapters/tracer"
)

// Config is accepted by NewEngine on every platform.
type Config struct {
	PID            uint32
	AppName        string
	Host           string
	HookPath       string
	HookPath386    string
	InjectorPath   string
	SkipInject     bool
	ConnectTimeout time.Duration
	PollHold       time.Duration
	SlowMS         float64
	PipeName       string
	BootRegionName string
}

type Engine struct{}

func NewEngine(Config) *Engine { return &Engine{} }
func (e *Engine) Start(context.Context) error {
	return errors.New("本机 OCI Hook 追踪仅支持 Windows")
}
func (e *Engine) Stop(context.Context) error { return nil }
func (e *Engine) Poll(context.Context) ([]tracer.TraceEvent, error) {
	return nil, nil
}
func (e *Engine) Mode() tracer.Mode { return tracer.ModeLocalOCI }
func (e *Engine) Notice() string    { return "" }
func (e *Engine) Finished() bool    { return false }
