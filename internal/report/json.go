package report

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
)

// fixed4 is a number written to JSON with exactly four decimals.
type fixed4 float64

// fixed1 is a number written to JSON with exactly one decimal.
type fixed1 float64

func (f fixed4) MarshalJSON() ([]byte, error) { return []byte(fixed(float64(f), 4)), nil }
func (f fixed1) MarshalJSON() ([]byte, error) { return []byte(fixed(float64(f), 1)), nil }

// fixed formats x with this many decimals, and never as a negative zero such as "-0.0".
func fixed(x float64, decimals int) string {
	s := strconv.FormatFloat(x, 'f', decimals, 64)
	if strings.Trim(s, "-0.") == "" {
		return strings.TrimPrefix(s, "-")
	}
	return s
}

// encodeJSON writes the page as docs/results.json: indented by two spaces, ending in a newline.
func encodeJSON(p *page) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}
