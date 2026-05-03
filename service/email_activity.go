package main

import (
	"fmt"
	"time"

	restate "github.com/restatedev/sdk-go"
)

// SendEmailInput is the request type for the EmailService.Send handler.
// The workflow constructs this when making a durable service call.
type SendEmailInput struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// EmailService is a stateless Restate service — the equivalent of a Temporal activity.
// Restate calls it via HTTP; it does not poll anything.
type EmailService struct{}

// Send simulates sending an email with a 2-second delivery delay.
//
// The side-effectful work lives inside restate.Run so its result is journaled.
// On replay (after a crash), Restate skips the sleep and returns the stored
// result instantly — exactly like Temporal's activity result caching.
func (e *EmailService) Send(ctx restate.Context, input SendEmailInput) (string, error) {
	return restate.Run(ctx, func(ctx restate.RunContext) (string, error) {
		time.Sleep(2 * time.Second)
		return fmt.Sprintf("email sent to %s — subject: %q — body: %s",
			input.To, input.Subject, input.Body), nil
	})
}
