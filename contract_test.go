package agenda_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	agenda "github.com/savage-software-com/toolbox-agenda-go"
)

// The contract, openapi.json, is Agenda's own: the types and methods of the
// client must follow it, and every request the client sends and every
// answer it gets, from agendatest or from a real Agenda, is checked
// against it.

type openAPI struct {
	Paths      map[string]map[string]operation `json:"paths"`
	Components struct {
		Schemas   map[string]*schema   `json:"schemas"`
		Responses map[string]*response `json:"responses"`
	} `json:"components"`
}

type operation struct {
	ID          string               `json:"operationId"`
	Parameters  []parameter          `json:"parameters"`
	RequestBody *response            `json:"requestBody"`
	Responses   map[string]*response `json:"responses"`
}

type parameter struct {
	Name     string  `json:"name"`
	In       string  `json:"in"`
	Required bool    `json:"required"`
	Schema   *schema `json:"schema"`
}

type response struct {
	Ref     string                              `json:"$ref"`
	Content map[string]struct{ Schema *schema } `json:"content"`
}

type schema struct {
	Ref                  string             `json:"$ref"`
	Type                 any                `json:"type"`
	Format               string             `json:"format"`
	Enum                 []any              `json:"enum"`
	Minimum              *float64           `json:"minimum"`
	Maximum              *float64           `json:"maximum"`
	OneOf                []*schema          `json:"oneOf"`
	Properties           map[string]*schema `json:"properties"`
	Required             []string           `json:"required"`
	AdditionalProperties json.RawMessage    `json:"additionalProperties"`
	Items                *schema            `json:"items"`
}

var (
	contractOnce sync.Once
	contract     openAPI
)

func loadContract(t *testing.T) *openAPI {
	t.Helper()

	contractOnce.Do(func() {
		data, err := os.ReadFile("openapi.json")
		if err == nil {
			err = json.Unmarshal(data, &contract)
		}

		if err != nil {
			panic("openapi.json: " + err.Error())
		}
	})

	return &contract
}

// The copy of the contract is Agenda's own, when a checkout of Agenda is
// beside this one.
func TestTheContractIsAgendas(t *testing.T) {
	theirs, err := os.ReadFile("../agenda-wt-e22/api/openapi.json")
	if err != nil {
		t.Skip("no checkout of Agenda beside this one: the copy of openapi.json is not compared")
	}

	ours, err := os.ReadFile("openapi.json")
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(ours, theirs) {
		t.Fatal("openapi.json differs from Agenda's api/openapi.json: copy it, and follow the change")
	}
}

// The Go types have the fields of the contract's schemas, no more, no less.
func TestTheTypesFollowTheContract(t *testing.T) {
	c := loadContract(t)

	types := map[string]any{
		"Team": agenda.Team{}, "Price": agenda.Price{}, "Person": agenda.Person{}, "Service": agenda.Service{},
		"Services": agenda.Services{}, "Time": agenda.Time{}, "BookingInput": agenda.BookingInput{},
		"Appointment": agenda.Appointment{}, "Booked": agenda.Booked{}, "Problem": agenda.Error{},
	}

	// Bodies of one field, which the client builds or reads in place.
	inline := []string{"Times", "MoveInput", "AppointmentAnswer"}

	for name, s := range c.Components.Schemas {
		v, ok := types[name]
		if !ok {
			if !slices.Contains(inline, name) {
				t.Errorf("the schema %s has no Go type", name)
			}

			continue
		}

		fields := map[string]bool{}

		for _, f := range reflect.VisibleFields(reflect.TypeOf(v)) {
			tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if tag == "" || tag == "-" {
				continue
			}

			fields[tag] = true

			if _, ok := s.Properties[tag]; !ok {
				t.Errorf("%s.%s (%s) is not in the contract", name, f.Name, tag)
			}
		}

		for property := range s.Properties {
			if !fields[property] {
				t.Errorf("the contract's %s.%s has no field in agenda.%s", name, property, reflect.TypeOf(v).Name())
			}
		}
	}
}

// Every code of the contract's Problem has a constant, and every constant
// is in the contract.
func TestEveryErrorCodeHasAConstant(t *testing.T) {
	c := loadContract(t)

	codes := []string{
		agenda.CodeBadKey, agenda.CodeOrigin, agenda.CodeSecretInBrowser, agenda.CodeOff, agenda.CodeEnded,
		agenda.CodeTooMany, agenda.CodeBadJSON, agenda.CodeInvalid, agenda.CodeNotFound, agenda.CodeTaken,
		agenda.CodeTooLate, agenda.CodeCancelled, agenda.CodeFailed,
	}

	var enum []string
	for _, v := range c.Components.Schemas["Problem"].Properties["error"].Enum {
		enum = append(enum, fmt.Sprint(v))
	}

	slices.Sort(codes)
	slices.Sort(enum)

	if !slices.Equal(codes, enum) {
		t.Fatalf("the codes %v, the contract %v", codes, enum)
	}

	var statuses []string
	for _, v := range c.Components.Schemas["Appointment"].Properties["status"].Enum {
		statuses = append(statuses, fmt.Sprint(v))
	}

	if !slices.Equal(statuses, []string{agenda.StatusBooked, agenda.StatusCancelled}) {
		t.Fatalf("the statuses of the contract %v", statuses)
	}
}

// methods are the Client's method for each operation of the contract.
var methods = map[string]string{
	"listServices": "Services", "listTimes": "Times", "bookAppointment": "Book", "getAppointment": "Appointment",
	"moveAppointment": "Move", "cancelAppointment": "Cancel",
}

// Every operation of the contract has a method of the Client.
func TestEveryOperationHasAMethod(t *testing.T) {
	c := loadContract(t)
	client := reflect.TypeOf(&agenda.Client{})

	for path, ops := range c.Paths {
		for method, op := range ops {
			name, ok := methods[op.ID]
			if !ok {
				t.Errorf("%s %s (%s) has no method of the client", strings.ToUpper(method), path, op.ID)

				continue
			}

			if _, ok := client.MethodByName(name); !ok {
				t.Errorf("%s: the client has no method %s", op.ID, name)
			}
		}
	}
}

// checking is an http.RoundTripper that checks every request and every
// answer of the API against the contract.
type checking struct {
	t    *testing.T
	next http.RoundTripper
	base string
}

func checked(t *testing.T, base string) *http.Client {
	t.Helper()

	return &http.Client{Transport: checking{t: t, next: http.DefaultTransport, base: base}, Timeout: 30 * time.Second}
}

func (c checking) RoundTrip(r *http.Request) (*http.Response, error) {
	path := r.URL.Path
	if u, err := url.Parse(c.base); err == nil {
		path = strings.TrimPrefix(path, u.Path)
	}

	var sent []byte

	if r.Body != nil {
		var err error

		sent, err = io.ReadAll(r.Body)
		_ = r.Body.Close()

		if err != nil {
			return nil, err
		}

		r.Body = io.NopCloser(bytes.NewReader(sent))
	}

	checkRequest(c.t, r, path, sent)

	resp, err := c.next.RoundTrip(r)
	if err != nil {
		return resp, err
	}

	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()

	if err != nil {
		return nil, err
	}

	resp.Body = io.NopCloser(bytes.NewReader(body))

	checkContract(c.t, r.Method, path, resp.StatusCode, resp.Header, string(body))

	return resp, nil
}

func (c *openAPI) template(path string) (string, bool) {
	parts := strings.Split(path, "/")

	for tmpl := range c.Paths {
		want := strings.Split(tmpl, "/")
		if len(want) != len(parts) {
			continue
		}

		match := true

		for i := range want {
			if !strings.HasPrefix(want[i], "{") && want[i] != parts[i] {
				match = false

				break
			}
		}

		if match {
			return tmpl, true
		}
	}

	return "", false
}

// operation is the operation of method and path, or false after an error.
func (c *openAPI) operation(t *testing.T, method, path string) (string, *operation, bool) {
	t.Helper()

	tmpl, ok := c.template(path)
	if !ok {
		t.Errorf("contract: %s %s is not in openapi.json", method, path)

		return "", nil, false
	}

	op, ok := c.Paths[tmpl][strings.ToLower(method)]
	if !ok {
		t.Errorf("contract: %s %s is not in openapi.json", method, tmpl)

		return "", nil, false
	}

	return tmpl, &op, true
}

// checkRequest checks the parameters and the body of a request.
func checkRequest(t *testing.T, r *http.Request, path string, body []byte) {
	t.Helper()

	c := loadContract(t)

	tmpl, op, ok := c.operation(t, r.Method, path)
	if !ok {
		return
	}

	where := fmt.Sprintf("contract: the request %s %s", r.Method, tmpl)
	query := r.URL.Query()

	for name := range query {
		if !slices.ContainsFunc(op.Parameters, func(p parameter) bool { return p.In == "query" && p.Name == name }) {
			t.Errorf("%s: the query parameter %q is not in the contract", where, name)
		}
	}

	for _, p := range op.Parameters {
		var value string

		switch p.In {
		case "query":
			if _, ok := query[p.Name]; !ok {
				if p.Required {
					t.Errorf("%s: the query parameter %q is required", where, p.Name)
				}

				continue
			}

			value = query.Get(p.Name)
		case "header":
			value = r.Header.Get(p.Name)
			if value == "" {
				if p.Required {
					t.Errorf("%s: the header %q is required", where, p.Name)
				}

				continue
			}
		}

		for _, problem := range c.validate(p.Schema, parameterValue(p.Schema, value), p.Name) {
			t.Errorf("%s: %s", where, problem)
		}
	}

	checkRequestBody(t, c, op, where, r.Header.Get("Content-Type"), body)
}

// parameterValue is value as the JSON value the schema expects.
func parameterValue(s *schema, value string) any {
	if s != nil && (s.Type == "integer" || s.Type == "number") {
		return json.Number(value)
	}

	return value
}

func checkRequestBody(t *testing.T, c *openAPI, op *operation, where, contentType string, body []byte) {
	t.Helper()

	if op.RequestBody == nil {
		if len(body) > 0 {
			t.Errorf("%s: the contract has no body, the client sent %q", where, body)
		}

		return
	}

	kind, _, _ := strings.Cut(contentType, ";")

	content, ok := op.RequestBody.Content[kind]
	if !ok {
		t.Errorf("%s: media type %q not in the contract", where, kind)

		return
	}

	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()

	var v any
	if err := decoder.Decode(&v); err != nil {
		t.Errorf("%s: not JSON: %v", where, err)

		return
	}

	for _, problem := range c.validate(content.Schema, v, "$") {
		t.Errorf("%s: %s", where, problem)
	}
}

func checkContract(t *testing.T, method, path string, status int, header http.Header, body string) {
	t.Helper()

	c := loadContract(t)

	tmpl, op, ok := c.operation(t, method, path)
	if !ok {
		return
	}

	where := fmt.Sprintf("contract: %s %s → %d", method, tmpl, status)

	answer, ok := op.Responses[strconv.Itoa(status)]
	if !ok {
		t.Errorf("%s: status not in the contract (%s)", where, body)

		return
	}

	if answer.Ref != "" {
		answer = c.Components.Responses[strings.TrimPrefix(answer.Ref, "#/components/responses/")]
	}

	if len(answer.Content) == 0 {
		if body != "" {
			t.Errorf("%s: the contract has no body, the API sent %q", where, body)
		}

		return
	}

	kind, _, _ := strings.Cut(header.Get("Content-Type"), ";")

	content, ok := answer.Content[kind]
	if !ok {
		t.Errorf("%s: media type %q not in the contract", where, kind)

		return
	}

	decoder := json.NewDecoder(strings.NewReader(body))
	decoder.UseNumber()

	var v any
	if err := decoder.Decode(&v); err != nil {
		t.Errorf("%s: not JSON: %v", where, err)

		return
	}

	for _, problem := range c.validate(content.Schema, v, "$") {
		t.Errorf("%s: %s", where, problem)
	}
}

func (c *openAPI) validate(s *schema, v any, where string) []string {
	for s != nil && s.Ref != "" {
		s = c.Components.Schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")]
	}

	if s == nil {
		return []string{where + ": no schema"}
	}

	if problem := validType(s, v, where); problem != "" {
		return []string{problem}
	}

	if len(s.OneOf) > 0 {
		return c.validOneOf(s, v, where)
	}

	if len(s.Enum) > 0 && !slices.ContainsFunc(s.Enum, func(e any) bool { return fmt.Sprint(e) == fmt.Sprint(v) }) {
		return []string{fmt.Sprintf("%s: %v is not one of %v", where, v, s.Enum)}
	}

	switch value := v.(type) {
	case string:
		return validFormat(s.Format, value, where)
	case json.Number:
		return validRange(s, value, where)
	case []any:
		var problems []string

		for i, item := range value {
			problems = append(problems, c.validate(s.Items, item, fmt.Sprintf("%s[%d]", where, i))...)
		}

		return problems
	case map[string]any:
		return c.validObject(s, value, where)
	}

	return nil
}

// validOneOf checks that v holds to exactly one of the schemas of oneOf.
func (c *openAPI) validOneOf(s *schema, v any, where string) []string {
	var (
		fits     int
		problems []string
	)

	for _, one := range s.OneOf {
		found := c.validate(one, v, where)
		if len(found) == 0 {
			fits++
		}

		problems = append(problems, found...)
	}

	switch fits {
	case 1:
		return nil
	case 0:
		return problems
	}

	return []string{fmt.Sprintf("%s: %v holds to more than one schema of oneOf", where, v)}
}

func validType(s *schema, v any, where string) string {
	var types []string

	switch t := s.Type.(type) {
	case string:
		types = []string{t}
	case []any:
		for _, one := range t {
			types = append(types, fmt.Sprint(one))
		}
	}

	if len(types) == 0 {
		return ""
	}

	got := "null"

	switch value := v.(type) {
	case string:
		got = "string"
	case bool:
		got = "boolean"
	case json.Number:
		got = "number"
		if _, err := value.Int64(); err == nil {
			got = "integer"
		}
	case []any:
		got = "array"
	case map[string]any:
		got = "object"
	}

	if slices.Contains(types, got) || (got == "integer" && slices.Contains(types, "number")) {
		return ""
	}

	return fmt.Sprintf("%s: %s, the contract says %v", where, got, types)
}

func validFormat(format, value, where string) []string {
	switch format {
	case "date-time":
		if _, err := time.Parse(time.RFC3339Nano, value); err != nil {
			return []string{fmt.Sprintf("%s: %q is no RFC 3339 time", where, value)}
		}
	case "date":
		if _, err := time.Parse(time.DateOnly, value); err != nil {
			return []string{fmt.Sprintf("%s: %q is no day YYYY-MM-DD", where, value)}
		}
	case "uri":
		if u, err := url.Parse(value); err != nil || u.Scheme == "" || u.Host == "" {
			return []string{fmt.Sprintf("%s: %q is no absolute URL", where, value)}
		}
	}

	return nil
}

func validRange(s *schema, value json.Number, where string) []string {
	n, err := value.Float64()
	if err != nil {
		return []string{fmt.Sprintf("%s: %q is no number", where, value)}
	}

	if (s.Minimum != nil && n < *s.Minimum) || (s.Maximum != nil && n > *s.Maximum) {
		return []string{fmt.Sprintf("%s: %v is out of the contract's range", where, value)}
	}

	return nil
}

func (c *openAPI) validObject(s *schema, value map[string]any, where string) []string {
	var problems []string

	for _, name := range s.Required {
		if _, ok := value[name]; !ok {
			problems = append(problems, fmt.Sprintf("%s: %q is required", where, name))
		}
	}

	closed := bytes.Equal(bytes.TrimSpace(s.AdditionalProperties), []byte("false"))

	var extra *schema
	if !closed && len(s.AdditionalProperties) > 0 && s.AdditionalProperties[0] == '{' {
		extra = &schema{}
		_ = json.Unmarshal(s.AdditionalProperties, extra)
	}

	for name, field := range value {
		if property, ok := s.Properties[name]; ok {
			problems = append(problems, c.validate(property, field, where+"."+name)...)

			continue
		}

		switch {
		case closed:
			problems = append(problems, fmt.Sprintf("%s: %q is not in the contract", where, name))
		case extra != nil:
			problems = append(problems, c.validate(extra, field, where+"."+name)...)
		}
	}

	return problems
}

// The checks themselves catch what breaks the contract.
func TestTheChecksCatchWhatBreaksTheContract(t *testing.T) {
	c := loadContract(t)
	services := &schema{Ref: "#/components/schemas/Services"}

	cases := map[string]string{
		"a field too many":   `{"team":{"name":"a","phone":"","language":"nl","change_hours":24,"booking_page":"https://x.test/b/a","x":1},"services":[]}`,
		"a language unknown": `{"team":{"name":"a","phone":"","language":"de","change_hours":24,"booking_page":"https://x.test/b/a"},"services":[]}`,
		"a price no object":  `{"team":{"name":"a","phone":"","language":"nl","change_hours":24,"booking_page":"https://x.test/b/a"},"services":[{"id":"a","name":"a","minutes":30,"price":"32.00","people":[]}]}`,
		"a price without currency": `{"team":{"name":"a","phone":"","language":"nl","change_hours":24,"booking_page":"https://x.test/b/a"},` +
			`"services":[{"id":"a","name":"a","minutes":30,"price":{"amount":"32.00"},"people":[]}]}`,
		"a page no URL": `{"team":{"name":"a","phone":"","language":"nl","change_hours":24,"booking_page":"/b/a"},"services":[]}`,
	}

	for name, body := range cases {
		decoder := json.NewDecoder(strings.NewReader(body))
		decoder.UseNumber()

		var v any
		if err := decoder.Decode(&v); err != nil {
			t.Fatal(err)
		}

		if len(c.validate(services, v, "$")) == 0 {
			t.Errorf("%s: no problem found", name)
		}
	}

	good := `{"team":{"name":"a","phone":"","language":"nl","change_hours":24,"booking_page":"https://x.test/b/a"},` +
		`"services":[{"id":"a","name":"a","minutes":30,"price":null,"people":[]},` +
		`{"id":"b","name":"b","minutes":30,"price":{"amount":"32.00","currency":"EUR"},"people":[{"id":"p","label":"P"}]}]}`

	decoder := json.NewDecoder(strings.NewReader(good))
	decoder.UseNumber()

	var v any
	if err := decoder.Decode(&v); err != nil {
		t.Fatal(err)
	}

	if problems := c.validate(services, v, "$"); len(problems) > 0 {
		t.Errorf("good services: %v", problems)
	}

	if len(c.validate(&schema{Type: "integer", Minimum: ptr(1.0), Maximum: ptr(70.0)}, json.Number("71"), "days")) == 0 {
		t.Error("71 days: no problem found")
	}
}

func ptr[T any](v T) *T { return &v }
