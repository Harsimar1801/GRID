package config

import (
	"errors"
	"strconv"

	"grid.local/grid/internal/execution"
)

func readPower(get func(string) string) (execution.PowerPolicy, error) {
	var p execution.PowerPolicy
	p.PauseFile = get("GRID_WORKER_PAUSE_FILE")
	p.TrialDrainFile = get("GRID_TEST_LOW_BATTERY_FILE")
	for _, setting := range []struct {
		name  string
		value *bool
	}{
		{"GRID_CHARGING_ONLY", &p.ChargingOnly}, {"GRID_WORKER_PAUSED", &p.Paused},
	} {
		switch get(setting.name) {
		case "", "false":
		case "true":
			*setting.value = true
		default:
			return p, errors.New("invalid " + setting.name)
		}
	}
	for _, setting := range []struct {
		name  string
		value *uint32
	}{
		{"GRID_MIN_BATTERY_PERCENT", &p.MinPercent}, {"GRID_BATTERY_DRAIN_PERCENT", &p.DrainPercent},
	} {
		if raw := get(setting.name); raw != "" {
			n, err := strconv.ParseUint(raw, 10, 32)
			if err != nil || n > 100 {
				return p, errors.New("invalid " + setting.name)
			}
			*setting.value = uint32(n)
		}
	}
	if p.DrainPercent != 0 && p.DrainPercent < p.MinPercent {
		return p, errors.New("GRID_BATTERY_DRAIN_PERCENT must be at least GRID_MIN_BATTERY_PERCENT or zero")
	}
	return p, nil
}
