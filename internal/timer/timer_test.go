package timer

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAddDelay_Fires(t *testing.T) {
	m := New()
	var fired int32
	m.AddDelay(10*time.Millisecond, func(name string) {
		atomic.StoreInt32(&fired, 1)
	})
	time.Sleep(50 * time.Millisecond)
	if atomic.LoadInt32(&fired) != 1 {
		t.Error("delay did not fire")
	}
}

func TestAddTimer_Fires(t *testing.T) {
	m := New()
	var count int32
	m.AddTimer("test", 20*time.Millisecond, func(name string) {
		atomic.AddInt32(&count, 1)
	})
	time.Sleep(70 * time.Millisecond)
	m.RemoveTimer("test")
	c := atomic.LoadInt32(&count)
	if c < 2 {
		t.Errorf("expected at least 2 fires, got %d", c)
	}
}

func TestAddTimer_PassesName(t *testing.T) {
	m := New()
	var got string
	var mu sync.Mutex
	m.AddTimer("mytimer", 10*time.Millisecond, func(name string) {
		mu.Lock()
		got = name
		mu.Unlock()
	})
	time.Sleep(30 * time.Millisecond)
	m.RemoveTimer("mytimer")
	mu.Lock()
	defer mu.Unlock()
	if got != "mytimer" {
		t.Errorf("expected name=mytimer, got %q", got)
	}
}

func TestAddTimer_ReplacesExisting(t *testing.T) {
	m := New()
	var oldFires, newFires int32

	m.AddTimer("t", 10*time.Millisecond, func(name string) {
		atomic.AddInt32(&oldFires, 1)
	})
	time.Sleep(15 * time.Millisecond)

	// Replace with new timer
	m.AddTimer("t", 10*time.Millisecond, func(name string) {
		atomic.AddInt32(&newFires, 1)
	})
	oldCount := atomic.LoadInt32(&oldFires)
	time.Sleep(30 * time.Millisecond)
	m.RemoveTimer("t")

	// old timer should not fire after replacement
	if atomic.LoadInt32(&oldFires) > oldCount+1 {
		t.Errorf("old timer should have stopped firing after replacement")
	}
	if atomic.LoadInt32(&newFires) == 0 {
		t.Error("new timer should have fired at least once")
	}
}

func TestRemoveTimer_Stops(t *testing.T) {
	m := New()
	var count int32
	m.AddTimer("t", 10*time.Millisecond, func(name string) {
		atomic.AddInt32(&count, 1)
	})
	time.Sleep(25 * time.Millisecond)
	m.RemoveTimer("t")
	snapshot := atomic.LoadInt32(&count)
	time.Sleep(30 * time.Millisecond)
	if atomic.LoadInt32(&count) > snapshot+1 {
		t.Error("timer should have stopped firing after RemoveTimer")
	}
}

func TestRemoveTimer_Idempotent(t *testing.T) {
	m := New()
	m.RemoveTimer("nonexistent") // should not panic
}

func TestStopAll_StopsAllTimers(t *testing.T) {
	m := New()
	var count1, count2 int32
	m.AddTimer("t1", 10*time.Millisecond, func(name string) { atomic.AddInt32(&count1, 1) })
	m.AddTimer("t2", 10*time.Millisecond, func(name string) { atomic.AddInt32(&count2, 1) })
	time.Sleep(25 * time.Millisecond)
	m.StopAll()
	snap1, snap2 := atomic.LoadInt32(&count1), atomic.LoadInt32(&count2)
	time.Sleep(30 * time.Millisecond)
	if atomic.LoadInt32(&count1) > snap1+1 || atomic.LoadInt32(&count2) > snap2+1 {
		t.Error("timers should have stopped after StopAll")
	}
}

func TestStopAll_Empty(t *testing.T) {
	m := New()
	m.StopAll() // should not panic
}
