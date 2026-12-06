package quiet

import (
	"reflect"
	"sync"
	"testing"
)

func TestQuietCountsWorkInFlight(t *testing.T) {
	var tr Tracker
	if !tr.Quiet() {
		t.Fatal("a new tracker is quiet")
	}
	send := tr.Begin(Send)
	w1 := tr.Begin(ProviderWrite)
	w2 := tr.Begin(ProviderWrite)
	if tr.Quiet() {
		t.Fatal("busy while work is in flight")
	}
	if got := tr.Busy(); !reflect.DeepEqual(got, []string{ProviderWrite, Send}) {
		t.Fatalf("Busy = %v", got)
	}
	send()
	send() // a second call is a no-op, it must not hide w1/w2
	w1()
	if tr.Quiet() {
		t.Fatal("one provider write is still in flight")
	}
	w2()
	if !tr.Quiet() || len(tr.Busy()) != 0 {
		t.Fatalf("quiet again after all finished, busy=%v", tr.Busy())
	}
}

func TestQuietConcurrent(t *testing.T) {
	var tr Tracker
	var wg sync.WaitGroup
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			done := tr.Begin(Send)
			done()
		}()
	}
	wg.Wait()
	if !tr.Quiet() {
		t.Fatal("not quiet after every piece of work finished")
	}
}
