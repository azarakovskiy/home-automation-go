package dishwasher

import (
	"testing"
	"time"

	"home-go/internal/domain/optimizer"
)

func TestShouldDelayStartUsesCheaperCycleWithoutPercentageCutoff(t *testing.T) {
	d := NewTestDishwasher(nil)
	tests := []struct {
		name                       string
		cost, currentCost, percent float64
		maxHours                   int
		delay                      time.Duration
		want                       bool
	}{
		{"small overnight saving", 0.99, 1, 1, 12, 4 * time.Hour, true},
		{"small short-window saving", 0.99, 1, 1, 3, 30 * time.Minute, true},
		{"negative prices still save money", -1.01, -1, 0, 12, 4 * time.Hour, true},
		{"equal cost starts now", 1, 1, 0, 12, 4 * time.Hour, false},
		{"higher cost starts now", 1.01, 1, -1, 12, 4 * time.Hour, false},
		{"no delay allowed", 0.99, 1, 1, 0, 4 * time.Hour, false},
		{"less than scheduler interval", 0.99, 1, 1, 12, 4 * time.Minute, false},
		{"one scheduler interval", 0.99, 1, 1, 12, 5 * time.Minute, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := &optimizer.OptimizationResult{
				EstimatedCost:  tt.cost,
				CurrentCost:    tt.currentCost,
				Savings:        tt.currentCost - tt.cost,
				SavingsPercent: tt.percent,
			}
			if got := d.shouldDelayStart(result, tt.maxHours, tt.delay); got != tt.want {
				t.Errorf("shouldDelayStart(saving=%g, percent=%g) = %v, want %v", result.Savings, result.SavingsPercent, got, tt.want)
			}
		})
	}
}
