package optimizer

import (
	"math"
	"testing"
	"time"

	"home-go/internal/domain/pricing"
)

func cycleTestClock(t *testing.T, now time.Time) {
	t.Helper()
	original := nowFunc
	nowFunc = func() time.Time { return now }
	t.Cleanup(func() { nowFunc = original })
}

func cycleTestSlots(base time.Time, prices ...float64) []pricing.PriceSlot {
	slots := make([]pricing.PriceSlot, len(prices))
	for i, price := range prices {
		slots[i] = pricing.PriceSlot{
			From:  base.Add(time.Duration(i) * 15 * time.Minute),
			Till:  base.Add(time.Duration(i+1) * 15 * time.Minute),
			Price: price,
		}
	}
	return slots
}

func assertCycleCost(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.IsNaN(want) || math.IsInf(want, 0) || math.Abs(got-want) > 1e-10 {
		t.Errorf("%s = %.12f, want %.12f", name, got, want)
	}
}

func TestOptimizerCycleExactDuration(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	for _, minutes := range []int{70, 137} {
		for _, price := range []float64{0.3, -0.3} {
			name := (time.Duration(minutes) * time.Minute).String()
			if price < 0 {
				name += "/negative"
			}
			t.Run(name, func(t *testing.T) {
				cycleTestClock(t, base)
				prices := make([]float64, 16)
				for i := range prices {
					prices[i] = price
				}
				duration := time.Duration(minutes) * time.Minute
				result, err := NewOptimizer().Optimize(OptimizationRequest{
					Profile:    MockProfile{duration: duration, weights: []float64{1}, power: 2},
					PriceSlots: cycleTestSlots(base, prices...), MaxDelayHours: 0,
				})
				if err != nil {
					t.Fatal(err)
				}
				assertCycleCost(t, "estimated cost", result.EstimatedCost, price*2*duration.Hours())
				assertCycleCost(t, "current cost", result.CurrentCost, result.EstimatedCost)
				if !result.StartTime.Equal(base) || !result.EndTime.Equal(base.Add(duration)) {
					t.Fatalf("cycle = %s to %s", result.StartTime, result.EndTime)
				}
			})
		}
	}
}

func TestOptimizerCycleInsideSlot(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	for _, minutes := range []int{70, 137} {
		t.Run((time.Duration(minutes) * time.Minute).String(), func(t *testing.T) {
			now := base.Add(14 * time.Minute)
			cycleTestClock(t, now)
			prices := make([]float64, 16)
			for i := range prices {
				prices[i] = 0.9
			}
			prices[0] = 0.1
			duration := time.Duration(minutes) * time.Minute
			result, err := NewOptimizer().Optimize(OptimizationRequest{
				Profile:    MockProfile{duration: duration, weights: []float64{1}, power: 2},
				PriceSlots: cycleTestSlots(base, prices...), MaxDelayHours: 0,
			})
			if err != nil {
				t.Fatal(err)
			}
			want := 2 * (0.1 + 0.9*float64(minutes-1)) / 60
			assertCycleCost(t, "estimated cost", result.EstimatedCost, want)
			if !result.StartTime.Equal(now) || !result.EndTime.Equal(now.Add(duration)) {
				t.Fatalf("cycle = %s to %s", result.StartTime, result.EndTime)
			}
		})
	}
}

func TestOptimizerCycleExactSavings(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	for _, sign := range []float64{1, -1} {
		name := "positive"
		if sign < 0 {
			name = "negative"
		}
		t.Run(name, func(t *testing.T) {
			cycleTestClock(t, base.Add(14*time.Minute))
			prices := make([]float64, 16)
			for i := range prices {
				prices[i] = 0.1 * sign
			}
			prices[0] = prices[1] + 0.2
			result, err := NewOptimizer().Optimize(OptimizationRequest{
				Profile:    MockProfile{duration: 70 * time.Minute, weights: []float64{1}, power: 2},
				PriceSlots: cycleTestSlots(base, prices...), MaxDelayHours: 3,
			})
			if err != nil {
				t.Fatal(err)
			}
			current := 2 * (prices[0] + prices[1]*69) / 60
			estimated := 2 * prices[1] * 70 / 60
			assertCycleCost(t, "current cost", result.CurrentCost, current)
			assertCycleCost(t, "estimated cost", result.EstimatedCost, estimated)
			assertCycleCost(t, "savings", result.Savings, current-estimated)
			if !result.StartTime.Equal(base.Add(15 * time.Minute)) {
				t.Fatalf("start = %s, want first cheaper full cycle", result.StartTime)
			}
		})
	}
}

func TestOptimizerCycleStageOverlap(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base.Add(5*time.Minute))
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: 30 * time.Minute, weights: []float64{1, 3}, power: 1},
		PriceSlots: cycleTestSlots(base, 0.4, 0.1, 0.1), MaxDelayHours: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	first := (0.4*10 + 0.1*5) / 60
	second := 0.1 * 15 / 60
	assertCycleCost(t, "estimated cost", result.EstimatedCost, first+second)
	assertCycleCost(t, "weighted cost", result.WeightedCost, first+second*3)
	if len(result.SlotAllocations) != 2 {
		t.Fatal("missing stage allocations")
	}
	assertCycleCost(t, "first stage", result.SlotAllocations[0].StageCost, first)
	assertCycleCost(t, "second stage", result.SlotAllocations[1].StageCost, second)
}

func TestOptimizerCycleVariablePriceIntervals(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	durations := []time.Duration{5 * time.Minute, 20 * time.Minute, 25 * time.Minute, 10 * time.Minute}
	prices := []float64{0.6, 0.3, 0.1, 0.2}
	var slots []pricing.PriceSlot
	cursor := base
	var want float64
	for i, duration := range durations {
		slots = append(slots, pricing.PriceSlot{From: cursor, Till: cursor.Add(duration), Price: prices[i]})
		cursor = cursor.Add(duration)
		want += 2 * prices[i] * duration.Hours()
	}
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: time.Hour, weights: []float64{1}, power: 2},
		PriceSlots: slots, MaxDelayHours: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCycleCost(t, "estimated cost", result.EstimatedCost, want)
}

func TestOptimizerCycleRejectsGappedFutureCandidate(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	slots := cycleTestSlots(base, 0.4, 0.4)
	slots = append(slots,
		pricing.PriceSlot{From: base.Add(time.Hour), Till: base.Add(75 * time.Minute), Price: -0.9},
		pricing.PriceSlot{From: base.Add(90 * time.Minute), Till: base.Add(105 * time.Minute), Price: -0.9},
	)
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: 30 * time.Minute, weights: []float64{1}, power: 2},
		PriceSlots: slots, MaxDelayHours: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.StartTime.Equal(base) {
		t.Fatalf("selected incomplete future cycle at %s", result.StartTime)
	}
	assertCycleCost(t, "estimated cost", result.EstimatedCost, 0.4)
}

func TestOptimizerCycleRejectsIncompleteFutureTail(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	slots := cycleTestSlots(base, 0.3, 0.3, 0.3, 0.3, 0.3)
	slots = append(slots, pricing.PriceSlot{From: base.Add(75 * time.Minute), Till: base.Add(80 * time.Minute), Price: -0.9})
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: 70 * time.Minute, weights: []float64{1}, power: 2},
		PriceSlots: slots, MaxDelayHours: 3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.StartTime.Equal(base) {
		t.Fatalf("selected future cycle ending after the last published price: %+v", result)
	}
	assertCycleCost(t, "estimated cost", result.EstimatedCost, 0.3*2*70/60)
}

func TestOptimizerCycleMissingBaselineReturnsError(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name  string
		slots []pricing.PriceSlot
	}{
		{"expired", cycleTestSlots(base.Add(-30*time.Minute), 0.1, 0.1)},
		{"future only", cycleTestSlots(base.Add(time.Hour), 0.1, 0.1, 0.1, 0.1, 0.1)},
		{"incomplete current cycle", cycleTestSlots(base, 0.1, 0.1)},
		{"current gap with full future cycle", append(cycleTestSlots(base, 0.3), cycleTestSlots(base.Add(time.Hour), 0.1, 0.1, 0.1, 0.1, 0.1)...)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cycleTestClock(t, base)
			result, err := NewOptimizer().Optimize(OptimizationRequest{
				Profile:    MockProfile{duration: 70 * time.Minute, weights: []float64{1}, power: 2},
				PriceSlots: tt.slots, MaxDelayHours: 3,
			})
			if err == nil || result != nil {
				t.Fatalf("result = %+v, error = %v; want explicit missing-coverage error and no estimate", result, err)
			}
		})
	}
}

func TestOptimizerCycleHalfOpenPriceBoundary(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: 30 * time.Minute, weights: []float64{1}, power: 1},
		PriceSlots: cycleTestSlots(base.Add(-15*time.Minute), 0.01, 0.5, 0.5), MaxDelayHours: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertCycleCost(t, "estimated cost", result.EstimatedCost, 0.25)
}

func TestOptimizerCycleKeepsWeightedSelection(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: 30 * time.Minute, weights: []float64{4, 1}, power: 1},
		PriceSlots: cycleTestSlots(base, 0.1, 0.8, 0.4, 0.4), MaxDelayHours: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.StartTime.Equal(base) {
		t.Fatalf("start = %s; selection must still minimize weighted cost", result.StartTime)
	}
	assertCycleCost(t, "estimated cost", result.EstimatedCost, (0.1+0.8)/4)
	assertCycleCost(t, "weighted cost", result.WeightedCost, (0.1*4+0.8)/4)
}

func TestOptimizerCycleFinishDeadline(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: 70 * time.Minute, weights: []float64{1}, power: 2},
		PriceSlots: cycleTestSlots(base, 0.3, 0.3, 0.3, 0.3, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1), MaxDelayHours: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.StartTime.Equal(base.Add(45*time.Minute)) || result.EndTime.After(base.Add(2*time.Hour)) {
		t.Fatalf("cycle = %s to %s; deadline is %s", result.StartTime, result.EndTime, base.Add(2*time.Hour))
	}
}

func TestOptimizerCycleFinishesAtDeadline(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: time.Hour, weights: []float64{1}, power: 2},
		PriceSlots: cycleTestSlots(base, 0.3, 0.3, 0.3, 0.3, 0.1, 0.1, 0.1, 0.1), MaxDelayHours: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.StartTime.Equal(base.Add(time.Hour)) || !result.EndTime.Equal(base.Add(2*time.Hour)) {
		t.Fatalf("cycle ending exactly at the finish deadline was not selected: %+v", result)
	}
}

func TestOptimizerCycleShortDeadlineKeepsImmediateFallback(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	cycleTestClock(t, base)
	result, err := NewOptimizer().Optimize(OptimizationRequest{
		Profile:    MockProfile{duration: 70 * time.Minute, weights: []float64{1}, power: 2},
		PriceSlots: cycleTestSlots(base, 0.3, 0.3, 0.3, 0.3, 0.3, 0.1, 0.1, 0.1), MaxDelayHours: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.StartTime.Equal(base) || !result.EndTime.Equal(base.Add(70*time.Minute)) || result.Savings != 0 || result.SavingsPercent != 0 {
		t.Fatalf("expected fully costed immediate fallback: %+v", result)
	}
	assertCycleCost(t, "estimated cost", result.EstimatedCost, 0.3*2*70/60)
}

func TestOptimizerCycleInvalidInput(t *testing.T) {
	base := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	profile := MockProfile{duration: 15 * time.Minute, weights: []float64{1}, power: 2}
	tests := []struct {
		name    string
		profile DeviceProfile
		slots   []pricing.PriceSlot
	}{
		{"no slots", profile, nil},
		{"no profile", nil, cycleTestSlots(base, 0.1)},
		{"zero cycle duration", MockProfile{weights: []float64{1}, power: 2}, cycleTestSlots(base, 0.1)},
		{"no stage weights", MockProfile{duration: time.Minute, power: 2}, cycleTestSlots(base, 0.1)},
		{"empty interval", profile, []pricing.PriceSlot{{From: base, Till: base, Price: 0.1}}},
		{"reversed interval", profile, []pricing.PriceSlot{{From: base, Till: base.Add(-time.Minute), Price: 0.1}}},
		{"overlap", profile, append(cycleTestSlots(base, 0.1), cycleTestSlots(base.Add(10*time.Minute), 0.2)...)},
		{"unordered", profile, append(cycleTestSlots(base.Add(15*time.Minute), 0.1), cycleTestSlots(base, 0.2)...)},
		{"nan price", profile, cycleTestSlots(base, math.NaN())},
		{"infinite price", profile, cycleTestSlots(base, math.Inf(1))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cycleTestClock(t, base)
			result, err := NewOptimizer().Optimize(OptimizationRequest{Profile: tt.profile, PriceSlots: tt.slots, MaxDelayHours: 1})
			if err == nil || result != nil {
				t.Fatalf("expected invalid-input error: result=%+v error=%v", result, err)
			}
		})
	}
}
