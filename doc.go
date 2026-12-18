// Package agenda is the Go client of the booking API of Agenda, the
// planning tool of the Savage Software Toolbox: a team's services with who
// does them, the free times, booking, and the customer's own appointment
// (moving and cancelling it) by the code of its link.
//
// A site's or app's server talks to Agenda with the team's secret key:
//
//	client, err := agenda.New(os.Getenv("AGENDA_SECRET_KEY"))
//	services, err := client.Services(agenda.WithLanguage(ctx, "it"))
//
//	times, err := client.Times(ctx, agenda.TimesQuery{Service: services.Services[0].ID, Days: 7})
//	booked, err := client.Book(ctx, agenda.BookingInput{
//		Service: services.Services[0].ID, Person: times[0].Person, Start: times[0].Start,
//		Name: "Lara Mol", Email: "lara@example.com",
//	})
//	if agenda.IsTaken(err) { … } // someone was just before: Error.Next
//
//	moved, err := client.Move(ctx, booked.Code, times[1].Start)
//
// Errors of the API are *Error, with a Code to act on (CodeTaken with Next,
// CodeInvalid with Fields, CodeTooLate, …).
//
// Package agendatest is an Agenda in memory, to test a site without a
// network. The contract the client follows is openapi.json in this
// repository, the same as Agenda's own.
package agenda
