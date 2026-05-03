package main

import (
	"fmt"
	"strings"
	"time"

	restate "github.com/restatedev/sdk-go"

	"restate-email-flow/workflow"
)

// EmailWorkflow is the Restate workflow — equivalent of Temporal's GenericWorkflow.
// Each run is keyed by a unique workflow ID; Restate ensures Run executes exactly once.
type EmailWorkflow struct{}

// Run is the exclusive main handler. It interprets the step graph from WorkflowInput
// and executes each step durably.  Equivalent of Temporal's GenericWorkflow function.
//
// Restate replays this function from its journal on restart — all steps that already
// completed are skipped instantly; only the in-progress step re-executes.
func (w *EmailWorkflow) Run(ctx restate.WorkflowContext, input workflow.WorkflowInput) (string, error) {
	stepMap := buildStepMap(input.Workflow.Steps)
	current, err := findStartStep(input.Workflow.Steps)
	if err != nil {
		return "", err
	}

	contact := input.Data.Contact
	var results []string

	for {
		var stepResult string
		var nextID *int

		switch current.Type {

		case "wait":
			// restate.Sleep is a durable timer — survives service restarts,
			// no activity or goroutine needed. Identical to workflow.Sleep in Temporal.
			d, err := time.ParseDuration(current.WaitDuration)
			if err != nil {
				return "", fmt.Errorf("step %d wait: invalid wait_duration %q: %w", current.ID, current.WaitDuration, err)
			}
			if err := restate.Sleep(ctx, d); err != nil {
				return "", fmt.Errorf("step %d wait: %w", current.ID, err)
			}
			stepResult = fmt.Sprintf("waited for %s", d)
			nextID = current.To

		case "sendEmail":
			// Durable service call — equivalent of workflow.ExecuteActivity in Temporal.
			// Restate journals the result; on replay this line returns instantly.
			props := resolveProperties(current.Properties, contact)
			result, err := restate.Service[string](ctx, "EmailService", "Send").
				Request(SendEmailInput{
					To:      props["toEmail"],
					Subject: props["subject"],
					Body:    props["body"],
				})
			if err != nil {
				return "", fmt.Errorf("step %d sendEmail: %w", current.ID, err)
			}
			stepResult = result
			nextID = current.To

		case "waitForEvent":
			// Promise — equivalent of workflow.GetSignalChannel in Temporal.
			// SignalEmailOpen (the shared handler below) resolves this promise.
			// After races it against a timeout timer so the workflow never blocks forever.
			d, err := time.ParseDuration(current.Timeout)
			if err != nil {
				return "", fmt.Errorf("step %d waitForEvent: invalid timeout %q: %w", current.ID, current.Timeout, err)
			}

			promise := restate.Promise[string](ctx, current.EventType)
			timer := restate.After(ctx, d)

			winner, err := restate.WaitFirst(ctx, promise, timer)
			if err != nil {
				return "", fmt.Errorf("step %d waitForEvent: %w", current.ID, err)
			}

			switch winner {
			case promise:
				payload, err := promise.Result()
				if err != nil {
					return "", err
				}
				stepResult = fmt.Sprintf("received signal %s: %s", current.EventType, payload)
				nextID = current.OnEvent
			case timer:
				stepResult = fmt.Sprintf("timed out waiting for %s", current.EventType)
				nextID = current.OnTimeout
			}

		default:
			return "", fmt.Errorf("step %d: unknown type %q", current.ID, current.Type)
		}

		results = append(results, fmt.Sprintf("[step %d %s] %s", current.ID, current.Type, stepResult))

		if nextID == nil {
			break
		}
		next, ok := stepMap[*nextID]
		if !ok {
			return "", fmt.Errorf("step %d references unknown next step %d", current.ID, *nextID)
		}
		current = next
	}

	return strings.Join(results, "\n"), nil
}

// SignalEmailOpen is the shared handler — can be called while Run is blocked on the
// promise.  It resolves the "email-open" promise, unblocking WaitFirst in Run.
//
// Equivalent of sending a Temporal signal via client.SignalWorkflow.
// HTTP: POST /EmailWorkflow/{workflowId}/SignalEmailOpen
func (w *EmailWorkflow) SignalEmailOpen(ctx restate.WorkflowSharedContext, payload string) error {
	return restate.Promise[string](ctx, "email-open").Resolve(payload)
}

// ── helpers ───────────────────────────────────────────────────────────────────

func buildStepMap(steps []workflow.Step) map[int]workflow.Step {
	m := make(map[int]workflow.Step, len(steps))
	for _, s := range steps {
		m[s.ID] = s
	}
	return m
}

func findStartStep(steps []workflow.Step) (workflow.Step, error) {
	for _, s := range steps {
		if s.IsStartStep() {
			return s, nil
		}
	}
	return workflow.Step{}, fmt.Errorf("no start step found (no step with from: \"trigger\")")
}

func resolveTemplate(s string, c workflow.ContactInfo) string {
	s = strings.ReplaceAll(s, "{{contact.name}}", c.Name)
	s = strings.ReplaceAll(s, "{{contact.email}}", c.Email)
	s = strings.ReplaceAll(s, "{{contact.phone}}", c.Phone)
	return s
}

func resolveProperties(props map[string]string, c workflow.ContactInfo) map[string]string {
	resolved := make(map[string]string, len(props))
	for k, v := range props {
		resolved[k] = resolveTemplate(v, c)
	}
	return resolved
}
