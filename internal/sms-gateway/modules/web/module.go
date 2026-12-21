package web

import (
	"github.com/capcom6/go-infra-fx/db"
	"github.com/go-core-fx/logger"
	"go.uber.org/fx"
)

func Module() fx.Option {
	return fx.Module(
		"web",
		logger.WithNamedLogger("web"),
		fx.Provide(
			NewRepository,
			NewService,
		),
	)
}

//nolint:gochecknoinits // framework-specific
func init() {
	db.RegisterMigration(Migrate)
}
