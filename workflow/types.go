package workflow

import "encoding/json"

type WorkflowInput struct {
	InstanceID string      `json:"instance_id"`
	Data       DataInput   `json:"data"`
	Workflow   WorkflowDef `json:"workflow"`
}

type DataInput struct {
	Contact ContactInfo `json:"contact"`
	Trigger TriggerInfo `json:"trigger"`
}

type ContactInfo struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

type TriggerInfo struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

// WorkflowDef — no task_queue; Restate routes by service name + workflow ID.
type WorkflowDef struct {
	ID    string `json:"id"`
	Steps []Step `json:"steps"`
}

// Step is one node in the workflow graph.
// From is json.RawMessage to accept both "trigger" (string) and an integer step ID.
// To, OnEvent, OnTimeout are *int so JSON null decodes to nil (terminal step).
type Step struct {
	ID           int               `json:"id"`
	Type         string            `json:"type"`
	From         json.RawMessage   `json:"from"`
	To           *int              `json:"to"`
	OnEvent      *int              `json:"on_event"`
	OnTimeout    *int              `json:"on_timeout"`
	EventType    string            `json:"event_type"`
	Timeout      string            `json:"timeout"`
	WaitDuration string            `json:"wait_duration"`
	Properties   map[string]string `json:"properties"`
}

func (s Step) IsStartStep() bool {
	return string(s.From) == `"trigger"`
}
