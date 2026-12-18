package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/savage-software-com/toolbox-agenda-go/agendatest"
)

// The scenario against agendatest gives the result the other clients give
// against the same Agenda.
func TestTheScenario(t *testing.T) {
	srv := agendatest.New()
	defer srv.Close()

	srv.Now = func() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, agendatest.Amsterdam) }

	env := map[string]string{
		"AGENDA_API": srv.BaseURL(), "AGENDA_KEY": agendatest.SecretKey, "AGENDA_DAY": "2026-12-21",
		"AGENDA_EMAIL": "conformance@example.test",
	}

	var out bytes.Buffer
	if err := run(t.Context(), func(name string) string { return env[name] }, &out); err != nil {
		t.Fatal(err)
	}

	want := `{"client":"go","service":"Taglio","booked":"09:00","taken":true,"next":3,"current":"09:00",` +
		`"moved":"09:30","invalid":"Non è tutto corretto; vedi per campo.","status":"cancelled"}` + "\n"
	if out.String() != want {
		t.Fatalf("got  %s want %s", out.String(), want)
	}

	if strings.Count(out.String(), "\n") != 1 {
		t.Fatal("not one line")
	}
}

// Without its environment, or with a day without free times, it fails.
func TestTheScenarioFails(t *testing.T) {
	srv := agendatest.New()
	defer srv.Close()

	srv.Now = func() time.Time { return time.Date(2026, 12, 18, 10, 0, 0, 0, agendatest.Amsterdam) }

	if err := run(t.Context(), func(string) string { return "" }, &bytes.Buffer{}); err == nil {
		t.Fatal("ran without its environment")
	}

	srv.CloseHour = srv.OpenHour

	env := map[string]string{
		"AGENDA_API": srv.BaseURL(), "AGENDA_KEY": agendatest.SecretKey, "AGENDA_DAY": "2026-12-21",
		"AGENDA_EMAIL": "conformance@example.test",
	}

	err := run(t.Context(), func(name string) string { return env[name] }, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "2 needed") {
		t.Fatalf("a closed day: %v", err)
	}
}
