package application

import (
	"moonagy/internal/application/ports"
	"moonagy/internal/domain/config"
	"moonagy/internal/domain/router"
)

// PlanRequest keeps routing and execution on the same configuration snapshot.
func PlanRequest(source ports.ConfigReader, model, effort string, signals router.RequestSignals, guard *router.Guard) (config.Config, router.Plan, error) {
	cfg := source.Get()
	plan, err := router.Resolve(cfg, model, signals, guard)
	if err == nil && plan.Primary.EffortOverride == "" {
		plan.Primary.EffortOverride = effort
	}
	return cfg, plan, err
}
