// Package receipts is the pure domain of the serial-compliant receipt book:
// number series under a BIR Authority to Print, the documents drawn from them,
// the VAT arithmetic on each, collections and the creditable withholding tax
// customers deduct, and the period summaries built from all of it.
//
// Every amount is an int64 count of centavos. Nothing here uses a binary float
// for money, reads the clock or touches the disk.
package receipts

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Centavos is an amount of Philippine pesos in centavos.
type Centavos = int64

// BasisPoints is a rate in hundredths of a per cent: 1200 is 12%.
type BasisPoints = int64

// Milli is a quantity in thousandths of a unit, so 2.5 tonnes is 2500.
type Milli = int64

// maxAmount keeps every product below int64 overflow: ten billion pesos.
const maxAmount Centavos = 1_000_000_000_000

// divRound divides a non-negative numerator by a positive denominator and
// rounds half up, the rounding a receipt shows to the centavo.
func divRound(num, den int64) int64 {
	return (num + den/2) / den
}

// ApplyRate returns amount × rate, rounded half up to the centavo.
func ApplyRate(amount Centavos, rate BasisPoints) Centavos {
	return divRound(amount*rate, 10_000)
}

// NetOfVAT splits a VAT-inclusive amount into its net base, rounded half up.
// The VAT is then the remainder, so net + VAT always adds back to the gross.
func NetOfVAT(gross Centavos, rate BasisPoints) Centavos {
	return divRound(gross*10_000, 10_000+rate)
}

// ParsePesos reads "1,234.50", "1234.5" or "₱ 1,234" into centavos. A third
// decimal place is refused rather than rounded: an amount on a receipt is
// exact or it is wrong.
func ParsePesos(raw string) (Centavos, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₱")
	s = strings.TrimPrefix(s, "PHP")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, errors.New("an amount is required")
	}
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 2 {
		return 0, fmt.Errorf("%q has more than two decimal places", raw)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	if whole == "" {
		whole = "0"
	}
	if !digitsOnly(whole) || !digitsOnly(frac) {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > maxAmount/100 {
		return 0, fmt.Errorf("%q is too large", raw)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*100 + f, nil
}

// FormatPesos writes centavos as "1,234.50" (with a leading minus if negative).
func FormatPesos(c Centavos) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	whole := strconv.FormatInt(c/100, 10)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return fmt.Sprintf("%s%s.%02d", sign, b.String(), c%100)
}

// PlainPesos writes centavos as "1234.50", for CSV and machine-readable export.
func PlainPesos(c Centavos) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// ParseQuantity reads a quantity with up to three decimals ("2.5", "12")
// into thousandths.
func ParseQuantity(raw string) (Milli, error) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), ",", "")
	if s == "" {
		return 0, errors.New("a quantity is required")
	}
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > 3 {
		return 0, fmt.Errorf("%q has more than three decimal places", raw)
	}
	for len(frac) < 3 {
		frac += "0"
	}
	if whole == "" {
		whole = "0"
	}
	if !digitsOnly(whole) || !digitsOnly(frac) {
		return 0, fmt.Errorf("%q is not a quantity", raw)
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > 1_000_000_000 {
		return 0, fmt.Errorf("%q is too large", raw)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return w*1000 + f, nil
}

// FormatQuantity writes thousandths without trailing zeros: 2500 → "2.5".
func FormatQuantity(q Milli) string {
	s := fmt.Sprintf("%d.%03d", q/1000, q%1000)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// ParseRate reads a percentage such as "12" or "2.5" into basis points.
func ParseRate(raw string) (BasisPoints, error) {
	s := strings.TrimSuffix(strings.TrimSpace(raw), "%")
	c, err := ParsePesos(s) // same shape: up to two decimals
	if err != nil {
		return 0, fmt.Errorf("%q is not a percentage", raw)
	}
	if c > 100_00 {
		return 0, fmt.Errorf("%q is more than 100%%", raw)
	}
	return c, nil
}

// FormatRate writes basis points as a percentage without trailing zeros.
func FormatRate(r BasisPoints) string {
	s := fmt.Sprintf("%d.%02d", r/100, r%100)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".") + "%"
}

func digitsOnly(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
