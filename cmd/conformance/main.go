// Command conformance runs the scenario that the Go, JS and PHP clients
// of the booking API all run against the same Agenda, for the end-to-end
// test in toolbox-dev. It reads:
//
//	AGENDA_API    the API's base URL, such as http://localhost:7800/api/v1/booking
//	AGENDA_KEY    a secret key of the team (agenda_sk_…)
//	AGENDA_DAY    the day to book on, YYYY-MM-DD (at least the team's change hours ahead)
//	AGENDA_EMAIL  the customer's e-mail address
//
// It lists the services in Italian and takes the first with people, books
// that day's first free time, books it again (taken, with next times),
// reads the appointment, moves it to another free time of the same person,
// books with a wrong e-mail address in Italian (invalid), and cancels. It
// prints one JSON object on stdout; on anything unexpected it prints the
// error on stderr and exits with 1.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	agenda "github.com/savage-software-com/toolbox-agenda-go"
)

// result is what the scenario printed, the same for every client.
type result struct {
	Client  string `json:"client"`
	Service string `json:"service"`
	Booked  string `json:"booked"`
	Taken   bool   `json:"taken"`
	Next    int    `json:"next"`
	Current string `json:"current"`
	Moved   string `json:"moved"`
	Invalid string `json:"invalid"`
	Status  string `json:"status"`
}

func main() {
	if err := run(context.Background(), os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "conformance:", err)
		os.Exit(1)
	}
}

// run runs the scenario with the environment of getenv, and writes the
// result to out.
func run(ctx context.Context, getenv func(string) string, out io.Writer) error {
	day, email := getenv("AGENDA_DAY"), getenv("AGENDA_EMAIL")
	if getenv("AGENDA_API") == "" || day == "" || email == "" {
		return errors.New("AGENDA_API, AGENDA_KEY, AGENDA_DAY and AGENDA_EMAIL are needed")
	}

	client, err := agenda.New(getenv("AGENDA_KEY"), agenda.WithBaseURL(getenv("AGENDA_API")))
	if err != nil {
		return err
	}

	r, err := scenario(ctx, client, day, email)
	if err != nil {
		return err
	}

	return json.NewEncoder(out).Encode(r)
}

// scenario is the scenario, steps a to h.
func scenario(ctx context.Context, client *agenda.Client, day, email string) (*result, error) {
	italian := agenda.WithLanguage(ctx, "it")
	r := &result{Client: "go"}

	// a. The first service with people, in Italian.
	service, err := firstWithPeople(italian, client)
	if err != nil {
		return nil, err
	}

	r.Service = service.Name

	// b. That day's free times: at least two; the first.
	times, err := client.Times(ctx, agenda.TimesQuery{Service: service.ID, From: day, Days: 1})
	if err != nil {
		return nil, fmt.Errorf("times: %w", err)
	}

	if len(times) < 2 {
		return nil, fmt.Errorf("times: %d free times of %s on %s, 2 needed", len(times), service.ID, day)
	}

	in := agenda.BookingInput{
		Service: service.ID, Person: times[0].Person, Start: times[0].Start, Name: "Conformance go", Email: email,
	}

	// c. Book it.
	booked, err := client.Book(ctx, in)
	if err != nil {
		return nil, fmt.Errorf("book: %w", err)
	}

	r.Booked = booked.Appointment.Time

	// d. Book it again: taken, with the next free times.
	if r.Taken, r.Next, err = bookTaken(ctx, client, in); err != nil {
		return nil, err
	}

	// e. The appointment, by its code.
	current, err := client.Appointment(ctx, booked.Code)
	if err != nil {
		return nil, fmt.Errorf("appointment: %w", err)
	}

	r.Current = current.Time

	// f. Move it to another free time of the same person.
	if r.Moved, err = move(ctx, client, service.ID, day, booked); err != nil {
		return nil, err
	}

	// g. A wrong e-mail address, in Italian: invalid.
	wrong := in
	wrong.Email = "nope"

	_, err = client.Book(italian, wrong)

	var refused *agenda.Error

	switch {
	case err == nil:
		return nil, errors.New("book with e-mail nope: want invalid, it was booked")
	case !errors.As(err, &refused) || refused.Code != agenda.CodeInvalid:
		return nil, fmt.Errorf("book with e-mail nope: want invalid, got %w", err)
	}

	r.Invalid = refused.Message

	// h. Cancel it.
	cancelled, err := client.Cancel(ctx, booked.Code)
	if err != nil {
		return nil, fmt.Errorf("cancel: %w", err)
	}

	r.Status = cancelled.Status

	return r, nil
}

func firstWithPeople(ctx context.Context, client *agenda.Client) (*agenda.Service, error) {
	services, err := client.Services(ctx)
	if err != nil {
		return nil, fmt.Errorf("services: %w", err)
	}

	for i := range services.Services {
		if len(services.Services[i].People) > 0 {
			return &services.Services[i], nil
		}
	}

	return nil, errors.New("services: none with people")
}

// bookTaken books in again, which must be taken with next times.
func bookTaken(ctx context.Context, client *agenda.Client, in agenda.BookingInput) (bool, int, error) {
	_, err := client.Book(ctx, in)

	var taken *agenda.Error

	switch {
	case err == nil:
		return false, 0, errors.New("book again: want taken, it was booked twice")
	case !errors.As(err, &taken) || taken.Code != agenda.CodeTaken:
		return false, 0, fmt.Errorf("book again: want taken, got %w", err)
	}

	if len(taken.Next) == 0 {
		return false, 0, errors.New("book again: taken without next times")
	}

	return true, len(taken.Next), nil
}

// move moves booked to the first free time of day with the same person
// at another start, and is its clock time.
func move(ctx context.Context, client *agenda.Client, service, day string, booked *agenda.Booked) (string, error) {
	times, err := client.Times(ctx, agenda.TimesQuery{Service: service, From: day, Days: 1})
	if err != nil {
		return "", fmt.Errorf("times again: %w", err)
	}

	for _, t := range times {
		if t.Start.Equal(booked.Appointment.Start) || t.Person != booked.Appointment.Person {
			continue
		}

		moved, err := client.Move(ctx, booked.Code, t.Start)
		if err != nil {
			return "", fmt.Errorf("move: %w", err)
		}

		return moved.Time, nil
	}

	return "", errors.New("move: no other free time with the same person")
}
