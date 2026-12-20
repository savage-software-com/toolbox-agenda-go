# toolbox-agenda-go

The Go client of the **booking API of Agenda**, the planning tool of the
Savage Software Toolbox. With it a site's or app's server shows a team's
services and who does them, lists the free times, and books an
appointment. It also gives the customer their own appointment: see it,
move it and cancel it, with the code of its link.

```sh
go get github.com/savage-software-com/toolbox-agenda-go
```

There is no other dependency than Go's standard library, from Go 1.24.
Clients for JavaScript and PHP follow the same contract (`openapi.json`):
toolbox-agenda-js and toolbox-agenda-php.

## Keys

A team makes its keys in Agenda (Afspraken › Op je eigen site). Agenda
shows a key once.

| Key | Begins with | Where | May |
| --- | --- | --- | --- |
| secret | `agenda_sk_` | on a server, never in a browser | everything |
| public | `agenda_pk_` | in a browser, only from the team's own sites | everything a customer does |

This client runs on a server, so give it the **secret key**, from the
environment, never from code. Agenda refuses a secret key that comes from
a browser; revoke such a key at once. With either key the API gives no one
else's appointments: a customer reaches only their own, by its code.

## Booking

```go
client, err := agenda.New(os.Getenv("AGENDA_SECRET_KEY"))

// The team and its services, with names in the visitor's language when the team has it
// (any language chosen at Account, such as da); Agenda's messages in nl, en or it.
services, err := client.Services(agenda.WithLanguage(ctx, "it"))
for _, s := range services.Services {
	fmt.Println(s.Name, s.Minutes, s.Price) // Price is nil without one
}

// The free times of a service, with anyone (or Person: one of s.People).
times, err := client.Times(ctx, agenda.TimesQuery{Service: "cut", From: "2027-01-11", Days: 7})

booked, err := client.Book(ctx, agenda.BookingInput{
	Service: "cut", Person: times[0].Person, Start: times[0].Start,
	Name: "Lara Mol", Email: "lara@example.com", Phone: "06 12345678",
})

var refused *agenda.Error
switch {
case agenda.IsTaken(err):
	errors.As(err, &refused)
	// Someone was just before: refused.Next holds the next free times.
case agenda.IsInvalid(err):
	errors.As(err, &refused)
	// refused.Fields says per field what is wrong, in the language asked.
}

// Give booked.Code to the customer (Agenda keeps only its hash). The
// customer gets a confirmation by mail with booked.Appointment.ManageURL.
```

## The customer's appointment

The code of the appointment goes in the header `Agenda-Booking`, never in
the URL; the client does that.

```go
mine, err := client.Appointment(ctx, code)

moved, err := client.Move(ctx, code, times[3].Start) // the same person
cancelled, err := client.Cancel(ctx, code)          // the time is free again
```

Moving and cancelling online end the team's `ChangeHours` before the
start (`mine.ChangeableUntil`); after that the API answers
`CodeTooLate`, with a message that says whom to call.

## Languages

The names of services come in any language of the team, such as `da`
(chosen at Account), otherwise in the team's main language. Agenda's own
messages come in Dutch, English or Italian: `nl`, `en` or `it`.
Ask per request with `agenda.WithLanguage(ctx, "en")`, or for every
request with the option `agenda.WithDefaultLanguage("en")`; otherwise
Agenda answers in the team's language. Days are `YYYY-MM-DD` and clock
times `HH:MM` in the team's time (Europe/Amsterdam); `Start` and `End` are
`time.Time`.

## Errors

Every refusal of the API is a `*agenda.Error`. It has the HTTP `Status`, a
`Code` to act on, and a `Message` for the person, in the language asked;
`Fields` with `CodeInvalid`, `Next` with `CodeTaken`, and `RetryAfter`
with `CodeTooMany`. The codes are constants (`agenda.CodeTaken`,
`agenda.CodeInvalid`, `agenda.CodeNotFound`, `agenda.CodeTooLate`,
`agenda.CodeCancelled`, `agenda.CodeOff`, …). `agenda.IsCode(err, code)`
checks one, and `IsTaken`, `IsInvalid`, `IsNotFound`, `IsTooLate`,
`IsCancelled` and `IsTooMany` the common ones.

## Testing a site

Package `agendatest` is an Agenda in memory: a hairdresser with two
services and two people, open every day from 9:00 to 17:00.

```go
srv := agendatest.New()
defer srv.Close()

client := srv.Client() // or agenda.New(agendatest.SecretKey, agenda.WithBaseURL(srv.BaseURL()))
times, _ := client.Times(ctx, agenda.TimesQuery{Service: "cut", Days: 1})
booked, _ := client.Book(ctx, agenda.BookingInput{Service: "cut", Person: times[0].Person, Start: times[0].Start, …})

srv.Change(func(s *agendatest.Server) { s.Off = true }) // the team takes no appointments
```

## The contract

`openapi.json` is the contract of the API (OpenAPI 3.1). It is the same
file as Agenda's own, and this client's tests check that:

- every type follows it, field for field, and every error code has a
  constant;
- every operation has a method;
- every request the client sends, and every answer of `agendatest`, holds
  to it.

Changes that would break a site come in `/api/v2`. Until the client
reaches v1.0.0, its own API may still change in a minor version.

## Conformance

`cmd/conformance` runs one scenario that the Go, JavaScript and PHP
clients all run against the same Agenda, and prints one JSON object:

```sh
AGENDA_API=http://localhost:7800/api/v1/booking AGENDA_KEY=agenda_sk_… \
AGENDA_DAY=2027-01-11 AGENDA_EMAIL=conformance@example.test \
go run ./cmd/conformance
```

## Development

```sh
task check  # format, lint, tests with -race
```

## Licence

MIT, see [LICENSE](LICENSE).
