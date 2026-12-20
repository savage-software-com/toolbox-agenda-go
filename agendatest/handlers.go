package agendatest

import (
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	agenda "github.com/savage-software-com/toolbox-agenda-go"
)

func (s *Server) services(w http.ResponseWriter, r *http.Request, _ string) {
	l := s.namesLanguage(r)
	list := make([]agenda.Service, 0, len(s.Services))

	for _, one := range s.Services {
		out := one.Service
		if name := one.Names[l]; name != "" {
			out.Name = name
		}

		out.People = append([]agenda.Person{}, one.People...)
		list = append(list, out)
	}

	writeJSON(w, http.StatusOK, agenda.Services{Team: s.Team, Services: list})
}

func (s *Server) findService(id string) (Service, bool) {
	for _, one := range s.Services {
		if one.ID == id {
			return one, true
		}
	}

	return Service{}, false
}

// does reports whether person does the service.
func (svc Service) does(person string) bool {
	for _, p := range svc.People {
		if p.ID == person {
			return true
		}
	}

	return false
}

// today is the first moment of the day of the Server, in the team's time.
func (s *Server) today() time.Time {
	now := s.Now().In(Amsterdam)

	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, Amsterdam)
}

// dayOf is the first moment of the day of start, not before today.
func (s *Server) dayOf(start time.Time) time.Time {
	at := start.In(Amsterdam)
	day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, Amsterdam)

	if day.Before(s.today()) {
		return s.today()
	}

	return day
}

func (s *Server) times(w http.ResponseWriter, r *http.Request, l string) {
	q := r.URL.Query()

	svc, ok := s.findService(q.Get("service"))
	if !ok || (q.Get("person") != "" && !svc.does(q.Get("person"))) {
		problem(w, http.StatusNotFound, agenda.CodeNotFound, t(l, "Not found."))

		return
	}

	from := s.today()
	if day, err := time.ParseInLocation(time.DateOnly, q.Get("from"), Amsterdam); err == nil && day.After(from) {
		from = day
	}

	days, _ := strconv.Atoi(q.Get("days"))
	if days < 1 || days > 70 {
		days = 14
	}

	writeJSON(w, http.StatusOK, map[string]any{"times": s.free(svc, q.Get("person"), from, days, "")})
}

// free are the free times of svc, with person or anyone, over days from
// the day from; the appointment except does not count.
func (s *Server) free(svc Service, person string, from time.Time, days int, except string) []agenda.Time {
	now := s.Now()
	length := time.Duration(svc.Minutes) * time.Minute
	out := []agenda.Time{}

	for d := range days {
		day := from.AddDate(0, 0, d)
		opens := time.Date(day.Year(), day.Month(), day.Day(), s.OpenHour, 0, 0, 0, Amsterdam)
		closes := time.Date(day.Year(), day.Month(), day.Day(), s.CloseHour, 0, 0, 0, Amsterdam)

		for start := opens; !start.Add(length).After(closes); start = start.Add(SlotMinutes * time.Minute) {
			if !start.After(now) {
				continue
			}

			for _, p := range svc.People {
				if (person == "" || p.ID == person) && !s.busy(p.ID, start, start.Add(length), except) {
					out = append(out, timeOf(start, start.Add(length), p))
				}
			}
		}
	}

	return out
}

// busy reports whether person has an appointment between start and end.
func (s *Server) busy(person string, start, end time.Time, except string) bool {
	for _, a := range s.appointments {
		if a.Person == person && a.ID != except && a.Status == agenda.StatusBooked && a.Start.Before(end) &&
			start.Before(a.End) {
			return true
		}
	}

	return false
}

func timeOf(start, end time.Time, p agenda.Person) agenda.Time {
	return agenda.Time{
		Start: start.UTC(), End: end.UTC(), Day: start.In(Amsterdam).Format(time.DateOnly),
		Time: start.In(Amsterdam).Format("15:04"), Person: p.ID, Label: p.Label,
	}
}

// slot is the free time of svc at start, with person or anyone.
func (s *Server) slot(svc Service, person string, start time.Time, except string) (agenda.Time, bool) {
	for _, free := range s.free(svc, person, s.dayOf(start), 1, except) {
		if free.Start.Equal(start) {
			return free, true
		}
	}

	return agenda.Time{}, false
}

// checkCustomer says per field what is wrong with in, as Agenda does.
func checkCustomer(in *agenda.BookingInput, l string) map[string]string {
	bad := map[string]string{}
	in.Name, in.Email, in.Phone = strings.TrimSpace(in.Name), strings.TrimSpace(in.Email), strings.TrimSpace(in.Phone)

	if in.Name == "" {
		bad["name"] = t(l, "Fill in your name.")
	}

	if address, err := mail.ParseAddress(in.Email); in.Email != "" && (err != nil || address.Address != in.Email) {
		bad["email"] = t(l, "An e-mail address such as name@example.com.")
	}

	if in.Email == "" {
		bad["email"] = t(l, "Fill in your e-mail address; the confirmation goes there.")
	}

	if len(in.Phone) > 40 || strings.ContainsFunc(in.Phone, func(r rune) bool {
		return !strings.ContainsRune("0123456789+-() .", r)
	}) {
		bad["phone"] = t(l, "A phone number such as 06 12345678.")
	}

	if !onTheGrid(in.Start) {
		bad["start"] = t(l, "Choose a time.")
	}

	return bad
}

func onTheGrid(start time.Time) bool {
	return !start.IsZero() && start.Truncate(time.Minute).Equal(start) && start.In(Amsterdam).Minute()%SlotMinutes == 0
}

func invalid(w http.ResponseWriter, l string, fields map[string]string) {
	writeJSON(w, http.StatusUnprocessableEntity, agenda.Error{
		Code: agenda.CodeInvalid, Message: t(l, "Not everything is right; see per field."), Fields: fields,
	})
}

func (s *Server) book(w http.ResponseWriter, r *http.Request, l string) {
	var in agenda.BookingInput
	if !readJSON(w, r, l, &in) {
		return
	}

	if bad := checkCustomer(&in, l); len(bad) > 0 {
		invalid(w, l, bad)

		return
	}

	svc, ok := s.findService(in.Service)
	if !ok {
		problem(w, http.StatusNotFound, agenda.CodeNotFound, t(l, "Not found."))

		return
	}

	if in.Person != "" && !svc.does(in.Person) {
		invalid(w, l, map[string]string{"person": t(l, "Choose who does it.")})

		return
	}

	free, ok := s.slot(svc, in.Person, in.Start, "")
	if !ok {
		s.taken(w, l, svc, in.Person, in.Start)

		return
	}

	a := &agenda.Appointment{
		ID: s.id(), Status: agenda.StatusBooked, Service: svc.ID, Person: free.Person, Label: free.Label,
	}
	s.place(a, free)

	c := code()
	s.appointments[c] = a

	writeJSON(w, http.StatusCreated, agenda.Booked{Appointment: s.view(r, a, c), Code: c})
}

// place puts a at the free time.
func (s *Server) place(a *agenda.Appointment, free agenda.Time) {
	a.Start, a.End, a.Day, a.Time = free.Start, free.End, free.Day, free.Time
	a.ChangeableUntil = free.Start.Add(-time.Duration(s.Team.ChangeHours) * time.Hour)
}

// view is a as its customer sees it, with the name of its service in the
// language r asks for.
func (s *Server) view(r *http.Request, a *agenda.Appointment, code string) agenda.Appointment {
	out := *a
	l := s.namesLanguage(r)

	if svc, ok := s.findService(a.Service); ok {
		out.ServiceName = svc.Name
		if name := svc.Names[l]; name != "" {
			out.ServiceName = name
		}
	}

	out.ManageURL = s.URL + "/b/" + s.Slug + "/a/" + code

	return out
}

// taken answers that the time was just booked, with the next three free
// times from start.
func (s *Server) taken(w http.ResponseWriter, l string, svc Service, person string, start time.Time) {
	next := []agenda.Time{}

	for _, free := range s.free(svc, person, s.dayOf(start), 14, "") {
		if !free.Start.Before(start) && len(next) < 3 {
			next = append(next, free)
		}
	}

	writeJSON(w, http.StatusConflict, agenda.Error{
		Code: agenda.CodeTaken, Message: t(l, "Just taken: choose another time."), Next: next,
	})
}

// byCode finds the appointment of the code in the header Agenda-Booking.
func (s *Server) byCode(
	next func(http.ResponseWriter, *http.Request, string, *agenda.Appointment, string),
) func(http.ResponseWriter, *http.Request, string) {
	return func(w http.ResponseWriter, r *http.Request, l string) {
		c := strings.TrimSpace(r.Header.Get(agenda.CodeHeader))

		a, ok := s.appointments[c]
		if !ok {
			problem(w, http.StatusNotFound, agenda.CodeNotFound, t(l, "Not found."))

			return
		}

		next(w, r, l, a, c)
	}
}

func (s *Server) current(w http.ResponseWriter, r *http.Request, _ string, a *agenda.Appointment, c string) {
	writeJSON(w, http.StatusOK, map[string]any{"appointment": s.view(r, a, c)})
}

// unchangeable answers when a can no longer change; false when it can.
func (s *Server) unchangeable(w http.ResponseWriter, l string, a *agenda.Appointment) bool {
	switch {
	case a.Status == agenda.StatusCancelled:
		problem(w, http.StatusConflict, agenda.CodeCancelled, t(l, "This appointment is cancelled already."))
	case !s.Now().Before(a.ChangeableUntil):
		problem(w, http.StatusConflict, agenda.CodeTooLate,
			fmt.Sprintf(t(l, "Moving or cancelling online is possible until %d hours before. Call %s."),
				s.Team.ChangeHours, s.Team.Phone))
	default:
		return false
	}

	return true
}

func (s *Server) move(w http.ResponseWriter, r *http.Request, l string, a *agenda.Appointment, c string) {
	var in struct {
		Start time.Time `json:"start"`
	}

	if !readJSON(w, r, l, &in) || s.unchangeable(w, l, a) {
		return
	}

	if !onTheGrid(in.Start) {
		invalid(w, l, map[string]string{"start": t(l, "Choose a time.")})

		return
	}

	svc, _ := s.findService(a.Service)

	free, ok := s.slot(svc, a.Person, in.Start, a.ID)
	if !ok {
		s.taken(w, l, svc, a.Person, in.Start)

		return
	}

	s.place(a, free)

	writeJSON(w, http.StatusOK, map[string]any{"appointment": s.view(r, a, c)})
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request, l string, a *agenda.Appointment, c string) {
	if s.unchangeable(w, l, a) {
		return
	}

	a.Status = agenda.StatusCancelled

	writeJSON(w, http.StatusOK, map[string]any{"appointment": s.view(r, a, c)})
}
