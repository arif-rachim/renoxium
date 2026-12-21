package platform

import (
	"context"
	"log/slog"
	"time"
)

// StageIdle is how long a stage (an app's live or preview, with its parsed
// templates and two database pools) stays open after its last use. Before
// this, every stage ever opened stayed in memory until a restart.
const StageIdle = 30 * time.Minute

// OpenStages is how many app stages are open now.
func (p *Platform) OpenStages() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.stages)
}

// EvictIdleStages closes the stages that loadStage has not handed out for
// idle, except those with realtime subscribers. The next request opens the
// stage again. A request that got a stage holds it for seconds, far less than
// idle, so nothing still running uses a closed stage. It returns how many
// stages it closed.
func (p *Platform) EvictIdleStages(idle time.Duration) int {
	cutoff := time.Now().Add(-idle).Unix()
	var closing []*stage
	p.mu.Lock()
	for key, st := range p.stages {
		if st.used > cutoff || p.LiveSubscribers(st.app, st.name) > 0 {
			continue
		}
		delete(p.stages, key)
		closing = append(closing, st)
	}
	p.mu.Unlock()
	// Cleanup only reaches open stages, so expired sign-ins go now.
	ctx, now := context.Background(), time.Now().Unix()
	for _, st := range closing {
		st.admin.ExecContext(ctx, `DELETE FROM rx_sessions WHERE expires_at < ?`, now)
		st.admin.ExecContext(ctx, `DELETE FROM rx_email_tokens WHERE expires_at < ? OR used = 1`, now)
		st.admin.ExecContext(ctx, `DELETE FROM rx_phone_codes WHERE expires_at < ?`, now)
		cleanAuthCodes(ctx, st)
		st.db.Close()
		st.admin.Close()
	}
	return len(closing)
}

// RunStageEviction closes idle stages every few minutes until ctx ends.
func (p *Platform) RunStageEviction(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n := p.EvictIdleStages(StageIdle); n > 0 {
				slog.Info("closed idle app stages", "closed", n, "open", p.OpenStages())
			}
		}
	}
}
