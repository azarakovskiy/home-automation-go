package optimizer_test

import (
	"math"
	"testing"
	"time"

	"home-go/internal/domain/devices/dishwasher"
	"home-go/internal/domain/optimizer"
	"home-go/internal/domain/pricing"
)

func TestOptimizerCycleDishwasherProfiles(t *testing.T) {
	for _, mode := range []dishwasher.Mode{dishwasher.ModeAuto, dishwasher.ModeAutoQuick} {
		for _, uniform := range []bool{false, true} {
			name := string(mode)
			if uniform {
				name += "/uniform"
			}
			t.Run(name, func(t *testing.T) {
				profile, err := dishwasher.GetProfileForMode(mode)
				if err != nil {
					t.Fatal(err)
				}
				base := time.Now().Add(time.Hour).Truncate(15 * time.Minute)
				start := base.Add(14 * time.Minute)
				var slots []pricing.PriceSlot
				for i := 0; i < 32; i++ {
					price := 0.1
					if i == 0 || uniform {
						price = 0.3
					}
					slots = append(slots, pricing.PriceSlot{
						From: base.Add(time.Duration(i) * 15 * time.Minute),
						Till: base.Add(time.Duration(i+1) * 15 * time.Minute), Price: price,
					})
				}
				maxDelay := 0
				if uniform {
					maxDelay = 4
				}
				result, err := optimizer.NewOptimizer().Optimize(optimizer.OptimizationRequest{
					Profile: profile, PriceSlots: slots, MaxDelayHours: maxDelay, StartAfter: &start,
				})
				if err != nil {
					t.Fatal(err)
				}
				if !result.StartTime.Equal(start) || !result.EndTime.Equal(start.Add(profile.Duration)) {
					t.Fatalf("cycle = %s to %s; want immediate full cycle at %s", result.StartTime, result.EndTime, start)
				}
				if len(result.SlotAllocations) != len(profile.StageWeights) {
					t.Fatal("missing stages")
				}
				stageHours := profile.Duration.Hours() / float64(len(profile.StageWeights))
				var weighted, total float64
				cursor := start
				for i, allocation := range result.SlotAllocations {
					cost := 0.1 * profile.PowerKW * stageHours
					if uniform {
						cost = 0.3 * profile.PowerKW * stageHours
					} else if i == 0 {
						cost += (0.3 - 0.1) * profile.PowerKW / 60
					}
					if math.Abs(allocation.StageCost-cost) > 1e-10 {
						t.Errorf("stage %d cost = %.12f, want %.12f", i, allocation.StageCost, cost)
					}
					if allocation.StageIndex != i || allocation.Weight != profile.StageWeights[i] || len(allocation.Slots) == 0 {
						t.Fatalf("incorrect stage %d allocation: %+v", i, allocation)
					}
					for _, slot := range allocation.Slots {
						if !slot.From.Equal(cursor) || !slot.Till.After(slot.From) {
							t.Fatalf("stage %d has a gap, overlap, or empty allocation: %+v", i, slot)
						}
						cursor = slot.Till
					}
					weighted += cost * profile.StageWeights[i]
					total += cost
				}
				if !cursor.Equal(result.EndTime) || math.Abs(result.EstimatedCost-total) > 1e-10 || math.Abs(result.WeightedCost-weighted) > 1e-10 {
					t.Fatalf("inexact full-cycle allocation: %+v", result)
				}
			})
		}
	}
}
