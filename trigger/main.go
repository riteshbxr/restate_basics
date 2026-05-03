package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"

	"github.com/google/uuid"

	"restate-email-flow/workflow"
)

func envOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// main reads config.json, chooses a unique workflow ID, and POSTs to Restate ingress.
//
// In Restate the workflow ID is chosen by the CALLER (not assigned by the server),
// so we know the ID before the call — unlike Temporal where the run ID is returned.
//
// The POST blocks until the workflow completes and returns the result as JSON,
// equivalent of we.Get() in temporal_basics.
func main() {
	raw, err := os.ReadFile("config.json")
	if err != nil {
		log.Fatalln("Failed to read config.json:", err)
	}

	var input workflow.WorkflowInput
	if err = json.Unmarshal(raw, &input); err != nil {
		log.Fatalln("Failed to parse config.json:", err)
	}

	restateIngress := envOrDefault("RESTATE_INGRESS", "http://localhost:8080")
	workflowID := input.Workflow.ID + "-" + uuid.New().String()

	body, err := json.Marshal(input)
	if err != nil {
		log.Fatalln("Failed to marshal input:", err)
	}

	url := fmt.Sprintf("%s/EmailWorkflow/%s/Run", restateIngress, workflowID)
	fmt.Printf("Starting workflow: ID=%s\n", workflowID)

	// Blocking call — Restate holds the connection until Run returns.
	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		log.Fatalln("Failed to call Restate ingress:", err)
	}
	defer resp.Body.Close()

	rawBody, err := io.ReadAll(resp.Body)
	if err != nil {
		log.Fatalln("Failed to read response:", err)
	}

	if resp.StatusCode != http.StatusOK {
		log.Fatalf("Workflow failed (status %d): %s", resp.StatusCode, rawBody)
	}

	// Restate serialises the string return value as a JSON string — unmarshal it
	// to strip the outer quotes before printing.
	var result string
	if err := json.Unmarshal(rawBody, &result); err != nil {
		fmt.Println(string(rawBody))
	} else {
		fmt.Println("Result:")
		fmt.Println(result)
	}
}
