package dishwasher

import (
	"errors"
	"testing"
	"time"

	"home-go/internal/domain/pricing"
	"home-go/internal/domain/scheduler"
	"home-go/internal/mocks"
	"home-go/internal/tech/homeassistant/entities"

	"go.uber.org/mock/gomock"
	ga "saml.dev/gome-assistant"
)

type scheduleRecorder struct {
	saved      *PendingSchedule
	clears     int
	clearError error
}

func (s *scheduleRecorder) SaveSchedule(p *PendingSchedule) error    { s.saved = p; return nil }
func (*scheduleRecorder) RestoreSchedule() (*PendingSchedule, error) { return nil, nil }
func (s *scheduleRecorder) ClearSchedule() error                     { s.clears++; return s.clearError }
func (*scheduleRecorder) IsScheduleCancelled() (bool, error)         { return false, nil }

type controllerRecorder struct {
	initialized, started int
	startError           error
}

func (c *controllerRecorder) InitializeModeForScheduled(string) error { c.initialized++; return nil }
func (c *controllerRecorder) StartDishwasher() error                  { c.started++; return c.startError }

func TestScheduleRequestWaitsForCheaperPublishedPrices(t *testing.T) {
	for _, mode := range []Mode{ModeAuto, ModeAutoQuick} {
		for _, negative := range []bool{false, true} {
			t.Run(string(mode)+map[bool]string{false: "/positive", true: "/negative"}[negative], func(t *testing.T) {
				ctrl := gomock.NewController(t)
				state := mocks.NewMockState(ctrl)
				base := time.Now().Truncate(15 * time.Minute)
				cheapStart := base.Add(4 * time.Hour)
				var raw []any
				for i := 0; i < 96; i++ {
					price := 0.4
					if negative {
						price = -0.4
					}
					if i >= 16 {
						price -= 0.004
					}
					raw = append(raw, map[string]any{
						"from":  base.Add(time.Duration(i) * 15 * time.Minute).Format(time.RFC3339),
						"till":  base.Add(time.Duration(i+1) * 15 * time.Minute).Format(time.RFC3339),
						"price": price,
					})
				}
				state.EXPECT().Get(entities.Sensor.FrankEnergiePricesCurrentElectricityPriceAllIn).
					Return(ga.EntityState{Attributes: map[string]any{"prices": raw}}, nil)
				d := NewTestDishwasher(&scheduleRecorder{})
				store := &scheduleRecorder{}
				device := &controllerRecorder{}
				d.stateManager = store
				d.controller = device
				d.priceService = pricing.NewService(state)
				d.handleScheduleRequest(nil, nil, scheduler.ScheduleRequest{Device: "dishwasher", Mode: string(mode), MaxDelayHours: 12})
				if device.started != 0 || device.initialized != 1 {
					t.Fatalf("controller calls: starts=%d, scheduled=%d", device.started, device.initialized)
				}
				if store.saved == nil {
					t.Fatal("cheaper later cycle was not saved")
				}
				if !store.saved.StartTime.Equal(cheapStart) {
					t.Fatalf("start=%s, want %s", store.saved.StartTime, cheapStart)
				}
				if store.saved.Result.EstimatedCost >= store.saved.Result.CurrentCost {
					t.Fatal("selected cycle does not save money")
				}
				if store.saved.Result.EndTime.After(base.Add(12 * time.Hour)) {
					t.Fatal("cycle exceeds selected finish limit")
				}
			})
		}
	}
}

func TestFailedNoPriceStartDoesNotAnnounceSuccess(t *testing.T) {
	ctrl := gomock.NewController(t)
	state := mocks.NewMockState(ctrl)
	state.EXPECT().Get(entities.Sensor.FrankEnergiePricesCurrentElectricityPriceAllIn).
		Return(ga.EntityState{}, errors.New("fixture has no prices"))
	d := NewTestDishwasher(&scheduleRecorder{})
	d.controller = &controllerRecorder{startError: errors.New("fixture socket failure")}
	d.priceService = pricing.NewService(state)
	notifier := NewTestNotificationService()
	d.SetNotificationSenderForTest(notifier)
	d.handleScheduleRequest(nil, nil, scheduler.ScheduleRequest{Device: "dishwasher", Mode: string(ModeAuto), MaxDelayHours: 12})
	if len(notifier.Events()) != 0 {
		t.Fatal("failed start announced success")
	}
}

func TestImmediateReplacementRetiresOldSchedule(t *testing.T) {
	for _, clearFails := range []bool{false, true} {
		t.Run(map[bool]string{false: "cleared", true: "clear_failure_blocks_replacement"}[clearFails], func(t *testing.T) {
			ctrl := gomock.NewController(t)
			state := mocks.NewMockState(ctrl)
			state.EXPECT().Get(entities.Sensor.FrankEnergiePricesCurrentElectricityPriceAllIn).
				Return(ga.EntityState{}, errors.New("fixture has no prices"))
			store := &scheduleRecorder{}
			if clearFails {
				store.clearError = errors.New("fixture cannot clear retained schedule")
			}
			d := NewTestDishwasher(store)
			device := &controllerRecorder{}
			d.controller = device
			d.priceService = pricing.NewService(state)
			previous := &PendingSchedule{Mode: ModeAuto, StartTime: time.Now().Add(-time.Minute)}
			d.pendingSchedule = previous
			d.handleScheduleRequest(nil, nil, scheduler.ScheduleRequest{Device: "dishwasher", Mode: string(ModeAuto), MaxDelayHours: 12})
			if store.clears != 1 {
				t.Fatalf("clear calls=%d, want 1", store.clears)
			}
			if clearFails {
				if device.started != 0 || d.pendingSchedule != previous {
					t.Fatal("failed clear must not silently replace the schedule")
				}
				return
			}
			if d.pendingSchedule != nil || device.started != 1 {
				t.Fatalf("pending=%v starts=%d", d.pendingSchedule, device.started)
			}
			d.checkPendingStart(nil, nil)
			if device.started != 1 {
				t.Fatal("old schedule caused a duplicate start")
			}
		})
	}
}
