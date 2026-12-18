package agenda

import (
	"errors"
	"fmt"
	"time"
)

// The codes of the API's errors (Error.Code).
const (
	// CodeBadKey: no key, or one that is wrong or revoked.
	CodeBadKey = "bad_key"
	// CodeOrigin: a public key used from a site not on the team's list.
	CodeOrigin = "origin"
	// CodeSecretInBrowser: a secret key sent from a browser. Revoke it.
	CodeSecretInBrowser = "secret_in_browser"
	// CodeOff: the team takes no appointments.
	CodeOff = "off"
	// CodeEnded: the team's access to Agenda has ended.
	CodeEnded = "ended"
	// CodeTooMany: too many requests; see Error.RetryAfter.
	CodeTooMany = "too_many"
	// CodeBadJSON: Agenda did not understand the request.
	CodeBadJSON = "bad_json"
	// CodeInvalid: Fields says per field what is wrong (service, person,
	// start, name, email, phone).
	CodeInvalid = "invalid"
	// CodeNotFound: no such service or person, or no appointment with that
	// code.
	CodeNotFound = "not_found"
	// CodeTaken: someone just booked the time; Error.Next holds the next
	// free times.
	CodeTaken = "taken"
	// CodeTooLate: moving or cancelling online is over; the message says
	// whom to call.
	CodeTooLate = "too_late"
	// CodeCancelled: the appointment is cancelled already.
	CodeCancelled = "cancelled"
	// CodeFailed: Agenda could not do it now; the message holds a request ID.
	CodeFailed = "failed"
)

// Error is a request the API refused or could not do.
type Error struct {
	// Status is the HTTP status.
	Status int `json:"-"`
	// Code is what to act on, one of the Code constants.
	Code string `json:"error"`
	// Message is a sentence for the person, in the language asked.
	Message string `json:"message"`
	// Fields says per field what is wrong, for CodeInvalid.
	Fields map[string]string `json:"fields,omitempty"`
	// Next are the next free times, for CodeTaken.
	Next []Time `json:"next,omitempty"`
	// RetryAfter is how long to wait, for CodeTooMany.
	RetryAfter time.Duration `json:"-"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("agenda: %d %s: %s", e.Status, e.Code, e.Message)
}

// IsCode reports whether err is an Error of the API with code.
func IsCode(err error, code string) bool {
	var e *Error

	return errors.As(err, &e) && e.Code == code
}

// IsTaken reports whether the time was just booked by someone else; the
// Error's Next holds the next free times.
func IsTaken(err error) bool { return IsCode(err, CodeTaken) }

// IsInvalid reports whether the request was refused per field; the
// Error's Fields says what is wrong.
func IsInvalid(err error) bool { return IsCode(err, CodeInvalid) }

// IsNotFound reports whether the service, person or appointment does not
// exist.
func IsNotFound(err error) bool { return IsCode(err, CodeNotFound) }

// IsTooLate reports whether moving or cancelling online is over.
func IsTooLate(err error) bool { return IsCode(err, CodeTooLate) }

// IsCancelled reports whether the appointment is cancelled already.
func IsCancelled(err error) bool { return IsCode(err, CodeCancelled) }

// IsTooMany reports whether there were too many requests; the Error's
// RetryAfter says how long to wait.
func IsTooMany(err error) bool { return IsCode(err, CodeTooMany) }

// ErrNoCode is a request about the customer's own appointment without its
// code; it is not sent.
var ErrNoCode = errors.New("agenda: the code of the customer's appointment is empty")
