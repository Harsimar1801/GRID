package config

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"grid.local/grid/internal/scheduler"
)

func readScheduling(get func(string) string) (scheduler.Policy, error) {
	policy := scheduler.Defaults()
	if raw := get("GRID_ELASTIC_ENABLED"); raw != "" {
		if raw != "true" && raw != "false" {
			return policy, errors.New("invalid GRID_ELASTIC_ENABLED")
		}
		policy.Elastic.Enabled = raw == "true"
	}
	for key, field := range map[string]*int{"GRID_REBALANCE_MIN_PERCENT": &policy.Elastic.MinPercent, "GRID_OVERLOAD_CPU_PERCENT": &policy.Elastic.CPUPercent} {
		if raw := get(key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 100 {
				return policy, errors.New("invalid " + key)
			}
			*field = n
		}
	}
	if raw := get("GRID_REBALANCE_MIN_GAIN"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d < time.Millisecond || d > time.Hour {
			return policy, errors.New("invalid GRID_REBALANCE_MIN_GAIN")
		}
		policy.Elastic.MinGain = d
	}
	if strategy := get("GRID_SCHEDULER_STRATEGY"); strategy != "" {
		policy.Strategy = scheduler.Strategy(strategy)
	}
	for _, setting := range []struct {
		name  string
		value *time.Duration
	}{
		{"GRID_SCHEDULER_FAIR_WAIT", &policy.FairWait},
		{"GRID_SCHEDULER_POLL_WINDOW", &policy.PollWindow},
		{"GRID_SCHEDULER_TELEMETRY_TTL", &policy.TelemetryTTL},
		{"GRID_REBALANCE_COOLDOWN", &policy.Elastic.Cooldown},
	} {
		if raw := get(setting.name); raw != "" {
			duration, err := time.ParseDuration(raw)
			if err != nil || duration < time.Second || duration > time.Hour {
				return policy, errors.New("invalid " + setting.name)
			}
			*setting.value = duration
		}
	}
	if raw := get("GRID_SCHEDULER_WEIGHTS"); raw != "" {
		values := strings.Split(raw, ",")
		if len(values) != len(policy.Weights) {
			return policy, errors.New("GRID_SCHEDULER_WEIGHTS requires seven values")
		}
		for i, value := range values {
			weight, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			if err != nil {
				return policy, errors.New("invalid GRID_SCHEDULER_WEIGHTS")
			}
			policy.Weights[i] = weight
		}
	}
	if !policy.Valid() {
		return policy, errors.New("invalid scheduling strategy or weights")
	}
	return policy, nil
}
