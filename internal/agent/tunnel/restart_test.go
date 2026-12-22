package tunnel

import (
	"context"
	"testing"
	"time"

	"github.com/hurried9326/mcui/internal/agent/config"
	"github.com/hurried9326/mcui/internal/agent/core"
)

func TestRestartSurvivesTunnelShutdown(t *testing.T) {
	c := NewClient("", &config.Config{}, core.NewManager())
	c.RequestRestart()
	<-c.restartCh // connectOnce observes the signal first.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := c.RunLoop(ctx); err != nil || ctx.Err() != nil {
		t.Fatalf("outer loop did not exit on restart: %v, context: %v", err, ctx.Err())
	}
	c.RequestRestart() // repeated requests must be safe
}
