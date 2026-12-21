package platform

import (
	"slices"
	"sync"
)

// appLocks serialises changes to one app (apply, publish, rename, delete,
// demo rebuild) without making changes to other apps wait. It replaced one
// global lock: a slow migration of a big app held every other owner's
// apply_change.
type appLocks struct {
	mu sync.Mutex
	m  map[string]*appLock
}

type appLock struct {
	mu    sync.Mutex
	users int // holders and waiters; the entry goes when it reaches 0
}

// lock takes the locks of the named apps, in name order so two callers that
// name the same apps cannot deadlock, and returns the function that releases
// them.
func (l *appLocks) lock(apps ...string) (unlock func()) {
	names := slices.Clone(apps)
	slices.Sort(names)
	names = slices.Compact(names)
	l.mu.Lock()
	if l.m == nil {
		l.m = map[string]*appLock{}
	}
	held := make([]*appLock, len(names))
	for i, n := range names {
		e := l.m[n]
		if e == nil {
			e = &appLock{}
			l.m[n] = e
		}
		e.users++
		held[i] = e
	}
	l.mu.Unlock()
	for _, e := range held {
		e.mu.Lock()
	}
	return func() {
		for i := len(held) - 1; i >= 0; i-- {
			held[i].mu.Unlock()
		}
		l.mu.Lock()
		for i, n := range names {
			if held[i].users--; held[i].users == 0 {
				delete(l.m, n)
			}
		}
		l.mu.Unlock()
	}
}
