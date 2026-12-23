package scheduler

import "testing"

func TestTryTriggerCallsCallbackWhenRunning(t *testing.T) {
	calls := 0
	s := New(func() bool {
		calls++
		return calls == 1
	})
	s.mu.Lock()
	s.running = true
	s.mu.Unlock()

	s.tryTrigger()
	s.tryTrigger()
	if calls != 2 {
		t.Fatalf("回调次数 = %d, want 2", calls)
	}
	s.Stop()
	s.tryTrigger()
	if calls != 2 {
		t.Fatalf("停止后不应再回调，calls = %d", calls)
	}
}

func TestStartStopCanRestart(t *testing.T) {
	s := New(func() bool { return false })
	s.Start()
	if !s.IsRunning() {
		t.Fatal("Start 后应在运行")
	}
	s.Stop()
	if s.IsRunning() {
		t.Fatal("Stop 后不应运行")
	}
	s.Start()
	if !s.IsRunning() {
		t.Fatal("从停止状态再次 Start 后应在运行")
	}
	s.Stop()
}
