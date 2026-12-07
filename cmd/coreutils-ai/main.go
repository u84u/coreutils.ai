package main

import (
	"context"
	"log"

	"github.com/u84u/coreutils.ai/internal/app"
	"github.com/u84u/coreutils.ai/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	if err := app.Run(context.Background(), cfg); err != nil {
		log.Fatal(err)
	}
}
