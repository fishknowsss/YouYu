package main

import (
	"testing"
	"time"
)

func TestPowerEventsStayInOrder(t *testing.T) {
	hold := make(chan struct{})
	got := make(chan string, 8)
	q := powerEvents{handle: func(name string) {
		got <- name
		if name == "prepareSleep" {
			<-hold
		}
	}}
	q.push("prepareSleep")
	if <-got != "prepareSleep" {
		t.Fatal("missing suspend")
	}
	for _, name := range []string{"prepareSleep", "resumeNetwork", "resumeNetwork", "unlock"} {
		q.push(name)
	}
	select {
	case <-got:
		t.Fatal("resume ran before the pending traffic write")
	default:
	}
	close(hold)
	for _, want := range []string{"resumeNetwork", "unlock"} {
		select {
		case name := <-got:
			if want != name {
				t.Fatalf("got %s instead of %s", name, want)
			}
		case <-time.After(time.Second):
			t.Fatal("event was lost")
		}
	}
}
