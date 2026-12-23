package ports

import "moonagy/internal/domain/config"

type ConfigReader interface{ Get() config.Config }
type ConfigStore interface {
	ConfigReader
	Path() string
	OnChange(func(config.Config))
	UpdateFromAPI(config.Config) (config.Config, error)
	Update(fn func(*config.Config) (bool, error)) (config.Config, bool, error)
}
