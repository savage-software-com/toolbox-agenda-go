package agenda_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	agenda "github.com/savage-software-com/toolbox-agenda-go"
	"github.com/savage-software-com/toolbox-agenda-go/agendatest"
)

// now is the time of the test's Agenda: Friday 18 December 2026, 10:00 in
// Amsterdam.
var now = time.Date(2026, 12, 18, 10, 0, 0, 0, agendatest.Amsterdam)

const day = "2026-12-21"

// server is an Agenda in memory at now.
func server(t *testing.T) *agendatest.Server {
	t.Helper()

	srv := agendatest.New()
	srv.Now = func() time.Time { return now }
	t.Cleanup(srv.Close)

	return srv
}

// client is a client of srv with its secret key, whose requests and
// answers are checked against the contract.
func client(t *testing.T, srv *agendatest.Server, options ...agenda.Option) *agenda.Client {
	t.Helper()

	c, err := agenda.New(agendatest.SecretKey, append([]agenda.Option{
		agenda.WithBaseURL(srv.BaseURL()), agenda.WithHTTPClient(checked(t, srv.BaseURL())),
		agenda.WithUserAgent("test-site/1"),
	}, options...)...)
	if err != nil {
		t.Fatal(err)
	}

	return c
}

// apiErr is the Error of err, with code and status, or the test fails.
func apiErr(t *testing.T, err error, code string, status int) agenda.Error {
	t.Helper()

	var e *agenda.Error
	if !errors.As(err, &e) || e.Code != code || e.Status != status || e.Message == "" {
		t.Fatalf("want %s (%d), got %#v", code, status, err)
	}

	if !agenda.IsCode(err, code) {
		t.Fatalf("IsCode(%s) is false", code)
	}

	return *e
}

func TestNewRefusesWhatIsNoKey(t *testing.T) {
	for _, key := range []string{"", "shop_sk_123", "agenda_xx_1", "agenda_sk"} {
		if _, err := agenda.New(key); err == nil {
			t.Errorf("New(%q) took it", key)
		}
	}

	if c, err := agenda.New(" " + agendatest.SecretKey + "\n"); err != nil || !c.Secret() {
		t.Errorf("a secret key: %v", err)
	}

	if c, err := agenda.New(agendatest.PublicKey); err != nil || c.Secret() {
		t.Errorf("a public key: %v", err)
	}
}

// The services come in the language asked: of the context, else the
// client's default, else the team's.
func TestServicesInALanguage(t *testing.T) {
	srv := server(t)
	c := client(t, srv)

	services, err := c.Services(t.Context())
	if err != nil || services.Team.Name != "Kapsalon Mol" || services.Team.ChangeHours != 24 ||
		services.Team.BookingPage != srv.URL+"/b/kapsalon-mol" || len(services.Services) != 2 ||
		services.Services[0].Name != "Knippen" {
		t.Fatalf("services %+v, %v", services, err)
	}

	cut, colour := services.Services[0], services.Services[1]
	if cut.Minutes != 30 || cut.Price == nil || cut.Price.Amount != "32.00" || cut.Price.Currency != "EUR" ||
		len(cut.People) != 2 || cut.People[1].Label != "Bram" || colour.Price != nil || len(colour.People) != 1 {
		t.Fatalf("the services %+v", services.Services)
	}

	if services, _ = c.Services(agenda.WithLanguage(t.Context(), "it")); services.Services[0].Name != "Taglio" {
		t.Fatalf("in Italian: %+v", services.Services[0])
	}

	english := client(t, srv, agenda.WithDefaultLanguage("en"))

	if services, _ = english.Services(t.Context()); services.Services[1].Name != "Colouring" {
		t.Fatalf("by default in English: %+v", services.Services[1])
	}

	if services, _ = english.Services(agenda.WithLanguage(t.Context(), "nl")); services.Services[1].Name != "Kleuren" {
		t.Fatalf("the context before the default: %+v", services.Services[1])
	}

	// A team with Danish customers: any language of the team, such as da.
	srv.Services[0].Names["da"] = "Herreklip"

	if services, _ = c.Services(agenda.WithLanguage(t.Context(), "da-DK")); services.Services[0].Name != "Herreklip" ||
		services.Services[1].Name != "Kleuren" {
		t.Fatalf("in Danish: %+v", services.Services)
	}
}

// The free times of a service: with anyone or someone, from a day, and
// none of an unknown service or person.
func TestTimes(t *testing.T) {
	srv := server(t)
	c := client(t, srv)
	ctx := t.Context()

	times, err := c.Times(ctx, agenda.TimesQuery{Service: "cut", From: day, Days: 1})
	if err != nil || len(times) != 2*31 || times[0].Day != day || times[0].Time != "09:00" ||
		times[0].Person != "anna" || times[1].Person != "bram" || times[0].Label != "Anna" ||
		times[0].End.Sub(times[0].Start) != 30*time.Minute || times[len(times)-1].Time != "16:30" {
		t.Fatalf("times %d %+v, %v", len(times), times, err)
	}

	if times, _ = c.Times(ctx, agenda.TimesQuery{Service: "cut", Person: "bram", From: day, Days: 2}); len(times) != 2*31 ||
		times[0].Person != "bram" || times[len(times)-1].Day != "2026-12-22" {
		t.Fatalf("Bram's times %+v", times)
	}

	// Today, from now: the past is not free.
	if times, _ = c.Times(ctx, agenda.TimesQuery{Service: "colour", From: "2026-01-01", Days: 1}); len(times) == 0 ||
		times[0].Time != "10:15" || times[0].Day != "2026-12-18" {
		t.Fatalf("today's times %+v", times)
	}

	// Without days, 14.
	if times, _ = c.Times(ctx, agenda.TimesQuery{Service: "colour"}); times[len(times)-1].Day != "2026-12-31" {
		t.Fatalf("14 days: %+v", times[len(times)-1])
	}

	_, err = c.Times(ctx, agenda.TimesQuery{Service: "nothing"})
	apiErr(t, err, agenda.CodeNotFound, http.StatusNotFound)

	if _, err = c.Times(ctx, agenda.TimesQuery{Service: "colour", Person: "bram"}); !agenda.IsNotFound(err) {
		t.Fatalf("Bram does not colour: %v", err)
	}
}

// A customer books, sees their appointment, finds a time taken, moves and
// cancels.
func TestBookMoveAndCancel(t *testing.T) {
	srv := server(t)
	c := client(t, srv)
	ctx := t.Context()

	times, _ := c.Times(ctx, agenda.TimesQuery{Service: "cut", Person: "anna", From: day, Days: 1})
	in := agenda.BookingInput{
		Service: "cut", Person: "anna", Start: times[0].Start, Name: "Lara Mol", Email: "lara@example.test",
		Phone: "06 12345678",
	}

	booked, err := c.Book(agenda.WithLanguage(ctx, "en"), in)
	if err != nil || booked.Code == "" || booked.Appointment.Status != agenda.StatusBooked ||
		booked.Appointment.ServiceName != "Haircut" || booked.Appointment.Time != "09:00" ||
		booked.Appointment.Day != day || !booked.Appointment.Start.Equal(times[0].Start) ||
		!booked.Appointment.ChangeableUntil.Equal(times[0].Start.Add(-24*time.Hour)) ||
		booked.Appointment.ManageURL != srv.URL+"/b/kapsalon-mol/a/"+booked.Code {
		t.Fatalf("booked %+v, %v", booked, err)
	}

	mine, err := c.Appointment(ctx, booked.Code)
	if err != nil || mine.ID != booked.Appointment.ID || mine.ServiceName != "Knippen" || mine.Label != "Anna" {
		t.Fatalf("my appointment %+v, %v", mine, err)
	}

	// Someone else, a moment later.
	in.Email = "other@example.test"
	_, err = c.Book(ctx, in)

	e := apiErr(t, err, agenda.CodeTaken, http.StatusConflict)
	if !agenda.IsTaken(err) || len(e.Next) != 3 || e.Next[0].Time != "09:30" || e.Next[0].Person != "anna" {
		t.Fatalf("taken, with the next times %+v", e.Next)
	}

	// With whoever has time, the same time is Bram's.
	in.Person = ""

	other, err := c.Book(ctx, in)
	if err != nil || other.Appointment.Person != "bram" {
		t.Fatalf("with whoever has time %+v, %v", other, err)
	}

	// Moving onto Bram's time is fine for Anna; onto her own, too.
	moved, err := c.Move(ctx, booked.Code, times[1].Start)
	if err != nil || moved.Time != "09:15" || moved.Person != "anna" || !moved.End.Equal(times[1].End) {
		t.Fatalf("moved %+v, %v", moved, err)
	}

	if moved, err = c.Move(ctx, booked.Code, times[0].Start); err != nil || moved.Time != "09:00" {
		t.Fatalf("moved back %+v, %v", moved, err)
	}

	// Onto another appointment of Bram's, Bram cannot.
	if _, err = c.Book(ctx, agenda.BookingInput{
		Service: "cut", Person: "bram", Start: times[4].Start, Name: "Ida", Email: "ida@example.test",
	}); err != nil {
		t.Fatal(err)
	}

	_, err = c.Move(ctx, other.Code, times[4].Start)
	if e := apiErr(t, err, agenda.CodeTaken, http.StatusConflict); len(e.Next) != 3 || e.Next[0].Person != "bram" ||
		e.Next[0].Time != "10:30" {
		t.Fatalf("Bram's next times %+v", e.Next)
	}

	_, err = c.Move(ctx, booked.Code, times[0].Start.Add(5*time.Minute))
	if e := apiErr(t, err, agenda.CodeInvalid, http.StatusUnprocessableEntity); e.Fields["start"] == "" {
		t.Fatalf("not a time %+v", e)
	}

	cancelled, err := c.Cancel(ctx, booked.Code)
	if err != nil || cancelled.Status != agenda.StatusCancelled || cancelled.ID != booked.Appointment.ID {
		t.Fatalf("cancelled %+v, %v", cancelled, err)
	}

	_, err = c.Cancel(ctx, booked.Code)
	apiErr(t, err, agenda.CodeCancelled, http.StatusConflict)

	if _, err = c.Move(ctx, booked.Code, times[2].Start); !agenda.IsCancelled(err) {
		t.Fatalf("moving what is cancelled: %v", err)
	}

	// The time is free again.
	if _, err = c.Book(ctx, agenda.BookingInput{
		Service: "cut", Person: "anna", Start: times[0].Start, Name: "Ida", Email: "ida@example.test",
	}); err != nil {
		t.Fatalf("free again: %v", err)
	}

	_, err = c.Appointment(ctx, "wrong")
	apiErr(t, err, agenda.CodeNotFound, http.StatusNotFound)

	if _, err = c.Appointment(ctx, " "); !errors.Is(err, agenda.ErrNoCode) {
		t.Fatalf("no code: %v", err)
	}

	if _, err = c.Cancel(ctx, "wrong"); !agenda.IsNotFound(err) {
		t.Fatalf("cancel a wrong code: %v", err)
	}

	if got := len(srv.Appointments()); got != 4 {
		t.Fatalf("%d appointments", got)
	}
}

// What is wrong comes per field, in the language asked.
func TestInvalid(t *testing.T) {
	srv := server(t)
	c := client(t, srv)
	ctx := agenda.WithLanguage(t.Context(), "it")

	times, _ := c.Times(ctx, agenda.TimesQuery{Service: "cut", From: day, Days: 1})

	_, err := c.Book(ctx, agenda.BookingInput{
		Service: "cut", Person: times[0].Person, Start: times[0].Start, Name: " ", Email: "nope", Phone: "call me",
	})

	e := apiErr(t, err, agenda.CodeInvalid, http.StatusUnprocessableEntity)
	if !agenda.IsInvalid(err) || e.Message != "Non è tutto corretto; vedi per campo." || len(e.Fields) != 3 ||
		e.Fields["email"] != "Un indirizzo e-mail come nome@esempio.it." || e.Fields["name"] == "" || e.Fields["phone"] == "" {
		t.Fatalf("invalid %+v", e)
	}

	_, err = c.Book(t.Context(), agenda.BookingInput{Service: "cut", Name: "Lara", Email: "lara@example.test"})
	if e := apiErr(t, err, agenda.CodeInvalid, http.StatusUnprocessableEntity); e.Fields["start"] != "Kies een tijd." {
		t.Fatalf("no time, in the team's language %+v", e)
	}

	in := agenda.BookingInput{Service: "colour", Person: "bram", Start: times[0].Start, Name: "Lara", Email: "lara@example.test"}

	_, err = c.Book(ctx, in)
	if e := apiErr(t, err, agenda.CodeInvalid, http.StatusUnprocessableEntity); e.Fields["person"] == "" {
		t.Fatalf("Bram does not colour %+v", e)
	}

	in.Service = "nothing"
	_, err = c.Book(ctx, in)
	apiErr(t, err, agenda.CodeNotFound, http.StatusNotFound)
}

// Moving and cancelling online end the team's hours before the start.
func TestTooLate(t *testing.T) {
	srv := server(t)
	c := client(t, srv)
	ctx := t.Context()

	times, _ := c.Times(ctx, agenda.TimesQuery{Service: "cut", Person: "anna", From: day, Days: 1})

	booked, err := c.Book(ctx, agenda.BookingInput{
		Service: "cut", Person: "anna", Start: times[4].Start, Name: "Lara", Email: "lara@example.test",
	})
	if err != nil {
		t.Fatal(err)
	}

	srv.Change(func(s *agendatest.Server) { s.Now = func() time.Time { return times[4].Start.Add(-2 * time.Hour) } })

	_, err = c.Move(ctx, booked.Code, times[8].Start)
	if e := apiErr(t, err, agenda.CodeTooLate, http.StatusConflict); !agenda.IsTooLate(err) ||
		!strings.Contains(e.Message, "+31 20 123 4567") {
		t.Fatalf("too late %+v", e)
	}

	_, err = c.Cancel(agenda.WithLanguage(ctx, "en"), booked.Code)
	if e := apiErr(t, err, agenda.CodeTooLate, http.StatusConflict); !strings.HasPrefix(e.Message, "Moving or cancelling") {
		t.Fatalf("too late in English %+v", e)
	}
}

// origin is an http.RoundTripper that sends the requests as a browser on
// a site.
type origin struct {
	site string
	next http.RoundTripper
}

func (o origin) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Origin", o.site)

	return o.next.RoundTrip(r)
}

// The key, the site it comes from, and the team's state let a request in,
// or not.
func TestTheKeyAndTheTeam(t *testing.T) {
	srv := server(t)
	ctx := t.Context()
	checking := checked(t, srv.BaseURL())

	wrong, _ := agenda.New("agenda_sk_wrong", agenda.WithBaseURL(srv.BaseURL()), agenda.WithHTTPClient(checking))
	_, err := wrong.Services(ctx)
	apiErr(t, err, agenda.CodeBadKey, http.StatusUnauthorized)

	public, _ := agenda.New(agendatest.PublicKey, agenda.WithBaseURL(srv.BaseURL()), agenda.WithHTTPClient(checking))
	_, err = public.Services(ctx)
	apiErr(t, err, agenda.CodeOrigin, http.StatusForbidden)

	browser := &http.Client{Transport: origin{site: "https://kapsalon-mol.test", next: checking.Transport}}

	public, _ = agenda.New(agendatest.PublicKey, agenda.WithBaseURL(srv.BaseURL()), agenda.WithHTTPClient(browser))
	if _, err = public.Services(ctx); err != nil {
		t.Fatalf("a public key from the team's site: %v", err)
	}

	secret, _ := agenda.New(agendatest.SecretKey, agenda.WithBaseURL(srv.BaseURL()), agenda.WithHTTPClient(browser))
	_, err = secret.Services(ctx)
	apiErr(t, err, agenda.CodeSecretInBrowser, http.StatusForbidden)

	c := client(t, srv)

	refusals := []struct {
		change func(*agendatest.Server)
		code   string
		status int
	}{
		{func(s *agendatest.Server) { s.Off = true }, agenda.CodeOff, http.StatusForbidden},
		{func(s *agendatest.Server) { s.Ended = true }, agenda.CodeEnded, http.StatusForbidden},
		{func(s *agendatest.Server) { s.Failing = true }, agenda.CodeFailed, http.StatusInternalServerError},
		{func(s *agendatest.Server) { s.TooMany = true }, agenda.CodeTooMany, http.StatusTooManyRequests},
	}

	for _, refusal := range refusals {
		srv.Change(func(s *agendatest.Server) { s.Off, s.Ended, s.Failing, s.TooMany = false, false, false, false })
		srv.Change(refusal.change)

		_, err = c.Services(ctx)
		e := apiErr(t, err, refusal.code, refusal.status)

		if refusal.code == agenda.CodeTooMany && (e.RetryAfter != time.Minute || !agenda.IsTooMany(err)) {
			t.Fatalf("too many: wait %v", e.RetryAfter)
		}
	}
}

// A body Agenda does not understand is bad_json; the client never sends
// one, so the test does.
func TestBadJSON(t *testing.T) {
	srv := server(t)

	for _, body := range []string{"{", `{"service":"cut","colour":"red"}`} {
		r, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.BaseURL()+"/appointments", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+agendatest.SecretKey)
		r.Header.Set("Content-Type", "application/json")

		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}

		answer, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()

		checkContract(t, r.Method, "/appointments", resp.StatusCode, resp.Header, string(answer))

		var e agenda.Error
		if resp.StatusCode != http.StatusBadRequest || json.Unmarshal(answer, &e) != nil || e.Code != agenda.CodeBadJSON {
			t.Fatalf("%s: %d %s", body, resp.StatusCode, answer)
		}
	}
}

// The client sends its key, its name, the language and the customer's
// code in the headers, and the code nowhere else.
func TestTheHeaders(t *testing.T) {
	var got []*http.Request

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"appointment":{"id":"a"},"times":[]}`))
	}))
	defer srv.Close()

	c, _ := agenda.New(agendatest.SecretKey, agenda.WithBaseURL(srv.URL+"/api/v1/booking/"), agenda.WithUserAgent("site/2"),
		agenda.WithDefaultLanguage("en"))
	ctx := agenda.WithLanguage(t.Context(), "it")

	_, _ = c.Times(ctx, agenda.TimesQuery{Service: "cut", Person: "anna", From: day, Days: 3})
	_, _ = c.Appointment(t.Context(), "code-1")
	_, _ = c.Move(ctx, "code-2", now)
	_, _ = c.Cancel(ctx, "code-3")

	if len(got) != 4 {
		t.Fatalf("%d requests", len(got))
	}

	times := got[0]
	if times.URL.Path != "/api/v1/booking/times" || times.URL.RawQuery != "days=3&from=2026-12-21&person=anna&service=cut" ||
		times.Header.Get("Authorization") != "Bearer "+agendatest.SecretKey || times.Header.Get("Accept-Language") != "it" ||
		times.Header.Get("User-Agent") != "site/2 toolbox-agenda-go/"+agenda.Version ||
		times.Header.Get(agenda.CodeHeader) != "" || times.Header.Get("Content-Type") != "" {
		t.Fatalf("times %s %v", times.URL, times.Header)
	}

	if r := got[1]; r.Method != http.MethodGet || r.URL.Path != "/api/v1/booking/appointments/current" ||
		r.Header.Get(agenda.CodeHeader) != "code-1" || r.Header.Get("Accept-Language") != "en" || r.URL.RawQuery != "" {
		t.Fatalf("appointment %s %v", r.URL, r.Header)
	}

	if r := got[2]; r.Method != http.MethodPut || r.Header.Get(agenda.CodeHeader) != "code-2" ||
		r.Header.Get("Content-Type") != "application/json" {
		t.Fatalf("move %v", r.Header)
	}

	if r := got[3]; r.Method != http.MethodDelete || r.Header.Get(agenda.CodeHeader) != "code-3" {
		t.Fatalf("cancel %v", r.Header)
	}
}

// An answer that is no JSON of the API still becomes an Error, with the
// wait of Retry-After.
func TestErrorsThatAreNotJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "slow down", http.StatusTooManyRequests)
	}))
	defer srv.Close()

	c, _ := agenda.New(agendatest.SecretKey, agenda.WithBaseURL(srv.URL))

	_, err := c.Services(t.Context())

	var e *agenda.Error
	if !errors.As(err, &e) || e.Status != http.StatusTooManyRequests || e.RetryAfter != time.Minute ||
		e.Message != "slow down" || e.Code != "" || !strings.Contains(e.Error(), "429") {
		t.Fatalf("not JSON: %#v", err)
	}
}
