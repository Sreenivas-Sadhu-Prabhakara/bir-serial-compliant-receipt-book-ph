package receipts

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Series is one approved range of serial numbers for one document type: the
// range printed under an Authority to Print, or an internal range for a
// document the business numbers itself.
type Series struct {
	ID        string  `json:"id"`
	Type      DocType `json:"type"`
	ATPNumber string  `json:"atpNumber"`
	ATPDate   string  `json:"atpDate"`
	From      int64   `json:"from"`
	To        int64   `json:"to"`
	// ExpiresOn is optional: fill it in only if your ATP states a validity.
	ExpiresOn string `json:"expiresOn,omitempty"`
	Note      string `json:"note,omitempty"`
	Closed    bool   `json:"closed,omitempty"`
}

// maxSeriesSize stops a typing slip from creating a hundred-million-leaf range.
const maxSeriesSize = 10_000_000

// Width is how many digits a serial of this series is printed with.
func (s Series) Width() int {
	return len(strconv.FormatInt(s.To, 10))
}

// Contains says whether a serial falls in the range.
func (s Series) Contains(serial int64) bool {
	return serial >= s.From && serial <= s.To
}

// FormatSerial pads a serial to the series width: 42 in 1–5000 is "0042".
func FormatSerial(serial int64, width int) string {
	return fmt.Sprintf("%0*d", width, serial)
}

// HasATP says whether the range was printed under an Authority to Print.
func (s Series) HasATP() bool { return s.ATPNumber != "" }

func (s *Series) validate() error {
	s.ATPNumber = strings.TrimSpace(s.ATPNumber)
	s.Note = strings.TrimSpace(s.Note)
	if _, err := ParseDocType(string(s.Type)); err != nil {
		return err
	}
	date, err := CheckDate(s.ATPDate)
	if err != nil {
		return fmt.Errorf("ATP date: %w", err)
	}
	s.ATPDate = date
	if strings.TrimSpace(s.ExpiresOn) != "" {
		exp, err := CheckDate(s.ExpiresOn)
		if err != nil {
			return fmt.Errorf("expiry: %w", err)
		}
		if exp < s.ATPDate {
			return fmt.Errorf("the series expires on %s, before its ATP date %s", exp, s.ATPDate)
		}
		s.ExpiresOn = exp
	} else {
		s.ExpiresOn = ""
	}
	if s.From < 1 {
		return fmt.Errorf("a series starts at serial 1 or later")
	}
	if s.To < s.From {
		return fmt.Errorf("the series ends at %d, before it starts at %d", s.To, s.From)
	}
	if s.To-s.From+1 > maxSeriesSize {
		return fmt.Errorf("a series of %d serials is larger than this tool accepts", s.To-s.From+1)
	}
	return nil
}

// Range is an inclusive run of serials.
type Range struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// Count is how many serials the range covers.
func (r Range) Count() int64 { return r.To - r.From + 1 }

// SeriesReport is the control sheet for one series: what has been used, what
// was skipped, what is left.
type SeriesReport struct {
	Series   Series  `json:"series"`
	Issued   int64   `json:"issued"`
	Voided   int64   `json:"voided"`
	Spoiled  int64   `json:"spoiled"`
	Used     int64   `json:"used"`
	Highest  int64   `json:"highest"`
	Next     int64   `json:"next"`
	Gaps     []Range `json:"gaps"`
	GapCount int64   `json:"gapCount"`
	Left     int64   `json:"left"`
	// Exhausted means no serial above the highest used remains.
	Exhausted bool     `json:"exhausted"`
	LowWater  bool     `json:"lowWater"`
	Expired   bool     `json:"expired"`
	Warnings  []string `json:"warnings"`
}

// gapsIn finds the unused serials below the highest used one. Those are the
// numbers an examiner asks about: every serial in an approved range has to be
// accounted for as issued, void or spoiled.
func gapsIn(from int64, used []int64) []Range {
	sort.Slice(used, func(i, j int) bool { return used[i] < used[j] })
	var gaps []Range
	expect := from
	for _, n := range used {
		if n > expect {
			gaps = append(gaps, Range{From: expect, To: n - 1})
		}
		if n >= expect {
			expect = n + 1
		}
	}
	return gaps
}
