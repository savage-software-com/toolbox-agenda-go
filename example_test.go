package agenda_test

import (
	"context"
	"fmt"
	"time"

	agenda "github.com/savage-software-com/toolbox-agenda-go"
	"github.com/savage-software-com/toolbox-agenda-go/agendatest"
)

// A site shows the team's services, in the visitor's language.
func Example() {
	srv := agendatest.New() // on a site: agenda.New(os.Getenv("AGENDA_SECRET_KEY"))
	defer srv.Close()

	client := srv.Client()

	services, err := client.Services(agenda.WithLanguage(context.Background(), "en"))
	if err != nil {
		panic(err)
	}

	for _, s := range services.Services {
		fmt.Printf("%s, %d minutes, with %d\n", s.Name, s.Minutes, len(s.People))
	}

	// Output:
	// Haircut, 30 minutes, with 2
	// Colouring, 90 minutes, with 1
}

// A customer books a free time; someone who chose the same time a moment
// later gets the next free times.
func ExampleClient_Book() {
	srv := agendatest.New()
	defer srv.Close()

	srv.Now = func() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, agendatest.Amsterdam) }

	client := srv.Client()
	ctx := context.Background()

	times, err := client.Times(ctx, agenda.TimesQuery{Service: "cut", Person: "anna", From: "2026-12-19", Days: 1})
	if err != nil {
		panic(err)
	}

	in := agenda.BookingInput{
		Service: "cut", Person: times[0].Person, Start: times[0].Start, Name: "Lara Mol", Email: "lara@example.test",
	}

	booked, err := client.Book(ctx, in)
	if err != nil {
		panic(err)
	}

	fmt.Println(booked.Appointment.Day, booked.Appointment.Time, booked.Appointment.Label) // keep booked.Code for the customer

	in.Email = "someone@example.test"

	if _, err := client.Book(ctx, in); agenda.IsTaken(err) {
		for _, next := range err.(*agenda.Error).Next { //nolint:errorlint // IsTaken said it is one
			fmt.Println("free:", next.Time)
		}
	}

	// Output:
	// 2026-12-19 09:00 Anna
	// free: 09:30
	// free: 09:45
	// free: 10:00
}
