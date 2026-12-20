// Package agendatest is an Agenda in memory with the booking API, to test a
// site or app without a network. Its team cuts hair: two services, two
// people, open every day from 9:00 to 17:00 (Europe/Amsterdam) with a time
// every 15 minutes. It books, moves and cancels as Agenda does: a time
// booked twice is taken (with the next free times), and moving or
// cancelling ends the team's ChangeHours before the start. Its answers
// follow the same contract (openapi.json) as Agenda's, with messages in
// nl, en and it.
//
//	srv := agendatest.New()
//	defer srv.Close()
//
//	client := srv.Client()
//	times, _ := client.Times(ctx, agenda.TimesQuery{Service: "cut", Days: 1})
//	booked, _ := client.Book(ctx, agenda.BookingInput{Service: "cut", Person: times[0].Person, Start: times[0].Start, …})
package agendatest

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // Europe/Amsterdam, also where the system has no zones.

	agenda "github.com/savage-software-com/toolbox-agenda-go"
)

// The keys of the team of a Server: made up, for tests only.
const (
	SecretKey = "agenda_sk_test_00000000000000000000000000000000" //nolint:gosec // not a real key
	PublicKey = "agenda_pk_test_00000000000000000000000000000000"
)

// SlotMinutes is the step between two free times.
const SlotMinutes = 15

// Amsterdam is the time of the team: its days, hours and clock times.
var Amsterdam = mustLocation("Europe/Amsterdam")

func mustLocation(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}

	return l
}

// Service is a service of the team, with its name per language.
type Service struct {
	agenda.Service

	// Names are its names per language, in any of the team's languages
	// (such as nl, en, it or da); Name for a language without one.
	Names map[string]string
}

// Server is an Agenda in memory. Change its fields before the first
// request, or later with Change.
type Server struct {
	*httptest.Server

	// Team is the team of the keys; BookingPage is set by New.
	Team agenda.Team
	// Slug is the team's part of the address of its pages.
	Slug string
	// Origins are the sites the public key works from.
	Origins []string
	// Services are what the team offers.
	Services []Service
	// OpenHour and CloseHour are when the team works, every day.
	OpenHour, CloseHour int
	// Off has the team take no appointments (CodeOff).
	Off bool
	// Ended has the team's access to Agenda ended (CodeEnded).
	Ended bool
	// TooMany has every request refused as too many (CodeTooMany).
	TooMany bool
	// Failing has every request fail inside (CodeFailed).
	Failing bool
	// Now is the time of the Server.
	Now func() time.Time

	mu           sync.Mutex
	appointments map[string]*agenda.Appointment // code → appointment
	next         int
}

// New is a Server that is running; Close it at the end.
func New() *Server {
	s := &Server{
		Team: agenda.Team{Name: "Kapsalon Mol", Phone: "+31 20 123 4567", Language: "nl", ChangeHours: 24},
		Slug: "kapsalon-mol", Origins: []string{"https://kapsalon-mol.test"}, Services: Hairdresser(),
		OpenHour: 9, CloseHour: 17, Now: time.Now, appointments: map[string]*agenda.Appointment{},
	}

	s.Server = httptest.NewServer(s.routes())
	s.Team.BookingPage = s.URL + "/b/" + s.Slug

	return s
}

// Hairdresser is what a Server offers at first: a cut of 30 minutes by
// Anna or Bram, and colouring of 90 minutes by Anna, without a price.
func Hairdresser() []Service {
	anna, bram := agenda.Person{ID: "anna", Label: "Anna"}, agenda.Person{ID: "bram", Label: "Bram"}

	return []Service{
		{
			Service: agenda.Service{
				ID: "cut", Name: "Knippen", Minutes: 30, Price: &agenda.Price{Amount: "32.00", Currency: "EUR"},
				People: []agenda.Person{anna, bram},
			},
			Names: map[string]string{"nl": "Knippen", "en": "Haircut", "it": "Taglio"},
		},
		{
			Service: agenda.Service{ID: "colour", Name: "Kleuren", Minutes: 90, People: []agenda.Person{anna}},
			Names:   map[string]string{"nl": "Kleuren", "en": "Colouring", "it": "Colore"},
		},
	}
}

// BaseURL is the address of the API, for agenda.WithBaseURL.
func (s *Server) BaseURL() string { return s.URL + "/api/v1/booking" }

// Client is a client of the Server with its secret key.
func (s *Server) Client(options ...agenda.Option) *agenda.Client {
	c, err := agenda.New(SecretKey, append([]agenda.Option{agenda.WithBaseURL(s.BaseURL())}, options...)...)
	if err != nil {
		panic(err)
	}

	return c
}

// Change changes the Server's fields while it answers requests.
func (s *Server) Change(change func(*Server)) {
	s.mu.Lock()
	defer s.mu.Unlock()

	change(s)
}

// Appointments are the appointments booked through the Server, by start.
func (s *Server) Appointments() []agenda.Appointment {
	s.mu.Lock()
	defer s.mu.Unlock()

	out := make([]agenda.Appointment, 0, len(s.appointments))
	for _, a := range s.appointments {
		out = append(out, *a)
	}

	slices.SortFunc(out, func(a, b agenda.Appointment) int { return a.Start.Compare(b.Start) })

	return out
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	api := "/api/v1/booking"

	mux.HandleFunc("GET "+api+"/services", s.key(s.services))
	mux.HandleFunc("GET "+api+"/times", s.key(s.times))
	mux.HandleFunc("POST "+api+"/appointments", s.key(s.book))
	mux.HandleFunc("GET "+api+"/appointments/current", s.key(s.byCode(s.current)))
	mux.HandleFunc("PUT "+api+"/appointments/current", s.key(s.byCode(s.move)))
	mux.HandleFunc("DELETE "+api+"/appointments/current", s.key(s.byCode(s.cancel)))

	return mux
}

// key lets a request in with a key of the team, as Agenda does.
func (s *Server) key(next func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()

		key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		origin := r.Header.Get("Origin")
		l := s.language(r)

		switch {
		case s.TooMany:
			w.Header().Set("Retry-After", "60")
			problem(w, http.StatusTooManyRequests, agenda.CodeTooMany, t(l, "Too many requests; try again in a minute."))
		case key != SecretKey && key != PublicKey:
			problem(w, http.StatusUnauthorized, agenda.CodeBadKey,
				t(l, "The key is wrong, or revoked. Send it as Authorization: Bearer …"))
		case key == SecretKey && origin != "":
			problem(w, http.StatusForbidden, agenda.CodeSecretInBrowser,
				t(l, "A secret key belongs on a server, never in a browser. Revoke it and make a new one."))
		case key == PublicKey && !slices.Contains(s.Origins, origin):
			problem(w, http.StatusForbidden, agenda.CodeOrigin, t(l, "This public key works only from the team's sites."))
		case s.Off:
			problem(w, http.StatusForbidden, agenda.CodeOff, t(l, "This team takes no appointments."))
		case s.Ended:
			problem(w, http.StatusForbidden, agenda.CodeEnded, t(l, "This team's access to Agenda has ended."))
		case s.Failing:
			problem(w, http.StatusInternalServerError, agenda.CodeFailed,
				fmt.Sprintf(t(l, "Something went wrong (%s). Try again later."), "test-request"))
		default:
			if key == PublicKey {
				w.Header().Set("Access-Control-Allow-Origin", origin)
			}

			next(w, r, l)
		}
	}
}

// language is the language a request asks for: lang, then
// Accept-Language, otherwise the team's.
func (s *Server) language(r *http.Request) string {
	known := func(l string) bool { return l == "nl" || l == "en" || l == "it" }

	if l := r.URL.Query().Get("lang"); known(l) {
		return l
	}

	for _, tag := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ = strings.Cut(strings.TrimSpace(tag), ";")
		tag, _, _ = strings.Cut(strings.ToLower(tag), "-")

		if known(tag) {
			return tag
		}
	}

	if known(s.Team.Language) {
		return s.Team.Language
	}

	return "nl"
}

// namesLanguage is the language r asks the names of services in: lang,
// then the first tag of Accept-Language (da of da-DK), otherwise the
// team's. Any language of the team, such as da; messages stay in language.
func (s *Server) namesLanguage(r *http.Request) string {
	if l := r.URL.Query().Get("lang"); languageCode.MatchString(l) {
		return l
	}

	tag, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
	tag, _, _ = strings.Cut(tag, ";")
	tag, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(tag)), "-")

	if languageCode.MatchString(tag) {
		return tag
	}

	return s.Team.Language
}

// languageCode is a language as the contract takes it, such as da.
var languageCode = regexp.MustCompile(`^[a-z]{2,3}$`)

// problem answers with an error of the API.
func problem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, agenda.Error{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// readJSON reads the body into v, or answers 400.
func readJSON(w http.ResponseWriter, r *http.Request, l string, v any) bool {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(v); err != nil {
		problem(w, http.StatusBadRequest, agenda.CodeBadJSON, t(l, "This is no JSON Agenda understands: ")+err.Error())

		return false
	}

	return true
}

func code() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)

	return hex.EncodeToString(b)
}

func (s *Server) id() string {
	s.next++

	return fmt.Sprintf("apt_%d", s.next)
}

// messages are the Server's messages in Dutch and Italian; English is the
// key.
var messages = map[string][2]string{
	"Too many requests; try again in a minute.": {
		"Te veel verzoeken; probeer het over een minuut opnieuw.",
		"Troppe richieste; riprova tra un minuto.",
	},
	"The key is wrong, or revoked. Send it as Authorization: Bearer …": {
		"De sleutel klopt niet, of is ingetrokken. Stuur hem mee als Authorization: Bearer …",
		"La chiave è sbagliata, o revocata. Inviala come Authorization: Bearer …",
	},
	"A secret key belongs on a server, never in a browser. Revoke it and make a new one.": {
		"Een geheime sleutel hoort op een server, nooit in een browser. Trek hem in en maak een nieuwe.",
		"Una chiave segreta va su un server, mai in un browser. Revocala e creane una nuova.",
	},
	"This public key works only from the team's sites.": {
		"Deze openbare sleutel werkt alleen vanaf de sites van het team.",
		"Questa chiave pubblica funziona solo dai siti del team.",
	},
	"This team takes no appointments.": {
		"Dit team neemt geen afspraken aan.",
		"Questo team non accetta appuntamenti.",
	},
	"This team's access to Agenda has ended.": {
		"De toegang van dit team tot Agenda is beëindigd.",
		"L'accesso di questo team ad Agenda è terminato.",
	},
	"Something went wrong (%s). Try again later.": {
		"Er ging iets mis bij het verwerken (%s). Probeer het later opnieuw.",
		"Qualcosa è andato storto (%s). Riprova più tardi.",
	},
	"This is no JSON Agenda understands: ": {
		"Dit is geen JSON die Agenda begrijpt: ",
		"Questo non è un JSON che Agenda capisce: ",
	},
	"Not found.": {"Niet gevonden.", "Non trovato."},
	"Not everything is right; see per field.": {
		"Niet alles klopt; zie per veld.",
		"Non è tutto corretto; vedi per campo.",
	},
	"Fill in your name.": {"Vul je naam in.", "Inserisci il tuo nome."},
	"An e-mail address such as name@example.com.": {
		"Een e-mailadres zoals naam@voorbeeld.nl.",
		"Un indirizzo e-mail come nome@esempio.it.",
	},
	"Fill in your e-mail address; the confirmation goes there.": {
		"Vul je e-mailadres in; daar komt de bevestiging heen.",
		"Inserisci il tuo indirizzo e-mail; la conferma arriva lì.",
	},
	"A phone number such as 06 12345678.": {
		"Een telefoonnummer zoals 06 12345678.",
		"Un numero di telefono come 333 1234567.",
	},
	"Choose a time.":      {"Kies een tijd.", "Scegli un orario."},
	"Choose who does it.": {"Kies wie het doet.", "Scegli chi lo fa."},
	"Just taken: choose another time.": {
		"Net bezet: kies een andere tijd.",
		"Appena prenotato: scegli un altro orario.",
	},
	"This appointment is cancelled already.": {
		"Deze afspraak is al afgezegd.",
		"Questo appuntamento è già stato disdetto.",
	},
	"Moving or cancelling online is possible until %d hours before. Call %s.": {
		"Verzetten of afzeggen kan online tot %d uur van tevoren. Bel %s.",
		"Spostare o disdire online è possibile fino a %d ore prima. Chiama %s.",
	},
}

// t is message in the language l.
func t(l, message string) string {
	m, ok := messages[message]

	switch {
	case !ok:
		return message
	case l == "nl":
		return m[0]
	case l == "it":
		return m[1]
	}

	return message
}
