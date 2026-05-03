package main

import (
	"context"
	"log"
	"log/slog"
	"os"

	restate "github.com/restatedev/sdk-go"
	"github.com/restatedev/sdk-go/server"
)

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// main starts the Restate HTTP service.
//
// There is no "worker" in Restate — this server IS the handler.
// Restate calls INTO it over HTTP; the server does not poll anything.
// The registrar container tells Restate where to find this server via
// POST /deployments, after which Restate routes workflow calls here.
func main() {
	port := envOrDefault("PORT", "9080")

	srv := server.NewRestate().
		WithLogger(slog.Default().Handler(), false).
		Bind(restate.Reflect(&EmailWorkflow{})).  // workflow + signal handlers
		Bind(restate.Reflect(&EmailService{}))    // stateless activity handler

	log.Printf("service listening on :%s", port)
	if err := srv.Start(context.Background(), ":"+port); err != nil {
		log.Fatal(err)
	}
}
