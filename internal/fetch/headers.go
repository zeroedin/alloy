package fetch

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

// Header is a request header of a rest or graphql source, ready to send:
// its value can hold a secret (issue #1559).
type Header struct{ Name, Value string }

// Variable is an environment variable that a source's headers name.
type Variable struct{ Name, Value string }

// MissingVariables lists the environment variables that a source's headers
// name and that aren't set, or are empty.
type MissingVariables []struct{ Header, Variable string }

func (m MissingVariables) Error() string {
	parts := make([]string, len(m))
	for i, v := range m {
		parts[i] = fmt.Sprintf("header %q needs the environment variable %s, which isn't set or is empty", v.Header, v.Variable)
	}
	return strings.Join(parts, "; ")
}

// ExpandHeaders returns a source's headers, given as written in the config,
// with each ${NAME} replaced by that environment variable, and the variables
// they name. lookup is os.LookupEnv. $${ writes a literal ${. The error is
// MissingVariables when that's all that's wrong; the variables that are set
// are returned with it.
func ExpandHeaders(headers map[string]string, lookup func(string) (string, bool)) ([]Header, []Variable, error) {
	var expanded []Header
	var variables []Variable
	var missing MissingVariables
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		var b strings.Builder
		rest := headers[name]
		for {
			i := strings.Index(rest, "${")
			if i < 0 {
				b.WriteString(rest)
				break
			}
			if i > 0 && rest[i-1] == '$' {
				b.WriteString(rest[:i-1] + "${")
				rest = rest[i+2:]
				continue
			}
			end := strings.IndexByte(rest[i:], '}')
			if end <= len("${") {
				return nil, variables, fmt.Errorf("header %q has a ${ without a variable's name and a }: write $${ for a literal ${", name)
			}
			variable := rest[i+2 : i+end]
			value, _ := lookup(variable)
			if value == "" {
				missing = append(missing, struct{ Header, Variable string }{name, variable})
			} else {
				variables = append(variables, Variable{variable, value})
			}
			b.WriteString(rest[:i] + value)
			rest = rest[i+end+1:]
		}
		expanded = append(expanded, Header{name, b.String()})
	}
	if len(missing) > 0 {
		return nil, variables, missing
	}
	return expanded, variables, nil
}

// Unencrypted reports whether a request to rawURL crosses the network in the
// clear: it's http://, and not to this machine.
func Unencrypted(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "http" {
		return false
	}
	ip := net.ParseIP(u.Hostname())
	return !strings.EqualFold(u.Hostname(), "localhost") && (ip == nil || !ip.IsLoopback())
}

// minSecretLength is the shortest value that's looked for: a value such as 1
// would match everywhere.
const minSecretLength = 8

// Forms returns the ways the value can be written: as it is, and escaped for
// HTML, JSON and a URL. There are none for a value too short to look for.
func (v Variable) Forms() []string {
	if len(v.Value) < minSecretLength {
		return nil
	}
	quoted, _ := json.Marshal(v.Value)
	var plain strings.Builder
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v.Value)

	var forms []string
	for _, form := range []string{
		v.Value,
		html.EscapeString(v.Value),
		strings.ReplaceAll(html.EscapeString(v.Value), "&#34;", "&quot;"), // as Liquid's escape
		strings.Trim(string(quoted), `"`),
		strings.Trim(strings.TrimSpace(plain.String()), `"`),
		url.QueryEscape(v.Value),
		url.PathEscape(v.Value),
	} {
		if !slices.Contains(forms, form) {
			forms = append(forms, form)
		}
	}
	return forms
}

// replyError is the error of a reply that can't be parsed. err quotes a few
// characters of it, which can be a part of a variable's value (issue #1777).
type replyError struct {
	reply []byte
	err   error
}

func (e *replyError) Error() string { return e.err.Error() }

func (e *replyError) Unwrap() error { return e.err }

// Redact returns err with ${NAME} for each variable's value in its message,
// such as in one the service sent. An error without any is returned as is.
func Redact(err error, variables []Variable) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	var bad *replyError
	if errors.As(err, &bad) && RedactText(string(bad.reply), variables) != string(bad.reply) {
		msg = strings.Replace(msg, bad.Error(), "the reply has a value from the source's headers, so it isn't quoted here", 1)
	}
	msg = RedactText(msg, variables)
	if msg == err.Error() {
		return err
	}
	return errors.New(msg)
}

// RedactText returns text with ${NAME} for each variable's value in it.
func RedactText(text string, variables []Variable) string {
	// The longest first, as a value can be the start of another.
	longestFirst := slices.SortedFunc(slices.Values(variables), func(a, b Variable) int { return len(b.Value) - len(a.Value) })
	for _, v := range longestFirst {
		for _, form := range v.Forms() {
			text = strings.ReplaceAll(text, form, "${"+v.Name+"}")
		}
	}
	return text
}

// FindVariable returns the name of a variable whose value is in data, a
// parsed reply, or "". It looks for a value of any length: when it finds
// one, the reply just isn't cached.
func FindVariable(data interface{}, variables []Variable) string {
	switch d := data.(type) {
	case []interface{}:
		for _, item := range d {
			if name := FindVariable(item, variables); name != "" {
				return name
			}
		}
	case map[string]interface{}:
		for key, item := range d {
			if name := FindVariable(key, variables); name != "" {
				return name
			}
			if name := FindVariable(item, variables); name != "" {
				return name
			}
		}
	default:
		text, ok := data.(string)
		if !ok { // a number, as the cache writes it
			b, _ := jsonCodec.Marshal(data)
			text = string(b)
		}
		for _, v := range variables {
			if strings.Contains(text, v.Value) {
				return v.Name
			}
		}
	}
	return ""
}

// setHeaders sets a source's headers on req.
func setHeaders(req *http.Request, headers []Header) {
	for _, h := range headers {
		if strings.EqualFold(h.Name, "Host") { // net/http ignores it in req.Header
			req.Host = h.Value
			continue
		}
		req.Header.Set(h.Name, h.Value)
	}
}

// checkRedirect returns a client's CheckRedirect that drops a source's
// headers for good once a redirect leaves the host they're for. Go's client
// drops only Authorization and Cookie, and keeps those for a subdomain.
func checkRedirect(headers []Header) func(*http.Request, []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 { // as Go's client
			return errors.New("stopped after 10 redirects")
		}
		stays := sameHost(via[0].URL, req.URL)
		for _, earlier := range via[1:] {
			stays = stays && sameHost(via[0].URL, earlier.URL)
		}
		for _, h := range headers {
			switch {
			case strings.EqualFold(h.Name, "Host"): // Go's client keeps it only for some redirects
				req.Host = ""
				if stays {
					req.Host = h.Value
				}
			case !stays:
				req.Header.Del(h.Name)
			}
		}
		return nil
	}
}

// sameHost reports whether a redirect from one URL to another stays at the
// same host and port. Going from http to https at their usual ports does;
// going from https to http doesn't, as that's not encrypted.
func sameHost(from, to *url.URL) bool {
	port := func(u *url.URL) string {
		if u.Port() == "" {
			return map[string]string{"http": "80", "https": "443"}[u.Scheme]
		}
		return u.Port()
	}
	if !strings.EqualFold(from.Hostname(), to.Hostname()) {
		return false
	}
	if from.Scheme == "http" && to.Scheme == "https" {
		return port(from) == "80" && port(to) == "443"
	}
	return from.Scheme == to.Scheme && port(from) == port(to)
}

// refused says what a 401 or 403 means for a source that sends headers.
func refused(status int, headers []Header) string {
	if len(headers) > 0 && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
		return ": the service refused the credentials"
	}
	return ""
}
