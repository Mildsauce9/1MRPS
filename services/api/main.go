package api

import (
	"log/slog"
	"os"
)

func main() {
	//logger
	logger := slog.New(slog.NewTextHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg := config{
		addr: ":8080",
	}


	api := application{
		config: cfg,
	}

	if err := api.run(api.mount()); err != nil {
		slog.Error("server has failed to start, err: %s", err)
		os.Exit(1)
	}
}
