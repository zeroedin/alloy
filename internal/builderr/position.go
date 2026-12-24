package builderr

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/bytedance/sonic/decoder"
	"gopkg.in/yaml.v3"
)

// LineOf returns the line of src, from 1, that a YAML, TOML, JSON or CSV
// parse error is about, or 0 when the error doesn't say.
func LineOf(err error, src []byte) int {
	var tomlErr toml.ParseError
	if errors.As(err, &tomlErr) {
		return tomlErr.Position.Line
	}
	var csvErr *csv.ParseError
	if errors.As(err, &csvErr) {
		return csvErr.Line
	}
	var sonicErr decoder.SyntaxError
	var jsonErr *json.SyntaxError
	if errors.As(err, &sonicErr) || errors.As(err, &jsonErr) {
		return jsonLine(src)
	}
	return yamlLine(err)
}

// jsonLine returns the line of the first syntax error in src. The decoders
// Alloy reads JSON with don't agree on what their offsets count from, so this
// asks encoding/json, whose offset is the bytes read, the bad one included.
func jsonLine(src []byte) int {
	var v json.RawMessage
	var syntaxErr *json.SyntaxError
	if !errors.As(json.Unmarshal(src, &v), &syntaxErr) {
		return 0
	}
	read := min(max(int(syntaxErr.Offset)-1, 0), len(src))
	return 1 + bytes.Count(src[:read], []byte("\n"))
}

var (
	yamlLinePattern = regexp.MustCompile(`^(?:yaml: )?line (\d+): `)
	// yaml.v3 numbers its scanner's errors from 1 and its parser's from 0.
	// These are the parser's (parserc.go).
	yamlParserError = regexp.MustCompile(`^(?:did not find expected (?:<|node content|key$|'-' indicator|',' or )|found (?:undefined tag handle|duplicate %|incompatible YAML document))`)
	// yaml.v3 leaves the number out when it's 0, the first line. An error
	// that never has one, such as an unknown anchor, doesn't match.
	yamlFirstLine = regexp.MustCompile(`^(?:did not find |found |could not find |.*not allowed in this context$)`)
)

// yamlLine returns the line a yaml.v3 error is about. yaml.v3 gives it only
// in the message.
func yamlLine(err error) int {
	msg := err.Error()
	var typeErr *yaml.TypeError
	if errors.As(err, &typeErr) && len(typeErr.Errors) > 0 {
		msg = typeErr.Errors[0]
	}
	if m := yamlLinePattern.FindStringSubmatch(msg); m != nil {
		line, _ := strconv.Atoi(m[1])
		if yamlParserError.MatchString(msg[len(m[0]):]) {
			line++
		}
		return line
	}
	if rest, ok := strings.CutPrefix(msg, "yaml: "); ok && yamlFirstLine.MatchString(rest) {
		return 1
	}
	return 0
}
