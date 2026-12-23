package main

import (
	"context"
	"log"
	"os"

	"Backend_2/internal/app"
)

func main() {
	ctx := context.Background()

	pgDSN := os.Getenv("DATABASE_URL")
	if pgDSN == "" {
		pgDSN = "postgres://postgres:@localhost:5432/users?sslmode=disable"
	}

	application, cleanup, err := app.New(ctx, ":8080", pgDSN)
	if err != nil {
		log.Fatalf("failed to init app: %v", err)
	}
	defer cleanup()

	if err := application.Run(); err != nil {
		log.Fatalf("failed to run app: %v", err)
	}
}
