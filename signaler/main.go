package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
)

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// main sends a signal to a running workflow by resolving its "email-open" promise.
//
// Usage:
//
//	go run signaler/main.go <workflow-id> [payload]
//
// In Restate, a "signal" is just an HTTP POST to the shared handler:
//
//	POST /EmailWorkflow/{workflowId}/SignalEmailOpen
//
// This resolves the promise that Run is blocked on, unblocking WaitFirst.
// Equivalent of client.SignalWorkflow in temporal_basics.
func main() {
	if len(os.Args) < 2 {
		log.Fatalln("Usage: go run signaler/main.go <workflow-id> [payload]")
	}

	workflowID := os.Args[1]
	payload := "user clicked the link"
	if len(os.Args) >= 3 {
		payload = os.Args[2]
	}

	restateIngress := envOrDefault("RESTATE_INGRESS", "http://localhost:8080")
	url := fmt.Sprintf("%s/EmailWorkflow/%s/SignalEmailOpen", restateIngress, workflowID)

	// Restate expects JSON — a bare string must be JSON-encoded (with quotes).
	body, err := json.Marshal(payload)
	if err != nil {
		log.Fatalln("Failed to marshal payload:", err)
	}

	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		log.Fatalln("Failed to call Restate ingress:", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatalln("Failed to read response:", err)
	}

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		log.Fatalf("Signal failed (status %d): %s", resp.StatusCode, rawBody)
	}

	fmt.Printf("Signal sent to workflow %s\n", workflowID)
}
