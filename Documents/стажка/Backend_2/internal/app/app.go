package app

import (
	"context"
	"fmt"
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"Backend_2/internal/api/address"
	"Backend_2/internal/api/user"
	"Backend_2/internal/infra/postgres"
	"Backend_2/internal/infra/postgres/sqlc"
)

type App struct {
	echo *echo.Echo
	addr string
}

func New(ctx context.Context, addr, pgDSN string) (*App, func(), error) {
	pool, err := postgres.NewPool(ctx, pgDSN)
	if err != nil {
		return nil, nil, err
	}
	queries := sqlc.New(pool)

	e := echo.New()
	e.HideBanner = true
	e.Use(middleware.Logger())
	e.Use(middleware.Recover())
	e.Use(middleware.CORS())

	e.File("/", "web/index.html")

	e.GET("/health", func(c echo.Context) error {
		return c.JSON(http.StatusOK, map[string]string{"status": "ok"})
	})

	userHandler := user.NewHandler(queries)
	userHandler.RegisterRoutes(e.Group("/users"))

	addressHandler := address.NewHandler(pool, queries)
	addressHandler.RegisterRoutes(e.Group("/addresses"))

	cleanup := func() {
		pool.Close()
	}

	return &App{echo: e, addr: addr}, cleanup, nil
}

func (a *App) Run() error {
	if err := a.echo.Start(a.addr); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("server error: %w", err)
	}
	return nil
}
