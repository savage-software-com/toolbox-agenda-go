package agenda

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Services is the team and its services with who does them, in the
// language asked.
func (c *Client) Services(ctx context.Context) (*Services, error) {
	var out Services

	err := c.do(ctx, call{method: http.MethodGet, path: "/services"}, &out)

	return &out, err
}

// Times are the free times of a service, by start; a time may come once
// per person.
func (c *Client) Times(ctx context.Context, q TimesQuery) ([]Time, error) {
	query := url.Values{"service": {q.Service}}

	if q.Person != "" {
		query.Set("person", q.Person)
	}

	if q.From != "" {
		query.Set("from", q.From)
	}

	if q.Days > 0 {
		query.Set("days", strconv.Itoa(q.Days))
	}

	var out struct {
		Times []Time `json:"times"`
	}

	err := c.do(ctx, call{method: http.MethodGet, path: "/times", query: query}, &out)

	return out.Times, err
}

// Book books a free time; the customer gets a confirmation by mail with
// the link to move or cancel it. Someone who just booked the same time
// gives an Error with CodeTaken and the next free times (IsTaken); what is
// wrong with the input, CodeInvalid with Fields.
func (c *Client) Book(ctx context.Context, in BookingInput) (*Booked, error) {
	var out Booked

	err := c.do(ctx, call{method: http.MethodPost, path: "/appointments", body: in}, &out)

	return &out, err
}

// appointmentAnswer is the answer about the customer's own appointment.
type appointmentAnswer struct {
	Appointment Appointment `json:"appointment"`
}

// Appointment is the customer's own appointment, by the code of its link.
func (c *Client) Appointment(ctx context.Context, code string) (*Appointment, error) {
	var out appointmentAnswer

	err := c.do(ctx, call{method: http.MethodGet, path: currentPath, code: code}, &out)

	return &out.Appointment, err
}

// Move moves the customer's own appointment to another free time of the
// same person, until the team's hours before (CodeTooLate after). A time
// just booked gives CodeTaken with the next free times.
func (c *Client) Move(ctx context.Context, code string, start time.Time) (*Appointment, error) {
	var out appointmentAnswer

	body := struct {
		Start time.Time `json:"start"`
	}{start}

	err := c.do(ctx, call{method: http.MethodPut, path: currentPath, body: body, code: code}, &out)

	return &out.Appointment, err
}

// Cancel cancels the customer's own appointment, until the team's hours
// before; the time is free again.
func (c *Client) Cancel(ctx context.Context, code string) (*Appointment, error) {
	var out appointmentAnswer

	err := c.do(ctx, call{method: http.MethodDelete, path: currentPath, code: code}, &out)

	return &out.Appointment, err
}
