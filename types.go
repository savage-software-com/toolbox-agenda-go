package agenda

import "time"

// The types follow the contract of the booking API, openapi.json, field
// for field. Times are RFC 3339; days are YYYY-MM-DD and clock times
// HH:MM in the team's time (Europe/Amsterdam).

// The statuses of an appointment.
const (
	StatusBooked    = "booked"
	StatusCancelled = "cancelled"
)

// Team is the team of the key.
type Team struct {
	Name  string `json:"name"`
	Phone string `json:"phone"`
	// Language is the team's own language: nl, en or it.
	Language string `json:"language"`
	// ChangeHours is until how many hours before a customer moves or cancels
	// online.
	ChangeHours int `json:"change_hours"`
	// BookingPage is the team's booking page at Agenda.
	BookingPage string `json:"booking_page"`
}

// Price is what a service costs, such as 32.00 EUR.
type Price struct {
	// Amount is in euros with two decimals: "32.00".
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

// Person is someone who does a service, under the name customers see.
type Person struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Service is what a customer books: its name in the language asked, how
// long it takes, its price (nil when it has none) and who does it.
type Service struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Minutes int      `json:"minutes"`
	Price   *Price   `json:"price"`
	People  []Person `json:"people"`
}

// Services is the team and its services.
type Services struct {
	Team     Team      `json:"team"`
	Services []Service `json:"services"`
}

// Time is a free time of a service, with a person.
type Time struct {
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
	// Day is the day, YYYY-MM-DD.
	Day string `json:"day"`
	// Time is the clock time of the start, such as 10:30.
	Time   string `json:"time"`
	Person string `json:"person"`
	Label  string `json:"label"`
}

// TimesQuery asks for the free times of a service.
type TimesQuery struct {
	// Service is the service's ID; needed.
	Service string
	// Person is someone of the service's people; empty for whoever has time.
	Person string
	// From is the first day, YYYY-MM-DD; today when empty or past.
	From string
	// Days is how many days, 1 to 70; 0 for Agenda's default of 14.
	Days int
}

// BookingInput is an appointment to book: a free time (its service,
// person and start) and the customer.
type BookingInput struct {
	Service string `json:"service"`
	// Person is the person of the free time chosen.
	Person string    `json:"person"`
	Start  time.Time `json:"start"`
	Name   string    `json:"name"`
	Email  string    `json:"email"`
	Phone  string    `json:"phone,omitempty"`
}

// Appointment is an appointment as its customer sees it.
type Appointment struct {
	ID string `json:"id"`
	// Status is StatusBooked or StatusCancelled.
	Status      string    `json:"status"`
	Service     string    `json:"service"`
	ServiceName string    `json:"service_name"`
	Person      string    `json:"person"`
	Label       string    `json:"label"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	// Day is the day, YYYY-MM-DD.
	Day string `json:"day"`
	// Time is the clock time of the start, such as 10:30.
	Time string `json:"time"`
	// ChangeableUntil is until when the customer moves or cancels it online.
	ChangeableUntil time.Time `json:"changeable_until"`
	// ManageURL is the appointment's own page at Agenda, to move or cancel
	// it.
	ManageURL string `json:"manage_url,omitempty"`
}

// Booked is an appointment just booked, and the code of its link. Give the
// code to the customer: Agenda keeps only its hash.
type Booked struct {
	Appointment Appointment `json:"appointment"`
	Code        string      `json:"code"`
}
