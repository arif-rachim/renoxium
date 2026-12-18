package mcpserver

import (
	"fmt"
	"sync"
	"time"
)

// Tool calls per account: at most CallsPerWindow in any CallWindow. A chat
// makes a few calls per message and the heaviest test session seen made
// about 56 in 4 minutes, so only a runaway assistant reaches it. It keeps
// one account from tying up the server's browsers and disk for everyone.
var (
	CallsPerWindow = 300
	CallWindow     = 10 * time.Minute
)

var calls = &callLimiter{hits: map[string][]time.Time{}}

type callLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

// allow counts one call by user and, when the limit is reached, says how
// long until the oldest call in the window leaves it.
func (l *callLimiter) allow(user string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.hits[user][:0]
	for _, t := range l.hits[user] {
		if now.Sub(t) < CallWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) >= CallsPerWindow {
		l.hits[user] = kept
		return false, CallWindow - now.Sub(kept[0])
	}
	l.hits[user] = append(kept, now)
	if len(l.hits) > 10000 { // drop accounts idle for a whole window
		for u, ts := range l.hits {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) >= CallWindow {
				delete(l.hits, u)
			}
		}
	}
	return true, 0
}

func callLimitError(wait time.Duration) error {
	minutes := int(wait/time.Minute) + 1
	return fmt.Errorf("too many Renoxium tool calls from this account: at most %d every %d minutes. Nothing was changed by this call; try again in %d minute(s)",
		CallsPerWindow, int(CallWindow/time.Minute), minutes)
}
