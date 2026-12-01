package guard

import (
	"sync"
	"testing"
)

func TestRecoverKeepsTheAppRunning(t *testing.T) {
	before := Panics()
	var wg sync.WaitGroup
	var got any
	cleaned := false
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer Recover("test", func(r any) { got = r })
		defer func() { cleaned = true }()
		var m map[string]int
		m["boom"] = 1 // panics: assignment to a nil map
	}()
	wg.Wait()
	if got == nil || !cleaned || Panics() != before+1 {
		t.Fatalf("recovered %v, cleaned %v, panics %d", got, cleaned, Panics()-before)
	}

	done := make(chan struct{})
	Go("test", func() {
		defer close(done)
		panic("second")
	})
	<-done
	// Without a panic nothing is counted or called.
	func() {
		defer Recover("quiet", func(any) { t.Error("called without a panic") })
	}()
}
