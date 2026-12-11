package dishwasher

import (
	"strings"
	"testing"
	"time"
)

func TestAnnounceImmediateStart(t *testing.T) {
	notifier := NewTestNotificationService()
	d := NewTestDishwasher(nil)
	d.SetNotificationSenderForTest(notifier)

	startTime := time.Date(2025, time.October, 12, 21, 0, 0, 0, time.UTC)

	d.announceImmediateStart(startTime)

	event, ok := notifier.LastEvent()
	if !ok {
		t.Fatal("expected immediate start announcement")
	}

	if event.Type != "started" {
		t.Fatalf("expected started notification, got %s", event.Type)
	}

	if got := event.Data["start_time"]; got != "21:00" {
		t.Fatalf("unexpected start time metadata: %v", got)
	}

	if got := event.Data["start_time_text"]; got != "9 PM" {
		t.Fatalf("unexpected speech time: %v", got)
	}

	if got := event.Data["savings_percent"]; got != float64(0) {
		t.Fatalf("unexpected savings metadata: %v", got)
	}

	if !strings.Contains(event.Message, "Dishwasher starts now") {
		t.Fatalf("unexpected message: %s", event.Message)
	}

	if strings.Contains(event.Message, "saving") {
		t.Fatalf("immediate start must not claim savings from a rejected delayed run: %s", event.Message)
	}
}
