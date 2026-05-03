package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"log/slog"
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

var restateIngress = envOrDefault("RESTATE_INGRESS", "http://localhost:8080")

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// POST /workflows
// Body: WorkflowInput JSON
// Response 202: {"workflow_id": "..."}
//
// Starts the workflow non-blocking via Restate ingress.
// Uses "Prefer: respond-async" so Restate returns immediately instead of
// holding the connection until the workflow completes (which could take minutes).
// Equivalent of client.ExecuteWorkflow in temporal_basics, minus the blocking Get.
func startWorkflow(w http.ResponseWriter, r *http.Request) {
	var input workflow.WorkflowInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}

	workflowID := input.InstanceID
	if workflowID == "" {
		workflowID = input.Workflow.ID + "-" + uuid.New().String()
	}

	body, err := json.Marshal(input)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "marshal error: "+err.Error())
		return
	}

	url := fmt.Sprintf("%s/EmailWorkflow/%s/Run/send", restateIngress, workflowID)
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	req.Header.Set("Content-Type", "application/json")
	// respond-async: Restate returns 202 immediately; workflow runs in background.
	req.Header.Set("Prefer", "respond-async")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reach Restate: "+err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Restate error (%d): %s", resp.StatusCode, raw))
		return
	}

	slog.Info("workflow started", "workflow_id", workflowID)
	writeJSON(w, http.StatusAccepted, map[string]string{"workflow_id": workflowID})
}

// GET /workflows/{id}
// Response 200: {"workflow_id":"...","status":"running"|"completed"|"failed","result":"..."}
//
// Polls the Restate built-in output endpoint for the workflow result.
// Restate paths:
//
//	/restate/workflow/EmailWorkflow/{id}/output  — non-blocking peek (470 = still running)
//	/restate/workflow/EmailWorkflow/{id}/attach  — blocking wait (use from trigger CLI)
func getWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing workflow id")
		return
	}

	url := fmt.Sprintf("%s/restate/workflow/EmailWorkflow/%s/output", restateIngress, id)
	resp, err := http.Get(url) //nolint:noctx
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reach Restate: "+err.Error())
		return
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)

	switch resp.StatusCode {
	case http.StatusOK:
		// Workflow completed — Restate returns the JSON-encoded result string.
		var result string
		if err := json.Unmarshal(raw, &result); err != nil {
			result = string(raw)
		}
		writeJSON(w, http.StatusOK, map[string]string{
			"workflow_id": id,
			"status":      "completed",
			"result":      result,
		})
	case 470: // Restate "Not Yet Ready" — invocation still in progress
		writeJSON(w, http.StatusOK, map[string]string{
			"workflow_id": id,
			"status":      "running",
		})
	default:
		writeJSON(w, http.StatusOK, map[string]string{
			"workflow_id": id,
			"status":      "failed",
			"detail":      string(raw),
		})
	}
}

// POST /workflows/{id}/signal
// Body: {"payload": "..."}
// Response 200: {"ok": true}
//
// Resolves the workflow promise by calling the SignalEmailOpen shared handler.
// Equivalent of client.SignalWorkflow in temporal_basics.
func signalWorkflow(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing workflow id")
		return
	}

	var req struct {
		Payload string `json:"payload"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	if req.Payload == "" {
		req.Payload = "user clicked the link"
	}

	body, _ := json.Marshal(req.Payload)
	url := fmt.Sprintf("%s/EmailWorkflow/%s/SignalEmailOpen", restateIngress, id)

	resp, err := http.Post(url, "application/json", bytes.NewReader(body)) //nolint:noctx
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to reach Restate: "+err.Error())
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		raw, _ := io.ReadAll(resp.Body)
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("Restate error (%d): %s", resp.StatusCode, raw))
		return
	}

	slog.Info("signal sent", "workflow_id", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /workflows", startWorkflow)
	mux.HandleFunc("GET /workflows/{id}", getWorkflow)
	mux.HandleFunc("POST /workflows/{id}/signal", signalWorkflow)

	log.Println("API server listening on :8081")
	if err := http.ListenAndServe(":8081", mux); err != nil {
		log.Fatalln(err)
	}
}
